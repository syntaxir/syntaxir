//go:build !sxir_reference_flat_document_runs

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = false

// runList is the list of the values of a recorded run (RunRecord.List): a chunked list, which a resumed
// run shares by spans.
type runList = *valueimpl.Chunked[valueimpl.Node]

// runListLen returns the number of values of the list l.
func runListLen(l runList) int { return l.Len() }

// runListOf returns the list of the values of the run r, which builds a list, and keeps it for the
// list node (RunList): the old values before K, the evaluated values of Mid, the old values from J to
// J + T under the shift of the edit in positions, and the evaluated values of Post. The spans of the old
// list are shared, not copied, so the work is logarithmic in the old run and linear only in the values
// that the run evaluated, which are on the stack of kids from r.base on, those of Mid first.
func (p *Parser) runListOf(r *RunState) runList {
	if r.listMade {
		return r.list
	}
	kids := p.KidStack[r.base:]
	if len(kids) != len(r.Mid)+len(r.Post) {
		panic("internal error: state: a run's evaluated values are not its new elements")
	}
	var l, old runList
	if r.old != nil {
		old = r.old.List
		if old.Len() != r.old.Parts.Len() {
			panic("internal error: state: an old run of a list has no list of its values")
		}
	}
	l, _ = old.Split(r.K, p.placeAt)
	l = valueimpl.Join(l, valueimpl.NewChunked(kids[:len(r.Mid)]), p.placeAt)
	if r.J >= 0 {
		_, rest := old.Split(r.J, p.placeAt)
		tail, _ := rest.Split(r.T, p.placeAt)
		l = valueimpl.Join(l, p.shiftedList(tail, r.EditShift), p.placeAt)
		l = valueimpl.Join(l, valueimpl.NewChunked(kids[len(r.Mid):]), p.placeAt)
	}
	l = valueimpl.Join(l, r.tailList, p.placeAt)
	r.list, r.listMade = l, true
	return l
}

// RunList is the list node of the run r of a repetition that builds a list and matched from start to
// the position (flow.resumeList), and takes the run's evaluated values off the stack of kids. A run
// that its record keeps, or that reused old elements, has the chunked list of runListOf, which the
// memory count counts as the flat list of its length (chargeNodes); any other run, which no old run
// supplied and which is too short to record, has the flat list of its values, as a repetition outside
// a Document has.
func (p *Parser) RunList(r *RunState, start int) *valueimpl.Node {
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	if r.recorded || r.K > 0 || r.T > 0 || r.tail.Len() > 0 {
		c := p.runListOf(r)
		p.TruncateKids(r.base)
		p.chargeNodes(c.Len())
		nd.SetChunked(c)
	} else {
		nd.InitElems(p.Kids(r.base))
	}
	return p.NewNode(nd)
}

// chargeNodes counts a child slice of length n as Nodes(n) does, and takes none: the chunked list of a
// resumed run holds its elements in nodes of its own, and the count of its length is that of the flat
// slice, so that it does not depend on how a run's elements were shared with an earlier parse
// (spec/runtime/parsing.md#memory-limit). TestChargeNodesCountsAsNodes holds the two together.
func (p *Parser) chargeNodes(n int) {
	switch {
	case n == 0:
	case n > PtrChunk/4:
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

// runListValues returns the n values of l from i, placed valueShift further in positions.
func (p *Parser) runListValues(l runList, i, n, valueShift int) []*valueimpl.Node {
	_, rest := l.Split(i, p.placeAt)
	span, _ := rest.Split(n, p.placeAt)
	return span.Shifted(int32(valueShift)).AppendTo(nil, p.placeAt)
}

// newRunList returns the list of vals, which it copies.
func newRunList(vals []*valueimpl.Node) runList { return valueimpl.NewChunked(vals) }

// joinRunList returns the list of the values of a, then those of b, which share their spans with them.
func joinRunList(p *Parser, a, b runList) runList { return valueimpl.Join(a, b, p.placeAt) }

// splitRunList returns the values of l before i and from i, which share their spans with l.
func splitRunList(p *Parser, l runList, i int) (runList, runList) { return l.Split(i, p.placeAt) }

// runListAppend appends the values of l to dst.
func runListAppend(p *Parser, dst []*valueimpl.Node, l runList) []*valueimpl.Node {
	return l.AppendTo(dst, p.placeAt)
}

// runListNode returns the list node of l from start to the position, which shares l's spans.
func (p *Parser) runListNode(l runList, start int) *valueimpl.Node {
	nd := valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), valueimpl.FlagFresh)
	if l.Len() > 0 {
		nd.SetChunked(l)
	}
	return p.NewNode(nd)
}
