//go:build sxir_reference_flat_document_runs

package valueimpl

import (
	"iter"
	"math"
)

// Parts is the run record of a repetition in a Document in its reference form (the build tag
// sxir_reference_flat_document_runs, optimization R190): the flat array of its elements, which holds
// every position as it is. It answers the same questions as the persistent tree of parts.go with the
// same results, by reading the elements it asks about, so each takes a step for each element it covers:
// a shift copies the array, a join copies both, and a search and a summary of a span scan.
type Parts[E PartElem[E, X], X comparable] struct {
	elems []E
}

// NewParts returns the run of elems. It copies elems.
func NewParts[E PartElem[E, X], X comparable](elems []E) Parts[E, X] {
	if len(elems) == 0 {
		return Parts[E, X]{}
	}
	return Parts[E, X]{elems: append([]E(nil), elems...)}
}

// Len returns the number of elements of p.
func (p Parts[E, X]) Len() int { return len(p.elems) }

// At returns the element i of p. It panics if i is out of the range [0, Len()).
func (p Parts[E, X]) At(i int) E {
	if i < 0 || i >= len(p.elems) {
		panic("valueimpl: parts index out of range")
	}
	return p.elems[i]
}

// Window returns the elements of p as one window: all of them, from the index 0, which the caller must
// not change. It panics if i is out of the range [0, Len()).
func (p Parts[E, X]) Window(i int) (win []E, base int, owned bool) {
	if i < 0 || i >= len(p.elems) {
		panic("valueimpl: parts index out of range")
	}
	return p.elems, 0, false
}

// Range returns the summary of the n elements of p from the index from, combined one by one. It panics
// unless 0 <= from and from+n <= Len().
func (p Parts[E, X]) Range(from, n int) PartSummary[X] {
	if from < 0 || n < 0 || from+n > len(p.elems) {
		panic("valueimpl: parts range out of range")
	}
	var sum PartSummary[X]
	for _, e := range p.elems[from : from+n] {
		sum = sum.Then(e.Summarize())
	}
	return sum
}

// Shift returns p with every position of every element moved by delta, in a copy.
func (p Parts[E, X]) Shift(delta int) Parts[E, X] {
	if delta == 0 || len(p.elems) == 0 {
		return p
	}
	out := make([]E, len(p.elems))
	for i, e := range p.elems {
		out[i] = e.Shifted(delta)
	}
	return Parts[E, X]{elems: out}
}

// All returns the elements of p in order, with the index of each.
func (p Parts[E, X]) All() iter.Seq2[int, E] {
	return func(yield func(int, E) bool) {
		for i, e := range p.elems {
			if !yield(i, e) {
				return
			}
		}
	}
}

// Split returns the elements of p before i and those from i, those of Before and From.
func (p Parts[E, X]) Split(i int) (Parts[E, X], Parts[E, X]) { return p.Before(i, nil), p.From(i) }

// Before returns the elements of p before i, followed by those of then, in a copy; without elements in
// then they share the array of p, and their capacity ends at i, so that appending copies them. It panics if i is out of the range [0, Len()].
func (p Parts[E, X]) Before(i int, then []E) Parts[E, X] {
	if i < 0 || i > len(p.elems) {
		panic("valueimpl: parts split out of range")
	}
	return JoinParts(Parts[E, X]{elems: p.elems[:i:i]}, NewParts[E, X](then))
}

// From returns the elements of p from i on, which share its array. It panics if i is out of the range
// [0, Len()].
func (p Parts[E, X]) From(i int) Parts[E, X] {
	if i < 0 || i > len(p.elems) {
		panic("valueimpl: parts split out of range")
	}
	return Parts[E, X]{elems: p.elems[i:]}
}

// JoinParts returns the elements of a followed by those of b, in a copy.
func JoinParts[E PartElem[E, X], X comparable](a, b Parts[E, X]) Parts[E, X] {
	switch {
	case len(a.elems) == 0:
		return b
	case len(b.elems) == 0:
		return a
	}
	return Parts[E, X]{elems: append(append(make([]E, 0, len(a.elems)+len(b.elems)), a.elems...), b.elems...)}
}

// find returns the index, from on, of the first element whose summary satisfies test, or -1.
func (p Parts[E, X]) find(from, limit int, test partTest) int {
	for i := max(from, 0); i < len(p.elems); i++ {
		s := p.elems[i].Summarize()
		if holds(test, &s, limit) {
			return i
		}
	}
	return -1
}

// FirstExaminedPast returns the index of the first element from from on that examined input
// beyond limit (its examined end exceeds limit), or -1 when there is none.
func (p Parts[E, X]) FirstExaminedPast(from, limit int) int {
	return p.find(from, limit, examinedPast)
}

// FirstStartAtLeast returns the index of the first element from from on that starts at or after
// at, or -1 when there is none. The starts of the elements must increase.
func (p Parts[E, X]) FirstStartAtLeast(from, at int) int {
	return p.find(from, at, startAtLeast)
}

// FirstFromBelow returns the index of the first element from from on that examined input before
// limit (its least examined start is below limit), or -1 when there is none.
func (p Parts[E, X]) FirstFromBelow(from, limit int) int {
	return p.find(from, limit, fromBelow)
}

// PartsFull is the greatest length: the reference form cuts no leaf (parts_build.go).
const PartsFull = math.MaxInt

// PartsBuilder gathers the elements of a run in order and builds their Parts, as the array that it gathers.
type PartsBuilder[E PartElem[E, X], X comparable] struct {
	Last []E // the elements, to which the caller appends each
}

// Cut is not called, since Last holds fewer than PartsFull elements.
func (b *PartsBuilder[E, X]) Cut() { panic("valueimpl: the reference form cuts no leaf") }

// Len returns the number of elements that b holds.
func (b *PartsBuilder[E, X]) Len() int { return len(b.Last) }

// Leaf returns the elements that b holds when a leaf of the tree of parts.go would hold them, and false when
// they are more. They are valid until b changes.
func (b *PartsBuilder[E, X]) Leaf() ([]E, bool) {
	if len(b.Last) > chunkMax {
		return nil, false
	}
	return b.Last, true
}

// Finish returns the run of the elements that b holds, which b keeps until Reset. It copies them.
func (b *PartsBuilder[E, X]) Finish() Parts[E, X] { return NewParts[E, X](b.Last) }

// Reset empties b, whose storage for the elements stays for the next ones. The caller clears Last before, so
// that the storage refers to nothing.
func (b *PartsBuilder[E, X]) Reset() { b.Last = b.Last[:0] }
