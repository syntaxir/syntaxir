//go:build sxir_reference_flat_document_runs

package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// flatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const flatDocumentRuns = true

// runList is the list of the values of a recorded run in the reference build: a flat array.
type runList = []*valueimpl.Node

// runListLen returns the number of values of l.
func runListLen(l runList) int { return len(l) }

// runListOf returns the list of the values of the run r as runListOf of the default build does, element by
// element: the old values that the run reuses after the edit are each placed under the shift of the edit
// in positions.
func (p *Parser) runListOf(r *RunState) runList {
	if r.listMade {
		return r.list
	}
	kids := p.KidStack[r.base:]
	if len(kids) != len(r.mid)+len(r.post) {
		panic("internal error: libgo: a run's evaluated values are not its new elements")
	}
	if len(r.oldList) != r.old.Len() {
		panic("internal error: libgo: an old run of a list has no list of its values")
	}
	l := make(runList, 0, r.Count)
	l = append(l, r.oldList[:r.K]...)
	l = append(l, kids[:len(r.mid)]...)
	if r.J >= 0 {
		for _, v := range r.oldList[r.J : r.J+r.T] {
			l = append(l, p.placeAt(v, int32(r.EditShift)))
		}
		l = append(l, kids[len(r.mid):]...)
	}
	l = append(l, r.tailList...)
	r.list, r.listMade = l, true
	return l
}

// listOfRun returns the flat list node of the values of the run r over [start, end) (runListOf), and takes
// the run's evaluated values off the stack of kids.
func (p *Parser) listOfRun(r *RunState, start, end int32) *valueimpl.Node {
	l := p.runListOf(r)
	p.DropKids(r.base)
	ks := p.Nodes(len(l))
	copy(ks, l)
	return p.NewBranch(ListKind, start, end, ks)
}

// runListValues returns the n values of l from i, placed valueShift further in positions.
func (p *Parser) runListValues(l runList, i, n, valueShift int) []*valueimpl.Node {
	vals := make([]*valueimpl.Node, n)
	for x, v := range l[i : i+n] {
		vals[x] = p.placeAt(v, int32(valueShift))
	}
	return vals
}

// newRunList returns the list of vals, which it copies.
func newRunList(vals []*valueimpl.Node) runList { return append(runList(nil), vals...) }

// joinRunList returns the list of the values of a, then those of b: a copy of both, unless one is empty.
func joinRunList(_ *Parser, a, b runList) runList {
	switch {
	case len(a) == 0:
		return b
	case len(b) == 0:
		return a
	}
	return append(append(make(runList, 0, len(a)+len(b)), a...), b...)
}

// splitRunList returns the values of l before i and from i.
func splitRunList(_ *Parser, l runList, i int) (runList, runList) { return l[:i:i], l[i:] }

// runListNode returns the flat list node of a copy of l over [start, end).
func (p *Parser) runListNode(l runList, start, end int32) *valueimpl.Node {
	ks := p.Nodes(len(l))
	copy(ks, l)
	return p.NewBranch(ListKind, start, end, ks)
}

// runListAppend appends the values of l to dst.
func runListAppend(_ *Parser, dst []*valueimpl.Node, l runList) []*valueimpl.Node {
	return append(dst, l...)
}

// shiftedList returns copies of the values of l placed d further in positions (placeAt).
func (p *Parser) shiftedList(l runList, d int) runList {
	if d == 0 {
		return l
	}
	out := make(runList, len(l))
	for x, v := range l {
		out[x] = p.placeAt(v, int32(d))
	}
	return out
}
