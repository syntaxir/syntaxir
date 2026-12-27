package libgo

import (
	"slices"
	"testing"
)

// TestStackTake checks that a list taken from a stack has the elements of the range at its exact size and shares no
// storage with the stack, and that an empty range gives a list that is not nil, for each storage that a generated
// parser may give Take: a part of a chunk of the library, and a slice made for the list alone, which the parser's own
// helper gives without list chunks.
func TestStackTake(t *testing.T) {
	var c Chunk[*int]
	for _, st := range []struct {
		name  string
		alloc func(n int) []*int
	}{
		{"chunk", func(n int) []*int { return AllocSlice(&c, n) }},
		{"slice", func(n int) []*int { return make([]*int, n) }},
	} {
		var s Stack[*int]
		v := []*int{new(int), new(int), new(int)}
		for _, x := range v {
			s.Push(x)
		}
		r := StackRange{Start: 1, End: s.Len()}
		got := s.Take(st.alloc(r.Len()), r.Start)
		s.Cut(0)
		s.Push(new(int))
		s.Push(new(int))
		if r.Len() != 2 || !slices.Equal(got, v[1:]) || cap(got) != 2 {
			t.Errorf("%s: took %v with capacity %d, want %v", st.name, got, cap(got), v[1:])
		}
		if l := s.Take(st.alloc(0), 1); l == nil || len(l) != 0 {
			t.Errorf("%s: an empty range gave %v", st.name, l)
		}
	}
}

// fakeStacks is the storage of a generated parser with one scratch stack.
type fakeStacks struct {
	s    Stack[*int]
	lent any
}

func (f *fakeStacks) LendStacks(kept any) {
	f.lent = kept
	if k, ok := kept.(*Stack[*int]); ok {
		f.s = *k
	}
}

func (f *fakeStacks) KeepStacks(b *StackBudget) any {
	f.s.Keep(b)
	return &f.s
}

func (f *fakeStacks) MemoryBytes() uint64 { return f.s.MemoryBytes() }

// TestRecycleScratchStacks checks what a pooled parser keeps of the scratch stacks of a parse: the storage with no
// element of the parse in its whole capacity, those above the height that the parse cut and those that a stopped
// parse left included; nothing of a stack over the budget; and no stack for a parse with a finite Memory limit.
func TestRecycleScratchStacks(t *testing.T) {
	ext := &fakeStacks{}
	for range 100 {
		ext.s.Push(new(int))
	}
	ext.s.Cut(40)
	p := &TParser{Parser: &Parser{}, Ext: ext}
	p.recycle()
	k, ok := p.stacks.(*Stack[*int])
	if !ok || k.Len() != 0 || cap(k.vals) < 100 {
		t.Fatalf("the parser keeps %v", p.stacks)
	}
	for i, v := range k.vals[:cap(k.vals)] {
		if v != nil {
			t.Fatalf("the kept stack holds element %d", i)
		}
	}
	if p.Ext != nil {
		t.Error("the parser keeps the storage of the values")
	}
	c := &BudgetControl{}
	c.limits.Memory = 1
	c.attachTypedMemory(p, ext)
	if p.stacks == nil {
		t.Error("a parse with a Memory limit drops the stacks of an earlier parse")
	}
	// The count of the stack that the next parse takes starts at nothing, whatever storage it keeps.
	next := &fakeStacks{}
	next.LendStacks(p.stacks)
	if n := next.MemoryBytes(); n != 0 || cap(next.s.vals) < 100 {
		t.Errorf("a lent stack of capacity %d counts %d bytes before its use", cap(next.s.vals), n)
	}
	next.s.Push(new(int))
	if n := next.MemoryBytes(); n != ptrBytes {
		t.Errorf("a lent stack with one element counts %d bytes", n)
	}
	big := &fakeStacks{s: Stack[*int]{vals: make([]*int, scratchKeepBytes/ptrBytes+1)}}
	p.Ext = big
	if p.recycle(); cap(p.stacks.(*Stack[*int]).vals) != 0 {
		t.Error("the parser keeps a stack over the budget")
	}
}
