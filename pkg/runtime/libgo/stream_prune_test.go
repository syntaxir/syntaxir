package libgo

import (
	"math/rand"
	"slices"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// walkHolders returns what recountMemoHeld and recountSkipBytes count, by a walk over every holder: the
// definition that the holdings keep up with.
func walkHolders(p *Parser) (held, skip uint64) {
	met := map[unsafe.Pointer]bool{}
	first := func(o unsafe.Pointer) bool {
		if o == nil || met[o] {
			return false
		}
		met[o] = true
		return true
	}
	var add func(e recEntry)
	add = func(e recEntry) {
		if e.list != nil && first(unsafe.Pointer(e.list)) {
			held += errListBytes + uint64(cap(e.list.entries))*recEntryBytes
			for _, x := range e.list.entries {
				add(x)
			}
		}
		if e.err != nil && p.diagnosticLimited() && first(unsafe.Pointer(e.err)) {
			held += syntaxErrorSize(e.err)
		}
	}
	p.eachMemoHolder(func(errs recEntry, env []any) {
		add(errs)
		if len(env) > 0 && first(unsafe.Pointer(&env[0])) {
			held += uint64(len(env)) * anyBytes
		}
	})
	for _, s := range p.skipTables {
		s.each(func(r *skipRecord) {
			skip += uint64(r.errBytes)
			if r.errs != nil {
				add(*r.errs)
			}
			if b := r.vals.nodes.buf; b != nil && first(unsafe.Pointer(b)) {
				skip += uint64(len(b.a)) * ptrBytes
			}
		})
	}
	for _, e := range p.Recovered {
		add(e)
	}
	return held, skip
}

func newPruneParser(limit int) *Parser {
	p := &Parser{Stream: &streamInput{baseLine: 1, baseCol: 1}}
	p.Stream.tail.limit = limit
	p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 60}))
	return p
}

// TestHoldingsMatchAWalk checks that a prune counts what a walk over every holder counts, after stores
// that add holders, replace them and share what they hold, with and without a diagnostic limit. The bytes of
// the holdings themselves, and the steps of the skip records' prunes, are the same when the same stores and prunes
// run again: neither depends on the order of the Go maps that hold the records.
func TestHoldingsMatchAWalk(t *testing.T) {
	for seed := range int64(200) {
		first := pruneHolders(t, seed)
		for range 4 {
			if again := pruneHolders(t, seed); !slices.Equal(again, first) {
				t.Fatalf("seed %d: the bytes of the holdings and the steps at each prune are %v, and %v in another run", seed, first, again)
			}
		}
	}
}

