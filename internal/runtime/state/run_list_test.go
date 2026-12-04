//go:build !sxir_budget_controls_reference && !sxir_reference_flat_document_runs

package state

import (
	"math/rand/v2"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// listOfValues returns the values of the list l in order.
func listOfValues(l *valueimpl.Chunked[value.Node]) []*value.Node {
	var out []*value.Node
	for _, v := range l.All() {
		out = append(out, v)
	}
	return out
}

// TestRunQueueIsRunNextWithoutTheHandOut runs the same old run twice, once as ResumeRepeat takes it (runQueue,
// then takeQueued) and once as the loops of the VMs do (RunNext one element at a time), after edits that move
// the elements after them by zero and by other amounts and for runs of different lengths, and holds the
// values, the statistics and the state of the two runs to each other. The list that the first builds is the
// one that the second gathers, in the same order and with the same nodes, whichever of the spans of the old
// run it shares and whichever it copies.
func TestRunQueueIsRunNextWithoutTheHandOut(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 2, 40, 300, 5000} {
		for _, delta := range []int{0, 7} {
			for _, editAt := range []int{0, 1, n / 2, n - 1, n} {
				if editAt < 0 || editAt > n {
					continue
				}
				// n elements of length 2 each; the edit replaces the first byte of element editAt (or appends at the end).
				editStart := 2*editAt + 1
				if editAt == n {
					editStart = 2 * n
				}
				edit := DocEdit{Start: editStart, End: editStart, Delta: delta}
				// Each run has its own values: moving them changes them.
				mk := func() (*Parser, *RunState, []*value.Node) {
					old := oldRun(n, nil)
					vals := make([]*value.Node, n)
					for i := range old {
						vals[i] = nodes.Ptr(nodes.Data{Start: int32(old[i].Start), End: int32(old[i].end)})
						old[i].V = vals[i]
					}
					p := docParser()
					p.Edits, p.Gen = []DocEdit{edit}, 1
					p.lw = 1 << 30
					r := &RunState{}
					p.RunInit(r, 1, 0, -1, true)
					RunWithOldList(r, NewRunParts(old), valueimpl.NewChunked(vals))
					r.EditStart, r.EditEnd, r.EditDelta = edit.Start, edit.End, edit.Delta
					r.Moved = false
					p.Pos = 0
					return p, r, vals
				}
				name := func() string {
					return "n=" + strconv.Itoa(n) + " delta=" + strconv.Itoa(delta) + " edit=" + strconv.Itoa(editAt)
				}
				// Both runs replay what they can, evaluate the one element that the edit changed (as a new value of
				// length 2+delta from the start of its element), and replay what is left after it, resynced.
				drive := func(p *Parser, r *RunState, queue bool) []*value.Node {
					var out []*value.Node
					var list runList
					evaluated := false
					for p.RunMore(r) {
						if queue {
							if p.runQueue(r) {
								list.takeQueued(p, r, true)
								continue
							}
						} else if v, ok := p.RunNext(r); ok {
							out = append(out, v)
							continue
						}
						if evaluated || editAt == n {
							break
						}
						evaluated = true
						v := nodes.Ptr(nodes.Data{Start: int32(2 * editAt), End: int32(2*editAt + 2 + delta)})
						p.RunBegin(r)
						p.Pos = 2*editAt + 2 + delta
						p.RunEnd(r, true, v)
						if queue {
							list.add(p, v)
						} else {
							out = append(out, v)
						}
					}
					if queue {
						list.close(p, r)
						return listOfValues(r.list)
					}
					return out
				}
				pq, rq, valsq := mk()
				pn, rn, _ := mk()
				want, got := drive(pq, rq, true), drive(pn, rn, false)
				if len(want) != len(got) {
					t.Fatalf("%s: queue took %d elements, RunNext %d", name(), len(want), len(got))
				}
				shared := 0
				for i := range want {
					if nodes.D(want[i]).Start != nodes.D(got[i]).Start || nodes.D(want[i]).End != nodes.D(got[i]).End {
						t.Fatalf("%s: element %d is [%d,%d), RunNext's [%d,%d)", name(), i,
							nodes.D(want[i]).Start, nodes.D(want[i]).End, nodes.D(got[i]).Start, nodes.D(got[i]).End)
					}
					if i < len(valsq) && want[i] == valsq[i] {
						shared++
					}
				}
				// The values that the edit did not move are the old run's own, joined whole; at least the
				// prefix before the edit is.
				if shared < editAt {
					t.Fatalf("%s: %d of the first %d values are the old run's", name(), shared, editAt)
				}
				if rq.Count != rn.Count || rq.Done != rn.Done || rq.K != rn.K || rq.J != rn.J || rq.T != rn.T ||
					pq.Pos != pn.Pos || pq.Resumed != pn.Resumed || pq.Stats.Reused != pn.Stats.Reused ||
					pq.Hw != pn.Hw || pq.lw != pn.lw {
					t.Fatalf("%s: queue leaves %+v pos %d; RunNext %+v pos %d", name(), *rq, pq.Pos, *rn, pn.Pos)
				}
				if rq.Pending != 0 {
					t.Fatalf("%s: %d values left queued", name(), rq.Pending)
				}
			}
		}
	}
}

