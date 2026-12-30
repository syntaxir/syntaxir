package libgo

import "unsafe"

// Stack is the scratch stack on which a generated parser gathers the elements of the lists of one type
// before it makes each list at its exact size and copies them there (Take). The elements above a height that the parse cuts stay
// reachable until others take their places or the parse ends. The pooled parser keeps the stack for later
// parses (StackSet). The memory count holds the stacks of a parse together, at the most bytes that they have
// held at one moment (THolder): CutHeld records them before it cuts.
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

// Cut drops the elements above the height n, in a parser without budget controls, which counts no memory.
func (s *Stack[T]) Cut(n int) { s.vals = s.vals[:n] }

// CutHeld drops the elements above the height n, after p has recorded what its working stacks hold.
func (s *Stack[T]) CutHeld(p *TParser, n int) {
	p.noteStacks()
	s.vals = s.vals[:n]
}

// Take fills the new list out with the elements from the height start on and returns it. The parser allocates
// the list, since how it stores its values depends on the options that it was generated with.
func (s *Stack[T]) Take(out []T, start int) []T {
	copy(out, s.vals[start:start+len(out)])
	return out
}

// From returns the n elements from the height start on, until the next push. The parser reads them where it makes
// the elements of a list from them, so that the stack holds no node that a failure would leave behind.
func (s *Stack[T]) From(start, n int) []T { return s.vals[start : start+n] }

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

// MemoryBytes returns the bytes of the elements on the stack.
func (s *Stack[T]) MemoryBytes() uint64 {
	var v T
	return uint64(len(s.vals)) * uint64(unsafe.Sizeof(v))
}

// THolder is implemented by the storage of the typed values of a generated parser that has working stacks of its
// own: a stack for each Go type of the elements of a list (Stack). HeldBytes returns the bytes that they hold now.
// They and TParser.KidStack do the work of one stack that holds elements of every type, so the memory count holds
// them at the most bytes that all of them have held at one moment. The sum of their own peaks would count together
// what the parse never held together.
//
// THolder is for generated parsers; not a stable API.
type THolder interface{ HeldBytes() uint64 }

// noteHeld records the bytes that KidStack and the stacks of p.holder hold now, and returns the most that they
// have held at one moment. The sum can have a new maximum only where one of them has just grown, and it is
// recorded before each of them is cut and when the count reads it, so a push records nothing. It is not inlined, so
// that noteStacks is: a parse without a finite Memory limit then cuts a stack without a call.
//
//go:noinline
func (p *TParser) noteHeld() uint64 {
	p.heldPeak = max(p.heldPeak, uint64(len(p.KidStack))*anyBytes+p.holder.HeldBytes())
	return p.heldPeak
}

// noteStacks records what the working stacks hold, before one of them is cut, in a parse that has a holder.
func (p *TParser) noteStacks() {
	if usedFeatures&featureBudget != 0 && p.holder != nil {
		p.noteHeld()
	}
}
