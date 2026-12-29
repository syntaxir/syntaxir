package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// canonTree builds the result tree of a growth step over "a+b", stored off positions further: a sum
// of two terms around an empty node between the first term and the operator, with a field naming the
// operator. change alters one part of it while its root keeps its kind and its range.
func canonTree(off int32, change string) *valueimpl.Node {
	term := valueimpl.KindOf("Term", "term")
	at := func(d nodes.Data) *valueimpl.Node {
		d.Start += off
		d.End += off
		return nodes.Ptr(d)
	}
	text := "b"
	if change == "text" {
		text = "c"
	}
	termKind := term
	if change == "kind" {
		termKind = valueimpl.KindOf("Other", "term")
	}
	children := []*valueimpl.Node{
		at(valueimpl.NewString(term, 0, 1, "a", valueimpl.FlagTerminal)),
		at(valueimpl.NewData(valueimpl.MatchKind, 1, 1, 0)),
		at(valueimpl.NewString(termKind, 2, 3, text, valueimpl.FlagTerminal)),
	}
	switch change {
	case "range":
		nodes.D(children[2]).Start = 1 + off
	case "children":
		children = children[:2]
	case "nil child":
		children[1] = nil
	}
	op := "+"
	if change == "field" {
		op = "-"
	}
	return at(valueimpl.NewData(valueimpl.KindOf("Sum", "sum"), 0, 3, 0).WithFields(valueimpl.Fields{{Name: "op", Value: op}}).WithElems(children))
}

// A growth step result takes the identity of an earlier result of the same growth and end at the
// same position when their trees are equal by value (spec/runtime/parsing.md, Evaluations of
// Rules), with positions resolved: a Document parse holds a result it reused after an edit before it
// under a shift, of nodes stored at the positions of an earlier text, and a result may hold such a
// shifted value as one of its parts. A result that differs in any part below an equal root gets an
// identity of its own.
func TestCanonicalSeedComparesByValue(t *testing.T) {
	t.Parallel()
	const gen = 3
	fresh := func() *valueimpl.Node { return canonTree(0, "") }
	equal := map[string]func() *valueimpl.Node{
		"fresh":                func() *valueimpl.Node { return canonTree(0, "") },
		"reused under a shift": func() *valueimpl.Node { return valueimpl.ShiftHeap(canonTree(-2, ""), 2) },
		"shifted empty node": func() *valueimpl.Node {
			tree := canonTree(0, "")
			nodes.D(tree).SetElems([]*valueimpl.Node{valuetest.At(nodes.D(tree).Elem(0)), valueimpl.ShiftHeap(nodes.Ptr(valueimpl.NewData(valueimpl.MatchKind, 0, 0, 0)), 1), valuetest.At(nodes.D(tree).Elem(2))})
			return tree
		},
	}
	different := []string{"text", "kind", "range", "children", "nil child", "field"}
	step := func(n *valueimpl.Node) *MemoEntry {
		return &MemoEntry{Ok: true, End: 3, Examined: 4, From: 0, Node: n}
	}
	gamma := []growRec{{key: MemoKey{Rule: 1}}}
	for name, held := range equal {
		p := &Parser{Gen: gen, MemoAll: true, gamma: gamma}
		first := step(held())
		e, id := p.canonicalSeed(0, 0, first)
		if e != first {
			t.Fatalf("%s: the first result was replaced", name)
		}
		later := step(fresh())
		if e, id2 := p.canonicalSeed(0, 0, later); e != first || id2 != id {
			t.Errorf("%s: an equal result got identity %d, not %d", name, id2, id)
		}
	}
	for _, change := range different {
		p := &Parser{Gen: gen, MemoAll: true, gamma: gamma}
		first := step(fresh())
		_, id := p.canonicalSeed(0, 0, first)
		later := step(canonTree(0, change))
		if e, id2 := p.canonicalSeed(0, 0, later); e != later || id2 == id {
			t.Errorf("%s: a different result shared identity %d", change, id)
		}
	}
}

// A growth step result that is a struct held as values in its layout's order takes the identity of
// an earlier equal struct held as name and value pairs, and the other way round: the comparison
// compares the type and rule names and the fields in their written order, not the kinds' layouts. A
// struct with the same fields in another order gets an identity of its own.
func TestCanonicalSeedComparesStructRepresentations(t *testing.T) {
	t.Parallel()
	plain := valueimpl.KindOf("Pair", "pair")
	leaf := func() *valueimpl.Node {
		return nodes.Ptr(valueimpl.NewString(valueimpl.MatchKind, 0, 1, "a", valueimpl.FlagTerminal))
	}
	values := func(names ...string) *valueimpl.Node {
		vs := map[string]any{"l": leaf(), "r": "b"}
		d := valueimpl.NewData(plain.WithLayout(names), 0, 2, 0)
		return nodes.Ptr(d.WithValues([]any{vs[names[0]], vs[names[1]]}))
	}
	pairs := func(names ...string) *valueimpl.Node {
		vs := map[string]any{"l": leaf(), "r": "b"}
		fs := valueimpl.Fields{{Name: names[0], Value: vs[names[0]]}, {Name: names[1], Value: vs[names[1]]}}
		return nodes.Ptr(valueimpl.NewData(plain, 0, 2, 0).WithFields(fs))
	}
	step := func(n *valueimpl.Node) *MemoEntry { return &MemoEntry{Ok: true, End: 2, Examined: 2, Node: n} }
	for _, c := range []struct {
		name         string
		first, later *valueimpl.Node
		equal        bool
	}{
		{"values, then pairs", values("l", "r"), pairs("l", "r"), true},
		{"pairs, then values", pairs("l", "r"), values("l", "r"), true},
		{"values, then values", values("l", "r"), values("l", "r"), true},
		{"another order", values("l", "r"), values("r", "l"), false},
		{"another order of pairs", values("l", "r"), pairs("r", "l"), false},
	} {
		p := &Parser{Gen: 3, gamma: []growRec{{key: MemoKey{Rule: 1}}}}
		first := step(c.first)
		_, id := p.canonicalSeed(0, 0, first)
		later := step(c.later)
		e, id2 := p.canonicalSeed(0, 0, later)
		if equal := e == first && id2 == id; equal != c.equal {
			t.Errorf("%s: shares the identity %v, want %v", c.name, equal, c.equal)
		}
	}
}
