//go:build sxir_reference_flat_document_runs

package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// flatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const flatDocumentRuns = true

// runList is the list of the values of a recorded run in the reference build: a flat array.
type runList = []*valueimpl.Node

// newRunList returns the list of vals.
func newRunList(vals []*valueimpl.Node) runList { return vals }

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
	if len(kids) != r.mid.Len()+r.post.Len() {
		panic("internal error: libgo: a run's evaluated values are not its new elements")
	}
	old := r.old.rec.taken().list
	if len(old) != r.old.rec.len() {
		panic("internal error: libgo: an old run of a list has no list of its values")
	}
	l := make(runList, 0, r.Count)
	l = append(l, old[:r.K]...)
	l = append(l, kids[:r.mid.Len()]...)
	if r.J >= 0 {
		for _, v := range old[r.J : r.J+r.T] {
			l = append(l, p.placeAt(v, int32(r.EditShift)))
		}
		l = append(l, kids[r.mid.Len():]...)
	}
	r.list, r.listMade = l, true
	return l
}

// listOfRun returns the flat list node of the values of the run r over [start, end) (runListOf), and takes
// the run's evaluated values off the stack of kids; flags are those of NewBranch.
func (p *Parser) listOfRun(r *RunState, start, end int32, flags valueimpl.Flags) *valueimpl.Node {
	l := p.runListOf(r)
	p.DropKids(r.base)
	ks := p.Nodes(len(l))
	copy(ks, l)
	return p.NewBranch(ListKind, start, end, ks, flags)
}
