//go:build sxir_reference_flat_document_runs

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = true

// runList is the list of the values of a recorded run in the reference build: a flat array.
type runList = []*valueimpl.Node

// newRunList returns the list of vals.
func newRunList(vals []*valueimpl.Node) runList { return vals }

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
	if len(kids) != r.Mid.Len()+r.Post.Len() {
		panic("internal error: state: a run's evaluated values are not its new elements")
	}
	old := r.old.rec.taken().List
	if len(old) != r.old.rec.Len() {
		panic("internal error: state: an old run of a list has no list of its values")
	}
	l := make(runList, 0, r.Count)
	l = append(l, old[:r.K]...)
	l = append(l, kids[:r.Mid.Len()]...)
	if r.J >= 0 {
		for _, v := range old[r.J : r.J+r.T] {
			l = append(l, p.placeAt(v, int32(r.EditShift)))
		}
		l = append(l, kids[r.Mid.Len():]...)
	}
	r.list, r.listMade = l, true
	return l
}

// RunList is the flat list node of the values of the run r (runListOf), and takes the run's evaluated
// values off the stack of kids.
func (p *Parser) RunList(r *RunState, start int, own bool) *valueimpl.Node {
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagIf(own, valueimpl.FlagFresh))
	if r.reuses() {
		l := p.runListOf(r)
		p.TruncateKids(r.base)
		ks := p.Nodes(len(l))
		copy(ks, l)
		nd.InitElems(ks)
	} else {
		vals := p.Kids(r.base)
		if r.rec != nil {
			r.rec.setValues(vals)
		}
		nd.InitElems(vals)
	}
	return p.NewNode(nd)
}