// pruneHolders stores holders and prunes them, as seed says, and checks each prune against a walk. It returns, for
// each prune, the bytes of the holdings and the steps for the skip records.
func pruneHolders(t *testing.T, seed int64) (counts []uint64) {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	p := newPruneParser(int(seed%2) * 4)
	var errs []recEntry
	var envs [][]any
	var bufs []*valBuf[*valueimpl.Node]
	newErrs := func() recEntry {
		switch n := rng.Intn(4); {
		case n == 0 || len(errs) == 0:
			errs = append(errs, recEntry{err: &sxirvalue.SyntaxError{Pos: len(errs)}})
		case n < 3:
			l := &errList{}
			for range 1 + rng.Intn(3) {
				l.entries = append(l.entries, errs[rng.Intn(len(errs))])
			}
			l.n = countRecErrors(l.entries)
			errs = append(errs, recEntry{list: l})
		default:
			return errs[rng.Intn(len(errs))]
		}
		return errs[len(errs)-1]
	}
	p.skipTables = []*skipSlots{nil, p.newSkipSlots(), p.newSkipSlots()}
	base, settled := 0, 0
	for prune := range 12 {
		for range 60 {
			pos := base + rng.Intn(4000)
			switch rng.Intn(4) {
			case 0, 1:
				x := draftAt[*valueimpl.Node](pos, nil, true, pos, false)
				k := memoKey{rule: int32(rng.Intn(2))}
				if rng.Intn(2) == 0 {
					x.recs = newErrs()
				}
				if rng.Intn(2) == 0 {
					if len(envs) == 0 || rng.Intn(3) > 0 {
						envs = append(envs, []any{rng.Intn(3), 1})
					}
					k.env = envs[rng.Intn(len(envs))]
				}
				storeDraft(&p.memo.memoTable, x, k, 0, 0)
			case 2:
				r := skipRecord{state: skipRecorded, end: pos, list: rng.Intn(2) == 0}
				if rng.Intn(2) == 0 {
					e := newErrs()
					r.errs, r.errBytes = &e, uint32(recEntryBytes)
				}
				if rng.Intn(2) == 0 {
					if len(bufs) == 0 || rng.Intn(3) == 0 {
						bufs = append(bufs, &valBuf[*valueimpl.Node]{a: make([]*valueimpl.Node, 1+rng.Intn(9))})
					}
					r.vals.nodes.buf = bufs[rng.Intn(len(bufs))]
				}
				if rng.Intn(2) == 0 {
					p.putSkip(p.skipTables[1], pos, walkKey{vals: []any{rng.Intn(3)}, h: uint64(rng.Intn(2))}, r)
					continue
				}
				site := 2
				if prune > 2 {
					site += rng.Intn(2) // the site 3 gets its slots after the first prunes
				}
				if site == len(p.skipTables) {
					p.skipTables = append(p.skipTables, p.newSkipSlots())
				}
				p.putSkip(p.skipTables[min(site, len(p.skipTables)-1)], pos, walkKey{}, r)
			case 3:
				if n := len(p.Recovered); n > settled && rng.Intn(3) == 0 {
					p.Recovered = p.Recovered[:settled+rng.Intn(n-settled)]
				}
				p.RecAdd(newErrs())
			}
		}
		base += 1024 + rng.Intn(1500)
		p.Control.memoHeld++ // something was charged, as every store of a list or key charges
		steps := p.pruneSkipRecords(base)
		p.pruneStreamMemo(base)
		counts = append(counts, p.holds.heldBytes(), uint64(steps))
		held, skip := walkHolders(p)
		if p.Control.memoHeld != held || p.skipBytes != skip {
			t.Fatalf("seed %d, prune %d: the holders keep %d and %d bytes, a walk counts %d and %d", seed, prune, p.Control.memoHeld, p.skipBytes, held, skip)
		}
		for i, s := range p.skipTables {
			if s == nil {
				continue
			}
			var count uint64
			s.each(func(r *skipRecord) { count += r.countedBytes() })
			for _, rs := range s.more {
				count += uint64(len(rs)) * skipRecordBytes
			}
			for pos, hs := range s.hashes {
				count += hs.bytes()
				if pos < base {
					t.Fatalf("the hashes of the position %d stay after the prune at %d", pos, base)
				}
			}
			for k := range s.recs {
				if k.pos < base {
					t.Fatalf("the record at %d stays after the prune at %d", k.pos, base)
				}
			}
			if s.expBytes != count {
				t.Fatalf("seed %d, prune %d: the records of table %d count %d bytes, and hold %d", seed, prune, i, s.expBytes, count)
			}
		}
		settled = len(p.Recovered)
		if p.diagnosticLimited() {
			p.streamSettleErrors()
			settled = 0
		}
	}
	return counts
}

// TestSettleDoesNotDependOnTheOrder checks that settle removes the same objects in the same storage and steps in
// whatever order the objects lost their last holder. One of them, inner, is loose from before and has a holder
// again, which goes in the same prune: it must not go before the others of its level.
func TestSettleDoesNotDependOnTheOrder(t *testing.T) {
	list := func(entries ...recEntry) recEntry {
		return recEntry{list: &errList{entries: entries, n: countRecErrors(entries)}}
	}
	leaf := func() recEntry { return list(recEntry{err: &sxirvalue.SyntaxError{}}) }
	run := func(swap bool) (peak, steps int) {
		h := &holdings{refs: map[unsafe.Pointer]uint32{}, withErrors: true}
		inner := list(leaf(), leaf(), leaf())
		outer := list(inner)
		h.hold(inner)
		h.drop(inner)
		h.hold(outer)
		h.drop(outer)
		if len(h.loose) != 2 {
			t.Fatalf("%d objects are loose, want 2", len(h.loose))
		}
		if swap {
			h.loose[0], h.loose[1] = h.loose[1], h.loose[0]
		}
		steps = h.settle()
		if len(h.refs) != 0 || h.bytes != 0 {
			t.Errorf("%d objects with %d bytes stay", len(h.refs), h.bytes)
		}
		return h.loosePeak, steps
	}
	peak, steps := run(false)
	if p, s := run(true); p != peak || s != steps {
		t.Errorf("settle holds %d objects at most and takes %d steps, and %d and %d in the other order", peak, steps, p, s)
	}
}

