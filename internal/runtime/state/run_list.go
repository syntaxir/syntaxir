//go:build !sxir_reference_flat_document_runs

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = false

// runList is the list of the values of a recorded run (RunSpans.List): a chunked list, which a resumed
// run shares by spans.
type runList = *valueimpl.Chunked[valueimpl.Node]

// newRunList returns the list of vals, whose elements it copies.
func newRunList(vals []*valueimpl.Node) runList { return valueimpl.NewChunked(vals) }

// runListLen returns the number of values of the list l.
func runListLen(l runList) int { return l.Len() }

// runListOf returns the list of the values of the run r, which builds a list and reused elements, and keeps it for the
// list node (RunList): the old values before K, the evaluated values of Mid, the old values from J to
// J + T under the shift of the edit in positions, and the evaluated values of Post. The spans of the old
// list are shared, not copied, so the work is logarithmic in the old run and linear only in the values
// that the run evaluated, which are on the stack of kids from r.base on, those of Mid first.
func (p *Parser) runListOf(r *RunState) runList {
	if r.listMade {
		return r.list
	}
	kids := p.KidStack[r.base:]
	if len(kids) != r.Mid.Len()+r.Post.Len() {
		panic("internal error: state: a run's evaluated values are not its new elements")
	}
	old := r.old.rec.taken().List
	if old.Len() != r.old.rec.Len() {
		panic("internal error: state: an old run of a list has no list of its values")
	}
	l := old.Before(r.K, kids[:r.Mid.Len()], p.placeAt)
	if r.J >= 0 {
		tail := old.From(r.J, p.placeAt).Before(r.T, nil, p.placeAt)
		l = valueimpl.Join(l, p.shiftedList(tail, r.EditShift), p.placeAt)
		l = valueimpl.Join(l, valueimpl.NewChunked(kids[r.Mid.Len():]), p.placeAt)
	}
	r.list, r.listMade = l, true
	return l
}

// RunList is the list node of the run r of a repetition that builds a list and matched from start to
// the position (flow.resumeList), and takes the run's evaluated values off the stack of kids. A run
// that reused old elements has the chunked list of runListOf, which the memory count counts as the flat
// list of its length (chargeNodes); any other run has the flat list of its values, as a repetition outside
// a Document has, which its record shares or, when it holds its elements in Spans, copies (setValues).
func (p *Parser) RunList(r *RunState, start int, own bool) *valueimpl.Node {
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagIf(own, valueimpl.FlagFresh))
	if r.reuses() {
		c := p.runListOf(r)
		p.TruncateKids(r.base)
		p.chargeNodes(c.Len())
		nd.SetChunked(c)
	} else {
		vals := p.Kids(r.base)
		if r.rec != nil {
			r.rec.setValues(vals)
		}
		nd.InitElems(vals)
	}
	return p.NewNode(nd)
}

// chargeNodes counts a child slice of length n as Nodes(n) does, and takes none: the chunked list of a
// resumed run holds its elements in nodes of its own, and the count of its length is that of the flat
// slice, so that it does not depend on how a run's elements were shared with an earlier parse
// (spec/runtime/parsing.md#memory-limit). TestChargeNodesCountsAsNodes holds the
// two together.
func (p *Parser) chargeNodes(n int) {
	switch {
	case n == 0:
	case n > PtrChunk/4 || len(p.PtrSlab) < n && p.own != nil:
		p.MemUsed += uint64(n) * ptrBytes
	default:
		if len(p.PtrSlab) < n {
			if p.PrivatePrefixAlloc() {
				return
			}
			p.PtrSlab = make([]*valueimpl.Node, PtrChunk)
			p.MemUsed += PtrChunk * ptrBytes
		}
		p.PtrSlab = p.PtrSlab[n:]
	}
}

// shiftedList returns the values of l placed d further in positions: l under one distance, which no value
// of it visits, or, in the reference build that copies reused values (DocumentShifts false), the copies of its
// values, as the memo entries' values are copied there (placeAt).
func (p *Parser) shiftedList(l runList, d int) runList {
	if DocumentShifts || d == 0 {
		return l.Shifted(int32(d))
	}
	return valueimpl.NewChunked(l.Shifted(int32(d)).AppendTo(nil, p.placeAt))
}
