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

func (v *pinStruct) TSpan() (int, int)         { return v.Range() }
func (v *pinStruct) TSetSpan(start, end int)   { v.Start, v.End = int32(start), int32(end) }
func (v *pinStruct) TName() string             { return "P" }
func (v *pinStruct) TText() (string, bool)     { return "", false }
func (v *pinStruct) TKids() []any              { return nil }
func (v *pinStruct) TField(string) (any, bool) { return nil, false }
func (v *pinStruct) TStruct() bool             { return true }
func (v *pinStruct) TFresh() bool              { return false }
func (v *pinStruct) TSetFresh(bool)            {}

// TestValuesEqualSharedListsAndTuples checks that the node and typed comparisons count the same pairs
// where two results hold one list value: a list value and a tuple value have no identity in the
// language, so both comparisons visit them by their parts, even where the typed struct holds the
// tuple by value and the list as an empty slice. Two results hold one empty list value as the second
// element of the tuple field T, and each an empty list of its own as the field Xs: both count 5
// pairs, the struct, L, Xs, the tuple and the list in it.
func TestValuesEqualSharedListsAndTuples(t *testing.T) {
	var p Parser
	nodeResult := func(list *valueimpl.Node) *valueimpl.Node {
		l := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 0, 0, valueimpl.FlagTerminal)))
		tuple := nodeOfData(new(valueimpl.NewElems(valueimpl.TupleValueKind, 1, 1, []*valueimpl.Node{nil, list}, 0)))
		return nodeOfData(new(valueimpl.NewData(valueimpl.KindOf("P", ""), 0, 1, 0).WithFields(valueimpl.Fields{
			{Name: "L", Value: l}, {Name: "Xs", Value: nodeOfData(new(valueimpl.NewData(valueimpl.ListValueKind, 1, 1, 0)))}, {Name: "T", Value: tuple},
		})))
	}
	list := nodeOfData(new(valueimpl.NewData(valueimpl.ListValueKind, 1, 1, 0)))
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
	if nodePairs != 5 || typedPairs != 5 {
		t.Errorf("node comparison counts %d pairs and typed %d, want 5 for both", nodePairs, typedPairs)
	}
}

// TestSharedListValueCrossesCap checks that a list value that both results hold counts its pairs
// toward the cap, in the node and the typed comparison, while a node that both hold counts none: a
// tuple node over one shared list value of 62 empty list values is 64 pairs and equal, of 63 such
// elements 65 pairs and different, and a tuple node that holds one shared tuple node is 1 pair.
func TestSharedListValueCrossesCap(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	for _, c := range []struct {
		elems int
		equal bool
		pairs int
	}{{62, true, 64}, {63, false, 65}} {
		elems := make([]*valueimpl.Node, c.elems)
		kids := make([]any, c.elems)
		for i := range elems {
			elems[i] = nodeOfData(new(valueimpl.NewData(valueimpl.ListValueKind, int32(i), int32(i), 0)))
			kids[i] = &TSeq{Typ: TypeListValue, Span: sxirinput.Span{Start: int32(i), End: int32(i)}}
		}
		list := nodeOfData(new(valueimpl.NewElems(valueimpl.ListValueKind, 0, int32(c.elems), elems, 0)))
		node := func() *valueimpl.Node {
			return nodeOfData(new(valueimpl.NewElems(valueimpl.SeqKind, 0, int32(c.elems), []*valueimpl.Node{list}, 0)))
		}
		tlist := &TSeq{Typ: TypeListValue, Span: sxirinput.Span{End: int32(c.elems)}, Kids: kids}
		typed := func() *TSeq { return p.NewNode("tuple", 0, c.elems, []any{tlist}) }
		budget := canonicalPairCap
		if got := p.nodesEqual(node(), node(), &budget); got != c.equal || canonicalPairCap-budget != c.pairs {
			t.Errorf("%d elements: nodesEqual = %v after %d pairs, want %v after %d", c.elems, got, canonicalPairCap-budget, c.equal, c.pairs)
		}
		budget = canonicalPairCap
		if got := p.valuesEqual(typed(), typed(), &budget); got != c.equal || canonicalPairCap-budget != c.pairs {
			t.Errorf("%d elements: valuesEqual = %v after %d pairs, want %v after %d", c.elems, got, canonicalPairCap-budget, c.equal, c.pairs)
		}
	}
	inner := shiftTuple(0, 2, nil, shiftLeaf(0, "a"), shiftLeaf(1, "b"))
	outer := func() *valueimpl.Node { return shiftTuple(0, 2, nil, inner) }
	budget := canonicalPairCap
	if !p.nodesEqual(outer(), outer(), &budget) || canonicalPairCap-budget != 1 {
		t.Errorf("a shared tuple node: %d pairs, want 1", canonicalPairCap-budget)
	}
	tinner := p.NewNode("tuple", 0, 2, []any{p.NewMatch(0, 1, "a", false)})
	budget = canonicalPairCap
	if !p.valuesEqual(p.NewNode("tuple", 0, 2, []any{tinner}), p.NewNode("tuple", 0, 2, []any{tinner}), &budget) || canonicalPairCap-budget != 1 {
		t.Errorf("a shared typed tuple node: %d pairs, want 1", canonicalPairCap-budget)
	}
}
