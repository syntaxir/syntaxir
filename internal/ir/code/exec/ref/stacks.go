package ref

import "slices"

// Stacks is the model of the scratch stacks on which the typed table of a parser gathers the elements of lists
// (the operations tval.mark, push, range, len, end, cut, join, take and check): the elements of each stack, as
// conformance identifiers, by its list type. A mark is a height, the number of elements below it.
type Stacks struct{ elems map[string][]int64 }

// NewStacks returns the stacks at the start of a parse, which are empty.
func NewStacks() *Stacks { return &Stacks{elems: map[string][]int64{}} }

// Elems returns the elements of the stack of list from the bottom.
func (s *Stacks) Elems(list string) []int64 { return slices.Clone(s.elems[list]) }

// Mark returns the height of the stack of list.
func (s *Stacks) Mark(list string) int { return len(s.elems[list]) }

// Push pushes the element id on the stack of list.
func (s *Stacks) Push(list string, id int64) { s.elems[list] = append(s.elems[list], id) }

// Range returns the range of the elements of the stack of list above the height mark.
func (s *Stacks) Range(list string, mark int) (start, end int) { return mark, len(s.elems[list]) }

// Len returns the number of elements of the range from start to end.
func (s *Stacks) Len(start, end int) int { return end - start }

// Cut drops the elements of the stack of list above the height mark.
func (s *Stacks) Cut(list string, mark int) { s.elems[list] = s.elems[list][:mark] }

// Take returns the elements of the stack of list from the height start to the height end.
func (s *Stacks) Take(list string, start, end int) []int64 {
	return slices.Clone(s.elems[list][start:end])
}

// MaxListLen is the maximum list length (spec/runtime/parsing.md#limits).
const MaxListLen = 1<<32 - 1

// Check reports whether a list of n elements is no longer than a list can be; if it is longer, the parse fails with
// LimitLength.
func (s *Stacks) Check(n int) bool { return n <= MaxListLen }
