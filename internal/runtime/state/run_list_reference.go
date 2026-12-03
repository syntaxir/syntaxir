//go:build sxir_reference_flat_document_runs

package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = true

// runList is the list of the values of a run in the reference build: the values above base on the stack
// of kids, one for each element, evaluated or replayed.
type runList struct{ base int }

func (l *runList) begin(p *Parser) { l.base = len(p.KidStack) }

// add pushes the value v of an element that the run evaluated.
func (l *runList) add(p *Parser, v *value.Node) { p.KidStack = append(p.KidStack, v) }

// drop discards the values of a run that failed.
func (l *runList) drop(p *Parser) { p.TruncateKids(l.base) }

func (l *runList) close(*Parser, *RunState) {}

// takeQueued pushes the values of the elements that a replay queued in r, if build, one at a time as
// the element-wise run hands them out.
func (l *runList) takeQueued(p *Parser, r *RunState, build bool) {
	for r.Pending > 0 {
		v := r.handOut()
		if build {
			p.KidStack = append(p.KidStack, v)
		}
	}
}

// give makes the flat list of the values the elements of the node nd.
func (l *runList) give(p *Parser, nd *nodes.Data, _ *RunState) { nd.InitElems(p.Kids(l.base)) }
