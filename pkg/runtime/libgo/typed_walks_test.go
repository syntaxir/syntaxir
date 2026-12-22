package libgo

import (
	"runtime/debug"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// walkDepth nests the values of the walk tests past the default depth limit.
const walkDepth = 200_000

// walkStack is the goroutine stack that the walk tests run under: the host recursion of walkDepth
// levels would need many times more.
const walkStack = 1 << 20

// namedStore is the storage of a grammar with a named node type for the walk tests, as the
// generated tslabs is: it remembers the public forms of the named nodes.
type namedStore struct{ named map[any]any }

func (s *namedStore) TPublished(x any) bool {
	_, ok := s.named[x]
	return ok
}

// TestTypedWalksKeepTheirStacks runs the library's walks over typed values nested past the default
// depth limit under a small goroutine stack: the publication of tuple nodes (TPubIn), its inverse
// (TBack), and the publication of nodes of a recursive named node type, whose conversion, as the
// generated one does, publishes the named nodes nested in it first (TPubNamedKids).
func TestTypedWalksKeepTheirStacks(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(walkStack))
	h := &TPubHooks{
		Node: func(n *TNode[any]) any { return n },
		Back: func(v any, _ *TBackLater) any { return v },
	}

	var v any = 1
	for range walkDepth {
		v = &TSeq{Typ: "tuple", Kids: []any{v}}
	}
	pub := TPubIn(h, nil, v)
	n := 0
	for x := pub; ; n++ {
		node, ok := x.(*TNode[any])
		if !ok {
			if x != 1 {
				t.Fatalf("TPubIn: level %d holds %v", n, x)
			}
			break
		}
		x = node.Value.([]any)[0]
	}
	if n != walkDepth {
		t.Fatalf("TPubIn: %d levels, want %d", n, walkDepth)
	}

	back := TBack(h, pub)
	n = 0
	for x := back; ; n++ {
		seq, ok := x.(*TSeq)
		if !ok {
			if x != 1 {
				t.Fatalf("TBack: level %d holds %v", n, x)
			}
			break
		}
		x = seq.Kids[0]
	}
	if n != walkDepth {
		t.Fatalf("TBack: %d levels, want %d", n, walkDepth)
	}

	var nt uint16
	var pubNamed func(a any, x TVal) any
	pubNamed = func(a any, x TVal) any {
		s := a.(*namedStore)
		if out, ok := s.named[x]; ok {
			return out
		}
		seq := x.(*TSeq)
		TPubNamedKids(a, seq)
		kids := make([]any, len(seq.Kids))
		for i, k := range seq.Kids {
			if k, ok := k.(*TSeq); ok && k.nt == nt {
				kids[i] = pubNamed(a, k)
			}
		}
		out := &TNode[any]{Value: kids, Span: seq.Span}
		s.named[x] = out
		return out
	}
	nt = TRegisterNodeType("Tree", pubNamed)
	var tree *TSeq
	for range walkDepth {
		kids := []any{}
		if tree != nil {
			kids = append(kids, tree)
		}
		tree = &TSeq{Typ: "list", Kids: kids, nt: nt}
	}
	s := &namedStore{named: map[any]any{}}
	root := TPubIn(h, s, tree).(*TNode[any])
	if len(s.named) != walkDepth {
		t.Fatalf("TPubNamedKids: %d named nodes published, want %d", len(s.named), walkDepth)
	}
	n = 1
	for x := root; len(x.Value.([]any)) > 0; n++ {
		x = x.Value.([]any)[0].(*TNode[any])
	}
	if n != walkDepth {
		t.Fatalf("named nodes: %d levels, want %d", n, walkDepth)
	}
}

// backTree is a value of a recursive named node type of a generated parser for
// TestTBackLeavesNestedValues: a node whose value is the list of its children.
type backTree struct {
	sxirinput.Span
	kids []*backTree
}

// TestTBackLeavesNestedValues converts back, under a small goroutine stack, a list of values of a
// recursive named node type nested past the default depth limit, with the hooks that a generated parser
// prints: each node's back helper leaves its children to the conversion in progress (TBackLater.Later)
// and gives the node its type (TBackLater.NodeType), and the list, whose element is left too, gets its
// range once the element is converted (TBackLater.List, TBackDone).
func TestTBackLeavesNestedValues(t *testing.T) {
	defer debug.SetMaxStack(debug.SetMaxStack(walkStack))
	nt := TRegisterNodeType("BackTree", func(any, TVal) any { return nil })
	h := &TPubHooks{}
	h.Back = func(v any, d *TBackLater) any {
		x, ok := v.(*backTree)
		if !ok {
			return v
		}
		kids := make([]any, len(x.kids))
		for i, k := range x.kids {
			kids[i] = d.Later(k)
		}
		return d.NodeType(&TSeq{Span: x.Span, Typ: "list", Kids: kids}, nt)
	}
	var tree *backTree
	for i := range walkDepth {
		var kids []*backTree
		if tree != nil {
			kids = append(kids, tree)
		}
		tree = &backTree{Span: sxirinput.Span{Start: int32(walkDepth - 1 - i), End: int32(walkDepth + 1 + i)}, kids: kids}
	}

	var d TBackLater
	list := TBackDone(h, &d, d.List([]any{d.Later(tree)})).(*TSeq)
	if list.Start != 0 || list.End != 2*walkDepth {
		t.Fatalf("the list spans [%d, %d), want [0, %d)", list.Start, list.End, 2*walkDepth)
	}
	n := 0
	for x := list.Kids[0]; x != nil; n++ {
		seq, ok := x.(*TSeq)
		if !ok || seq.nt != nt {
			t.Fatalf("level %d holds %#v, want a node of type BackTree", n, x)
		}
		if int(seq.Start) != n {
			t.Fatalf("level %d starts at %d, want %d", n, seq.Start, n)
		}
		x = nil
		if len(seq.Kids) > 0 {
			x = seq.Kids[0]
		}
	}
	if n != walkDepth {
		t.Fatalf("%d levels, want %d", n, walkDepth)
	}
	if back := TBack(h, tree).(*TSeq); back.nt != nt || back.Start != 0 {
		t.Fatalf("TBack of the root: %#v", back)
	}
}