// TestChargeNodesCountsAsNodes holds chargeNodes to Nodes: after any sequence of lengths, from empty to
// beyond the largest slice that comes from a chunk, the memory counted, the chunks taken and what is left
// of the current chunk are the same, so that a chunked list of a resumed run counts what the flat list did.
func TestChargeNodesCountsAsNodes(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(9, 1))
	sizes := []int{0, 1, 2, 7, 100, PtrChunk/4 - 1, PtrChunk / 4, PtrChunk/4 + 1, PtrChunk - 1, PtrChunk, PtrChunk + 1, 3 * PtrChunk}
	for round := 0; round < 200; round++ {
		a, b := docParser(), docParser()
		for k := 0; k < 40; k++ {
			n := sizes[rng.IntN(len(sizes))]
			if rng.IntN(3) == 0 {
				n = rng.IntN(PtrChunk / 2)
			}
			a.Nodes(n)
			b.chargeNodes(n)
			if a.MemUsed != b.MemUsed || len(a.PtrSlab) != len(b.PtrSlab) || a.NodeChunks != b.NodeChunks {
				t.Fatalf("round %d after %d lengths: Nodes leaves %d bytes, %d left, %d chunks; chargeNodes %d, %d, %d",
					round, k+1, a.MemUsed, len(a.PtrSlab), a.NodeChunks, b.MemUsed, len(b.PtrSlab), b.NodeChunks)
			}
		}
	}
}

// TestGiveCountsAChunkedListAsTheFlatList holds the call of chargeNodes in give to the length of the list:
// the memory a parser counts after giving a node a spilled list of n values, and the chunks it takes, are
// those of the flat slice of n values (Nodes), for lengths on both sides of the largest slice that comes
// from a chunk. A count of one value fewer or more would move the memory limit of a Document.
func TestGiveCountsAChunkedListAsTheFlatList(t *testing.T) {
	t.Parallel()
	for _, n := range []int{minRecordedLen, 40, 300, PtrChunk/4 - 1, PtrChunk / 4, PtrChunk/4 + 1, PtrChunk + 3} {
		vals := make([]*value.Node, n)
		for i := range vals {
			vals[i] = nodes.Ptr(nodes.Data{Start: int32(i), End: int32(i)})
		}
		flat, chunked := docParser(), docParser()
		flat.Nodes(n)
		r := &RunState{list: valueimpl.NewChunked(vals)}
		var l runList
		l.spilled = true
		nd := nodes.Data{Kind: valueimpl.ListKind}
		l.give(chunked, &nd, r)
		if flat.MemUsed != chunked.MemUsed || len(flat.PtrSlab) != len(chunked.PtrSlab) || flat.NodeChunks != chunked.NodeChunks {
			t.Fatalf("%d values: Nodes counts %d bytes, %d left, %d chunks; give counts %d, %d, %d",
				n, flat.MemUsed, len(flat.PtrSlab), flat.NodeChunks, chunked.MemUsed, len(chunked.PtrSlab), chunked.NodeChunks)
		}
	}
}
