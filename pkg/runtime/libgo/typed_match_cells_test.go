package libgo

import (
	"runtime"
	"testing"
	"time"
	"unsafe"
)

// pubStore is the storage of published string nodes that generated code passes to publication
// (TPubStore), counting the nodes it hands out.
type pubStore struct{ nodes, values int }

func (s *pubStore) TAllocMatch() *TNode[string]       { s.nodes++; return new(TNode[string]) }
func (s *pubStore) TAllocMatchValue() *TValue[string] { s.values++; return new(TValue[string]) }

// TestMatchPublicationIdentity is the proof that publication hands the result one node per match
// cell: a cell published twice, through any of the conversions, is one pointer, made once from the
// storage of the parse, and two cells are two pointers. The published node is a copy: it is no part
// of the cell.
func TestMatchPublicationIdentity(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	s := &pubStore{}
	h := &TPubHooks{Match: func(n *TNode[string]) any { return n }}
	m := p.NewMatch(3, 5, "ab", true)
	first := TPubMatch(s, m)
	switch {
	case first == nil || first.Value != "ab" || first.Start != 3 || first.End != 5:
		t.Fatalf("published node %+v, want ab at 3..5", first)
	case TPubMatch(s, m) != first || TPubIn(h, s, m) != any(first) || TMatchAs[TNode[string]](s, m) != first:
		t.Error("a match published twice is two nodes")
	case s.nodes != 1:
		t.Errorf("the storage made %d nodes for one match, want 1", s.nodes)
	case TPubMatch(s, p.NewMatch(3, 5, "ab", true)) == first:
		t.Error("two matches published as one node")
	}
	if at, cell := uintptr(unsafe.Pointer(first)), uintptr(unsafe.Pointer(m)); at >= cell && at < cell+unsafe.Sizeof(*m) {
		t.Error("the published node is part of its cell")
	}
	if TPubMatch(nil, p.NewMatch(0, 1, "x", true)) == nil {
		t.Error("publication without storage made no node")
	}

	v := p.NewMatchV(0, 2, "cd", true)
	hv := &TPubHooks{MatchV: func(n *TValue[string]) any { return n }}
	fv := TPubMatchV(hv, s, v)
	if fv == nil || fv.Value != "cd" || TPubMatchV(hv, s, v) != fv || TPubIn(hv, s, v) != any(fv) || s.values != 1 {
		t.Errorf("a spanless match published twice: %p and %p, %d values made", fv, TPubMatchV(hv, s, v), s.values)
	}
}

// TestMatchRangeAfterPublication is the proof that the order of publication and of the end of the
// rule that sets a cell's range does not matter: a range set after the publication reaches the
// published node, in a batch parse and on the moved copy of a typed Document parse.
func TestMatchRangeAfterPublication(t *testing.T) {
	p := &TParser{Parser: &Parser{g: &grammar{}}}
	m := p.NewMatch(1, 2, "a", true)
	n := TPubMatch(nil, m)
	m.TSetSpan(0, 4)
	if n.Start != 0 || n.End != 4 {
		t.Errorf("batch: published node at %d..%d after the range was set to 0..4", n.Start, n.End)
	}

	// A Document parse moves the cell and its published node; the moved cell links the moved node.
	d := &TParser{Parser: &Parser{g: &grammar{}}}
	mv := &d.move
	mv.p, mv.Shift = d, 3
	c := mv.match(m)
	moved := mv.pubOf(n)
	if c == m || moved == n || c.pub != moved || moved.Start != 3 || moved.End != 7 {
		t.Fatalf("move: cell %p (from %p), published %+v (from %p), link %p", c, m, moved, n, c.pub)
	}
	c.TSetSpan(2, 9)
	if moved.Start != 2 || moved.End != 9 || n.Start != 0 || n.End != 4 {
		t.Errorf("Document: moved node at %d..%d, original at %d..%d after the moved range was set to 2..9", moved.Start, moved.End, n.Start, n.End)
	}
}

// TestDeadMatchCellsUnreachable is the proof that a result does not keep the match cells of its parse:
// with the parser gone and the published nodes kept, the chunk of the arena that held the cells,
// published or not, is collected, and the nodes keep their values.
func TestDeadMatchCellsUnreachable(t *testing.T) {
	collected := make(chan struct{})
	result := func() []*TNode[string] {
		p := &TParser{Parser: &Parser{g: &grammar{}}}
		var out []*TNode[string]
		for i := range 100 {
			m := p.NewMatch(i, i+1, "x", true)
			if i%10 == 0 {
				out = append(out, TPubMatch(nil, m))
			}
		}
		runtime.AddCleanup(&p.matches.chunks[0][0], func(struct{}) { close(collected) }, struct{}{})
		return out
	}()
	deadline := time.Now().Add(10 * time.Second)
	for done := false; !done; {
		runtime.GC()
		select {
		case <-collected:
			done = true
		case <-time.After(10 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("the result keeps the arena chunk of its match cells")
			}
		}
	}
	for i, n := range result {
		if n.Value != "x" || n.Start != int32(10*i) || n.End != int32(10*i+1) {
			t.Fatalf("published node %d: %+v", i, n)
		}
	}
	runtime.KeepAlive(result)
}
