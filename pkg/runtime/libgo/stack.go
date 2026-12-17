package libgo

import "unsafe"

// Stack is the scratch stack on which a generated parser gathers the elements of the lists of one type
// before it makes each list at its exact size and copies them there (Take). The elements above a height that the parse cuts stay
// reachable until others take their places or the parse ends. The pooled parser keeps the stack for later
// parses (StackSet).
//
// Stack is for generated parsers; not a stable API.
type Stack[T any] struct{ vals []T }

// StackRange is the range [Start, End) of the elements of a Stack.
//
// StackRange is for generated parsers; not a stable API.
type StackRange struct{ Start, End int }

// Len returns the number of elements of the range.
func (r StackRange) Len() int { return r.End - r.Start }

// Len returns the height of the stack.
func (s *Stack[T]) Len() int { return len(s.vals) }

// Push pushes v.
func (s *Stack[T]) Push(v T) { s.vals = append(s.vals, v) }

// Cut drops the elements above the height n.
func (s *Stack[T]) Cut(n int) { s.vals = s.vals[:n] }

// Take fills the new list out with the elements from the height start on and returns it. The parser allocates
// the list, since how it stores its values depends on the options that it was generated with.
func (s *Stack[T]) Take(out []T, start int) []T {
	copy(out, s.vals[start:start+len(out)])
	return out
}

// Keep makes s the empty stack that the next parse starts with, as the pooled parser keeps its own
// stacks: cleared over its capacity if it fits the budget b, and without storage otherwise.
func (s *Stack[T]) Keep(b *StackBudget) {
	var v T
	s.vals = keepStack(b, s.vals, uint64(unsafe.Sizeof(v)))
}

// StackBudget is what remains of the storage that a pooled parser may keep.
//
// StackBudget is for generated parsers; not a stable API.
type StackBudget = keepBudget

// StackSet is implemented by the storage of the typed values of a generated parser that has scratch
// stacks. The pooled parser hands the stacks of an earlier parse of the same parser to LendStacks before
// the parse, nil if it has none, and takes what KeepStacks returns after it. Under a finite Memory limit
// it has none, as for its own stacks, so that the count does not depend on earlier parses.
//
// StackSet is for generated parsers; not a stable API.
type StackSet interface {
	LendStacks(kept any)
	KeepStacks(b *StackBudget) any
}

// MemoryBytes returns the bytes that the stack holds.
func (s *Stack[T]) MemoryBytes() uint64 {
	var v T
	return uint64(cap(s.vals)) * uint64(unsafe.Sizeof(v))
}
