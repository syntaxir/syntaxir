//go:build sxir_reference_flat_document_runs

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = true

// runList is the list of the values of a recorded run in the reference build: a flat array.
type runList = []*valueimpl.Node

// runListLen returns the number of values of the list l.
func runListLen(l runList) int { return len(l) }

// runListOf returns the list of the values of the run r as runListOf of the default build does, element
// by element: the old values that the run reuses after the edit are each placed under the shift of the
// edit in positions.
func (p *Parser) runListOf(r *RunState) runList {
	if r.listMade {
		return r.list
	}
	kids := p.KidStack[r.base:]
	if len(kids) != len(r.Mid)+len(r.Post) {
		panic("internal error: state: a run's evaluated values are not its new elements")
	}
	var old runList
	if r.old != nil {
		old = r.old.List
		if len(old) != r.old.Parts.Len() {
			panic("internal error: state: an old run of a list has no list of its values")
		}
	}
	l := make(runList, 0, r.Count)
	l = append(l, old[:r.K]...)
	l = append(l, kids[:len(r.Mid)]...)
	if r.J >= 0 {
		for _, v := range old[r.J : r.J+r.T] {
			l = append(l, p.placeAt(v, int32(r.EditShift)))
		}
		l = append(l, kids[len(r.Mid):]...)
	}
	r.list, r.listMade = l, true
	return l
}

// RunList is the flat list node of the values of the run r (runListOf), and takes the run's evaluated
// values off the stack of kids.
func (p *Parser) RunList(r *RunState, start int) *valueimpl.Node {
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	if r.recorded || r.K > 0 || r.T > 0 {
		l := p.runListOf(r)
		p.TruncateKids(r.base)
		ks := p.Nodes(len(l))
		copy(ks, l)
		nd.InitElems(ks)
	} else {
		nd.InitElems(p.Kids(r.base))
	}
	return p.NewNode(nd)
}

// runListValues returns the n values of l from i, placed valueShift further in positions.
func (p *Parser) runListValues(l runList, i, n, valueShift int) []*valueimpl.Node {
	vals := make([]*valueimpl.Node, n)
	for x, v := range l[i : i+n] {
		vals[x] = p.placeAt(v, int32(valueShift))
	}
	return vals
}
