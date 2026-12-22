package libgo

import (
	"runtime/debug"
	"testing"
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
		Back: func(v any) any { return v },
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
