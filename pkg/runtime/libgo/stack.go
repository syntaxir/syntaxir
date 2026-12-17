package libgo

import "unsafe"

// Stack is the scratch stack on which a generated parser gathers the elements of the lists of one type
// before it makes each list at its exact size (Take). It lives as long as the parse. The elements above a
// height that the parse cuts stay reachable until others take their places.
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

// Take returns a new list of the elements [start, end), allocated from c (AllocSlice).
func (s *Stack[T]) Take(c *Chunk[T], start, end int) []T {
	out := AllocSlice(c, end-start)
	copy(out, s.vals[start:end])
	return out
}

// MemoryBytes returns the bytes that the stack holds.
func (s *Stack[T]) MemoryBytes() uint64 {
	var v T
	return uint64(cap(s.vals)) * uint64(unsafe.Sizeof(v))
}
