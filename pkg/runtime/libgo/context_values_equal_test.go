package libgo

import (
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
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
