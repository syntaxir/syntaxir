package libgo

import (
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestValuesEqualCountsPairs checks that the typed comparison of results counts the pairs of
// composites that the comparison of nodes counts (spec/runtime/parsing.md, Evaluations of Rules): one
// for each string node, tuple or list node or value, and struct that it visits, as a node holds them,
// and none for the pointers, interfaces, fields and ranges of their Go representation. One value
// held by both costs no pair; fresh and a published node are no part of a value; and the comparison
// that would visit a 65th pair finds the values different.
func TestValuesEqualCountsPairs(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	match := func(start int, text string) *TMatch { return p.NewMatch(start, start+1, text, false) }
	tuple := func() *TSeq {
		n := p.NewNode("tuple", 0, 2, []any{match(0, "a"), match(1, "b")})
		n.set("lhs", n.Kids[0])
		n.set("op", n.Kids[1])
		return n
	}
	list := func(n int) *TSeq {
		kids := make([]any, n)
		for i := range kids {
			kids[i] = match(i, "a")
		}
		return p.NewNode("list", 0, n, kids)
	}
	pair := func(name string) *movePair {
		return &movePair{sxirinput.Span{Start: 0, End: 2}, &TNode[string]{Value: name, Span: sxirinput.Span{Start: 0, End: 1}}, list(2)}
	}
	shared := tuple()
	freshMatch := match(0, "a")
	freshMatch.fresh = true
	published := match(0, "a")
	published.publish(nil)
	for _, c := range []struct {
		name  string
		a, b  any
		equal bool
		pairs int
	}{
		{"one value", shared, shared, true, 0},
		{"ints", 1, 1, true, 0},
		{"string nodes", match(0, "a"), match(0, "a"), true, 1},
		{"fresh and published string nodes", freshMatch, published, true, 1},
		{"string nodes of other texts", match(0, "a"), match(0, "b"), false, 1},
		// The tuple node, its two elements, and its two fields that hold them again.
		{"tuple nodes", tuple(), tuple(), true, 5},
		{"structs", pair("x"), pair("x"), true, 1 + 1 + 3},
		{"structs of other names", pair("x"), pair("y"), false, 2},
		{"list at the cap", list(63), list(63), true, 64},
		{"list beyond the cap", list(64), list(64), false, 65},
	} {
		budget := canonicalPairCap
		if got := p.valuesEqual(c.a, c.b, &budget); got != c.equal {
			t.Errorf("%s: valuesEqual = %v, want %v", c.name, got, c.equal)
		}
		if used := canonicalPairCap - budget; used != c.pairs {
			t.Errorf("%s: %d pairs counted, want %d", c.name, used, c.pairs)
		}
	}
}

// pinTuple and pinStruct are the Go forms of a generated tuple type (N, []N) and a struct type
// { L _; Xs []N; T (*N, []N) }: the tuple is held by value and the lists as slices.
type pinTuple struct {
	E0 *TNode[string]
	E1 []*TNode[string]
}

type pinStruct struct {
	sxirinput.Span
	L  any
	Xs []*TNode[string]
	T  pinTuple
}

func (v *pinStruct) TSpan() (int, int)         { return v.Start, v.End }
func (v *pinStruct) TSetSpan(start, end int)   { v.Start, v.End = start, end }
func (v *pinStruct) TName() string             { return "P" }
func (v *pinStruct) TText() (string, bool)     { return "", false }
func (v *pinStruct) TKids() []any              { return nil }
func (v *pinStruct) TField(string) (any, bool) { return nil, false }
func (v *pinStruct) TStruct() bool             { return true }
func (v *pinStruct) TFresh() bool              { return false }
func (v *pinStruct) TSetFresh(bool)            {}

// TestValuesEqualIdentityPin pins a known divergence of the typed comparison from the node
// comparison (issue 376: typed struct fields keep no identity of lists and tuples). Two results hold one
// empty list value as the second element of the tuple field T, and each an empty list of its own as
// the field Xs. The node comparison finds the list in the tuple one value and counts 4 pairs: the
// struct, L, Xs and the tuple. The typed struct holds the tuple by value and the list as an empty slice, which keep
// no identity, so the typed comparison visits the list again and counts 5. When the divergence is
// fixed, this test fails: remove it and add the case to CanonicalPairCases.
func TestValuesEqualIdentityPin(t *testing.T) {
	var p Parser
	nodeResult := func(list *valueimpl.Node) *valueimpl.Node {
		l := nodeOfData(&Data{Kind: MatchKind, Start: 0, End: 0, Terminal: true})
		tuple := &Data{Kind: valueimpl.TupleValueKind, Start: 1, End: 1}
		tuple.SetElems([]*valueimpl.Node{nil, list})
		return nodeOfData(&Data{Kind: valueimpl.KindOf("P", ""), Start: 0, End: 1, Fields: valueimpl.Fields{
			{Name: "L", Value: l}, {Name: "Xs", Value: nodeOfData(&Data{Kind: valueimpl.ListValueKind, Start: 1, End: 1})}, {Name: "T", Value: nodeOfData(tuple)},
		}})
	}
	list := nodeOfData(&Data{Kind: valueimpl.ListValueKind, Start: 1, End: 1})
	budget := canonicalPairCap
	if !p.nodesEqual(nodeResult(list), nodeResult(list), &budget) {
		t.Fatal("the node results differ")
	}
	nodePairs := canonicalPairCap - budget
	typedResult := func() *pinStruct {
		return &pinStruct{Span: sxirinput.Span{End: 1}, L: &TNode[string]{}, Xs: []*TNode[string]{}, T: pinTuple{E1: []*TNode[string]{}}}
	}
	budget = canonicalPairCap
	if !p.valuesEqual(typedResult(), typedResult(), &budget) {
		t.Fatal("the typed results differ")
	}
	typedPairs := canonicalPairCap - budget
	if nodePairs != 4 || typedPairs != 5 {
		t.Errorf("node comparison counts %d pairs and typed %d, the pinned divergence is 4 and 5: if they now agree, remove this pin", nodePairs, typedPairs)
	}
}
