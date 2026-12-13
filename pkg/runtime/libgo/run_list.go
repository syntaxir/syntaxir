//go:build !sxir_reference_flat_document_runs

package libgo

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// flatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const flatDocumentRuns = false

// runList is the list of the values of a recorded run of a Node parse (runRecord.list): a chunked list,
// which a resumed run shares by spans.
type runList = *valueimpl.Chunked[valueimpl.Node]

// runListLen returns the number of values of l.
func runListLen(l runList) int { return l.Len() }

// runListOf returns the list of the values of the run r, which builds a list, and keeps it for the list
// node (ResumeList): the old values before K, the evaluated values of mid, the old values from J to J + T
// under the shift of the edit in positions, and the evaluated values of post. The spans of the old list
// are shared, not copied, so the work is logarithmic in the old run and linear only in the values that
// the run evaluated, which are on the stack of kids from r.base on, those of mid first.
func (p *Parser) runListOf(r *RunState) runList {
	if r.listMade {
		return r.list
	}
	kids := p.KidStack[r.base:]
	if len(kids) != len(r.mid)+len(r.post) {
		panic("internal error: libgo: a run's evaluated values are not its new elements")
	}
	if r.oldList.Len() != r.old.Len() {
		panic("internal error: libgo: an old run of a list has no list of its values")
	}
	l, _ := r.oldList.Split(r.K, p.placeAt)
	l = valueimpl.Join(l, valueimpl.NewChunked(kids[:len(r.mid)]), p.placeAt)
	if r.J >= 0 {
		_, rest := r.oldList.Split(r.J, p.placeAt)
		tail, _ := rest.Split(r.T, p.placeAt)
		l = valueimpl.Join(l, p.shiftedList(tail, r.EditShift), p.placeAt)
		l = valueimpl.Join(l, valueimpl.NewChunked(kids[len(r.mid):]), p.placeAt)
	}
	l = valueimpl.Join(l, r.tailList, p.placeAt)
	r.list, r.listMade = l, true
	return l
}

// listOfRun returns the list node of the chunked list of the run r over [start, end), and takes the run's
// evaluated values off the stack of kids. The memory count counts the list as the flat list of its length
// (chargeNodes).
func (p *Parser) listOfRun(r *RunState, start, end int32) *valueimpl.Node {
	c := p.runListOf(r)
	p.DropKids(r.base)
	p.chargeNodes(c.Len())
	n := p.NewBranch(ListKind, start, end, nil)
	D(n).SetChunked(c)
	return n
}

// chargeNodes counts a child slice of length n as Nodes(n) does, and takes none: the chunked list of a
// resumed run holds its elements in nodes of its own, and the count of its length is that of the flat
// slice, so that it does not depend on how a run's elements were shared with an earlier parse.
func (p *Parser) chargeNodes(n int) {
	switch {
	case n == 0:
	case n > ptrChunk/4:
		p.memUsed += uint64(n) * ptrBytes
	default:
		if len(p.ptrSlab) < n {
			p.ptrSlab = make([]*valueimpl.Node, ptrChunk)
			p.memUsed += ptrChunk * ptrBytes
		}
		p.ptrSlab = p.ptrSlab[n:]
	}
}

// shiftedList returns the values of l placed d further in positions: l under one distance, which no value
// of it visits, or, in the reference build that copies reused values (documentShifts false), the copies of its
// values, as the memo entries' values are copied there (placeAt).
func (p *Parser) shiftedList(l runList, d int) runList {
	if documentShifts || d == 0 {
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

// runListNode returns the list node of l over [start, end), which shares l's spans.
func (p *Parser) runListNode(l runList, start, end int32) *valueimpl.Node {
	n := p.NewBranch(ListKind, start, end, nil)
	if l.Len() > 0 {
		D(n).SetChunked(l)
	}
	return n
}

// runListAppend appends the values of l to dst.
func runListAppend(p *Parser, dst []*valueimpl.Node, l runList) []*valueimpl.Node {
	return l.AppendTo(dst, p.placeAt)
}
