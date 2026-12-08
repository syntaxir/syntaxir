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
		at(nodes.Data{Kind: term, Start: 0, End: 1, Text: "a", Terminal: true}),
		at(nodes.Data{Kind: valueimpl.MatchKind, Start: 1, End: 1}),
		at(nodes.Data{Kind: termKind, Start: 2, End: 3, Text: text, Terminal: true}),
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
	return at(nodes.Data{Kind: valueimpl.KindOf("Sum", "sum"), Start: 0, End: 3,
		Fields: valueimpl.Fields{{Name: "op", Value: op}}}.WithElems(children))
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
			nodes.D(tree).SetElems([]*valueimpl.Node{valuetest.At(nodes.D(tree).Elem(0)), valueimpl.ShiftHeap(nodes.Ptr(nodes.Data{Kind: valueimpl.MatchKind}), 1), valuetest.At(nodes.D(tree).Elem(2))})
			return tree
		},
	}
	different := []string{"text", "kind", "range", "children", "nil child", "field"}
	step := func(n *valueimpl.Node) *MemoEntry {
		return &MemoEntry{Ok: true, End: 3, Examined: 4, From: 0, Node: n}
	}
	g := growKey{rule: 1}
	for name, held := range equal {
		p := &Parser{Gen: gen, MemoAll: true}
		first := step(held())
		e, id := p.canonicalSeed(0, 0, g, first)
		if e != first {
			t.Fatalf("%s: the first result was replaced", name)
		}
		later := step(fresh())
		if e, id2 := p.canonicalSeed(0, 0, g, later); e != first || id2 != id {
			t.Errorf("%s: an equal result got identity %d, not %d", name, id2, id)
		}
	}
	for _, change := range different {
		p := &Parser{Gen: gen, MemoAll: true}
		first := step(fresh())
		_, id := p.canonicalSeed(0, 0, g, first)
		later := step(canonTree(0, change))
		if e, id2 := p.canonicalSeed(0, 0, g, later); e != later || id2 == id {
			t.Errorf("%s: a different result shared identity %d", change, id)
		}
	}
}
