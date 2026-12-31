package libgo

import (
	"testing"
	"unsafe"
)

// countingStore is a storage that keeps the bytes that publication counts in it.
type countingStore struct {
	pubStore
	bytes uint64
}

func (s *countingStore) TCount(n uint64) { s.bytes += n }

func publishHooks() *TPubHooks {
	return &TPubHooks{Node: func(n *TNode[any]) any { return n }}
}

// Publication counts the nodes and the arrays that it makes for values without a static type, and the
// boxes of the strings and lists that it stores in them.
func TestPublicationCountsBoxes(t *testing.T) {
	const node = uint64(unsafe.Sizeof(TNode[any]{}))
	s := &countingStore{}
	TPubNodeIn(publishHooks(), s, &TMatch{Value: "ab"})
	if want := node + uint64(unsafe.Sizeof("")); s.bytes != want {
		t.Errorf("a string node of a value without a static type counts %d bytes, want %d", s.bytes, want)
	}
	s = &countingStore{}
	TPubIn(publishHooks(), s, &TSeq{Typ: "tuple", Kids: []any{nil, nil}})
	if want := node + uint64(unsafe.Sizeof([]any(nil))) + 2*uint64(unsafe.Sizeof(any(nil))); s.bytes != want {
		t.Errorf("a tuple node counts %d bytes, want %d", s.bytes, want)
	}
}

// The pending work of the publication of a value nested too deep for the stack is a working stack: it is
// counted at the most that it holds at once, not once for each value left to it.
func TestPublicationCountsItsPendingWorkAtThePeak(t *testing.T) {
	const depth = 20 * twalkDepth
	v := &TSeq{Typ: "tuple"}
	for range depth - 1 {
		v = &TSeq{Typ: "tuple", Kids: []any{v}}
	}
	s := &countingStore{}
	TPubIn(publishHooks(), s, v)
	level := uint64(unsafe.Sizeof(TNode[any]{})) + uint64(unsafe.Sizeof([]any(nil)))
	want := depth*level + (depth-1)*uint64(unsafe.Sizeof(any(nil))) + uint64(unsafe.Sizeof(func() {}))
	if s.bytes != want {
		t.Errorf("a chain of %d values counts %d bytes, want %d", depth, s.bytes, want)
	}
}
