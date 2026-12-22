package libgo

// DeepWalk keeps a walk of generated code over a value that may nest without bound (the conversion of
// a Node result into typed values, the copies of a typed Document's values) off the goroutine stack
// past the nesting deepFrom (design record 094, "Library Walks"). The walk fills a value that holds
// others (the elements of a tuple or list, the fields of a struct) in place while fewer than deepFrom
// fills are open on the host stack, and past that leaves the fill to the walk (Later), which runs it
// when the conversion ends (Drain). A fill that the walk leaves writes into a value that the walk has
// already returned (a slice's elements, a struct behind a pointer), so the values are complete when
// the walk has drained; a value that code copies by value before then, such as the node that a node of
// a named node type embeds, holds only fields that are set when it is made.
//
// DeepWalk is for generated parsers; not a stable API.
type DeepWalk struct {
	// depth is the number of fills open on the host stack.
	depth int
	// later are the fills left to the walk, in the order the walk left them, and done the number that
	// have run.
	later []func()
	done  int
}

// Deep reports whether a fill must be left to the walk (Later) rather than run in place.
func (w *DeepWalk) Deep() bool { return w.depth >= deepFrom }

// Enter opens a fill that runs in place.
func (w *DeepWalk) Enter() { w.depth++ }

// Leave closes the fill that Enter opened.
func (w *DeepWalk) Leave() { w.depth-- }

// Later leaves the fill f to the walk.
func (w *DeepWalk) Later(f func()) { w.later = append(w.later, f) }

// Pending reports whether fills left to the walk have yet to run.
func (w *DeepWalk) Pending() bool { return w.done < len(w.later) }

// Drain runs the fills left to the walk, and those that they leave in turn, each with no fill open on
// the host stack. A fill may drain the walk again (a copy that finishes within a copy): the inner drain
// runs every fill left, so the outer one ends with it, and each gives back the fills open where it was
// called.
func (w *DeepWalk) Drain() {
	open := w.depth
	for w.done < len(w.later) {
		f := w.later[w.done]
		w.later[w.done] = nil
		w.done++
		w.depth = 0
		f()
	}
	w.later, w.done, w.depth = w.later[:0], 0, open
}
