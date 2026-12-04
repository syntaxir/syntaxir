//go:build !sxir_reference_flat_document_runs

package state

import (
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// FlatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// run records are flat arrays and the lists of resumed runs are flat lists built element by element.
const FlatDocumentRuns = false

// runList is the list of the values of a run that ResumeRepeat builds. A run of fewer elements than a
// Document records (minRecordedLen, or what the tuning sets) keeps its values in first and ends as a flat list, as every run
// did before lists were chunked: it has no record to share a list with, and a chunked list would cost
// it a builder, a leaf, a tree node and a handle. A longer run spills them into the chunked list: the
// list acc of the values before those that b holds, which the run evaluated since.
type runList struct {
	first   [minRecordedLen - 1]*value.Node
	n       int // the values in first, while the run has not spilled
	limit   int // the values that first holds: fewer than a record has (the tuning may lower them)
	spilled bool
	acc     *valueimpl.Chunked[value.Node]
	b       valueimpl.ChunkedBuilder[value.Node]
}

func (l *runList) begin(p *Parser) {
	l.limit = min(len(l.first), max(p.tune.minRecorded()-1, 0))
}

// add appends the value v of an element that the run evaluated or moved.
func (l *runList) add(_ *Parser, v *value.Node) {
	if !l.spilled {
		if l.n < l.limit {
			l.first[l.n] = v
			l.n++
			return
		}
		l.spill()
	}
	l.b.Append(v)
}

// spill moves the values of first to the builder, for a run that no longer fits in first.
func (l *runList) spill() {
	l.spilled = true
	for _, v := range l.first[:l.n] {
		l.b.Append(v)
	}
	l.n = 0
}

// drop discards the list of a run that failed.
func (l *runList) drop(*Parser) {}

func (l *runList) flush() {
	l.spill()
	l.acc = valueimpl.Join(l.acc, l.b.Finish())
}

// close ends the list: it is the list of the run r, which its record keeps.
func (l *runList) close(_ *Parser, r *RunState) {
	if !l.spilled {
		return // fewer elements than a record holds
	}
	l.flush()
	r.list = l.acc
}

// takeQueued adds the values of the elements that a replay queued in r to the list, if build, and
// hands them all out (the next replay starts its own queue). They are the span of the old run's list,
// joined whole, with the values that moving the elements changed (runOld.moved) replaced.
func (l *runList) takeQueued(_ *Parser, r *RunState, build bool) {
	n, o := r.Pending, r.old
	if build {
		// The old run recorded this list (RunRecord.List): the same site records it on every parse.
		_, rest := o.List.Split(o.out)
		span, _ := rest.Split(n)
		j, k := o.movedFrom(o.out), o.movedFrom(o.out+n)
		switch {
		case j == k:
			l.flush()
			l.acc = valueimpl.Join(l.acc, span)
		case (k-j)*movedDense > n:
			for i, v := range span.All() {
				if j < k && o.moved[j].at == o.out+i {
					v = o.moved[j].v
					j++
				}
				l.add(nil, v)
			}
		default:
			for _, m := range o.moved[j:k] {
				span = span.With(m.at-o.out, m.v)
			}
			l.flush()
			l.acc = valueimpl.Join(l.acc, span)
		}
		o.out += n
	} else {
		o.out += n
	}
	r.Pending = 0
}

// give makes the list of the run r the elements of the node nd, which counts the elements as the flat
// list does.
func (l *runList) give(p *Parser, nd *nodes.Data, r *RunState) {
	if !l.spilled {
		ks := p.Nodes(l.n)
		copy(ks, l.first[:l.n])
		nd.InitElems(ks)
		return
	}
	p.chargeNodes(r.list.Len())
	nd.SetChunked(r.list)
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
			p.PtrSlab = make([]*value.Node, PtrChunk)
			p.MemUsed += PtrChunk * ptrBytes
		}
		p.PtrSlab = p.PtrSlab[n:]
	}
}