// TestPruneStepsWithSurvivors checks that a prune takes steps for the input committed and what it drops, and
// none for what stays: each structure of a stream holds records at every position of n, and one prune of each
// 1024 positions follows another. All of them together take steps that grow as n does, and a prune after the
// first ones takes no more when twice as many records stay.
func TestPruneStepsWithSurvivors(t *testing.T) {
	const window = 1024
	type prune func(pos int) int
	for _, c := range []struct {
		name string
		// most bounds the steps of all prunes for each position
		most int
		fill func(p *Parser, n int) prune
	}{
		{"slots", 4, func(p *Parser, n int) prune {
			for pos := range n {
				storeDraft(&p.memo.memoTable, draftAt[*valueimpl.Node](pos, nil, true, pos, false), memoKey{}, 0, 0)
			}
			return func(pos int) int { return p.memo.prune(pos - p.memo.base) }
		}},
		{"index", 2, func(p *Parser, n int) prune {
			ix := make(map[int]memoIndex[memoCell], n)
			for pos := range n {
				ix[pos] = memoIndex[memoCell]{1: nil}
			}
			var bytes uint64
			room, floor := 0, 0
			return func(pos int) int {
				steps := pruneIndexes(&ix, &bytes, &room, floor, pos)
				floor = pos
				return steps
			}
		}},
		{"scan records", 2, func(p *Parser, n int) prune {
			for pos := range n {
				p.scanStore(0, pos, scanRecord{end: n})
			}
			return func(pos int) int {
				steps := p.pruneScanRecords(pos)
				p.memo.base = pos
				return steps
			}
		}},
		{"skip records", 4, func(p *Parser, n int) prune {
			s := p.newSkipSlots()
			for pos := range n {
				p.putSkip(s, pos, walkKey{}, skipRecord{state: skipRecorded})
			}
			return s.drop
		}},
		{"keyed skip records", 5, func(p *Parser, n int) prune {
			s := p.newSkipSlots()
			for pos := range n {
				p.putSkip(s, pos, walkKey{vals: []any{pos}, h: uint64(pos)}, skipRecord{state: skipRecorded})
			}
			return s.drop
		}},
		{"retired bytes", 2, func(p *Parser, n int) prune {
			for pos := range n {
				p.Control.noteStored(pos)
				p.Control.retire(1)
			}
			return p.Control.releaseRetired
		}},
		{"held errors and keys", 8, func(p *Parser, n int) prune {
			for pos := range n {
				x := draftAt[*valueimpl.Node](pos, nil, true, pos, false)
				x.recs = recEntry{list: &errList{entries: []recEntry{{err: &sxirvalue.SyntaxError{}}}, n: 1}}
				storeDraft(&p.memo.memoTable, x, memoKey{env: []any{pos}}, 0, 0)
				p.PushRecovered(&sxirvalue.SyntaxError{})
			}
			p.Control.memoHeld = 1
			return func(pos int) int {
				p.memo.prune(pos - p.memo.base)
				return p.recountMemoHeld()
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// run returns the steps of all prunes, and the most of one between the first and the middle.
			run := func(n int) (all, one int) {
				prune := c.fill(newPruneParser(0), n)
				for pos := window; pos <= n; pos += window {
					steps := prune(pos)
					all += steps
					if pos > window && pos < n/4 {
						one = max(one, steps)
					}
				}
				return all, one
			}
			const n = 64 * window
			all, one := run(n)
			twice, oneOfTwice := run(2 * n)
			if all > c.most*n || twice > c.most*2*n {
				t.Errorf("the prunes of %d and %d positions take %d and %d steps, more than %d for each", n, 2*n, all, twice, c.most)
			}
			if oneOfTwice > one {
				t.Errorf("a prune takes %d steps, and %d with twice the records", one, oneOfTwice)
			}
			if all < n/window {
				t.Errorf("the prunes count %d steps", all)
			}
		})
	}
}

// TestPrunedStorageIsReused checks that the slots that prunes drop are used again: a stream whose memo spans a
// window at a time, or far ahead, keeps an array of a constant times its longest span.
func TestPrunedStorageIsReused(t *testing.T) {
	for _, span := range []int{100, 1024, 5000} {
		var m memoTable[*valueimpl.Node]
		for pos := range 200_000 {
			storeDraft(&m, draftAt[*valueimpl.Node](pos+span, nil, true, pos+span, false), memoKey{}, 0, 0)
			if pos-m.base >= 1024 {
				m.prune(pos - m.base)
			}
			if e := m.get(pos+span, &memoKey{}, 0); !e.found() {
				t.Fatalf("the entry at %d is missing", pos+span)
			}
			if e := m.get(m.base-1, &memoKey{}, 0); e.found() {
				t.Fatalf("an entry stays below %d", m.base)
			}
		}
		if most := 4 * (span + 1025); cap(m.front) > most {
			t.Errorf("a span of %d positions holds %d slots, more than %d", span, cap(m.front), most)
		}
	}
}
