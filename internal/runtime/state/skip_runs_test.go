package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// walk runs a walk of site 1 from pos that visits n positions one apart and fails at the next,
// and stops before its end if abort.
func walkSkip(p *Parser, pos, n int, abort bool) {
	p.Pos = pos
	p.SkipBegin(1, false)
	for k := 0; ; k++ {
		if k >= 1 && p.SkipHit() {
			break
		}
		p.SkipVisit()
		if abort && k == n/2 {
			return // the budget stops the parse in the iteration
		}
		if k == n {
			break // the iteration fails at its start
		}
		p.Pos++
	}
	p.SkipEnd()
}

// TestSkipRunsAbortStoresNothing checks that records are stored only when a walk ends: a recording
// walk stopped in an iteration leaves its positions as an earlier walk left them, and a plain walk
// only marks those of its matching iterations.
func TestSkipRunsAbortStoresNothing(t *testing.T) {
	p := &Parser{}
	walkSkip(p, 0, 0, false) // plain, fails at once: touches no slot
	if len(p.skipTables) != 0 {
		t.Fatalf("a walk that fails at once makes slots: %v", p.skipTables)
	}
	plain := func(pos int) uint8 {
		if pos < 10 {
			return skipVisited
		}
		return skipFresh // the iteration at 10 failed
	}
	walkSkip(p, 0, 10, false) // plain: marks 0..9
	s := p.skipTables[2]
	for pos := 0; pos <= 10; pos++ {
		if got := s.get(pos, nil).state; got != plain(pos) {
			t.Fatalf("after a plain walk, position %d has state %d", pos, got)
		}
	}
	walkSkip(p, 2, 8, true) // recording from 2, stopped at 6
	for pos := 0; pos <= 10; pos++ {
		if got := s.get(pos, nil).state; got != plain(pos) {
			t.Fatalf("after a stopped recording walk, position %d has state %d", pos, got)
		}
	}
	p.skips, p.skipN = nil, 0 // the stopped parse is gone; a later walk starts clean
	walkSkip(p, 3, 7, false)
	for pos := 0; pos <= 10; pos++ {
		want := uint8(skipVisited)
		if pos >= 3 {
			want = skipRecorded
		}
		if got := s.get(pos, nil).state; got != want {
			t.Fatalf("after a recording walk from 3, position %d has state %d, want %d", pos, got, want)
		}
		if want == skipRecorded && s.get(pos, nil).end != 10 {
			t.Fatalf("position %d records end %d, want 10", pos, s.get(pos, nil).end)
		}
	}
}

// TestSkipRunsAbortControl checks that the test above detects records stored when their iteration
// ends: a stopped walk then leaves records behind.
func TestSkipRunsAbortControl(t *testing.T) {
	p := &Parser{}
	p.SetTuning(Tuning{SkipMut: SkipEarlyStore})
	walkSkip(p, 0, 10, false)
	walkSkip(p, 2, 8, true)
	s := p.skipTables[2]
	recorded := 0
	for pos := 0; pos <= 10; pos++ {
		if s.get(pos, nil).state == skipRecorded {
			recorded++
		}
	}
	if recorded == 0 {
		t.Fatal("a stopped walk that stores records early leaves none")
	}
}

// texts returns the texts of the nodes of the elements es.
func texts(es []*valueimpl.Node) string {
	out := ""
	for _, e := range es {
		out += nodes.D(e).Text()
	}
	return out
}

// TestSkipRunsShareElements checks that a record of a walk shares the chunk nodes of the list it
// takes, and that the shared nodes count once: a suffix of a run's list copies only the path to its
// first element, so the suffix holds nodes of the whole list, and a copy of the suffix (which would
// count every element again) is rejected.
func TestSkipRunsShareElements(t *testing.T) {
	p := &Parser{}
	var ns []*valueimpl.Node
	for i := range 1000 {
		ns = append(ns, p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 0, 0, string(rune('a'+i%26)), 0)))
	}
	whole, _ := valueimpl.NewChunkedCounted(ns)
	const at = 300
	tail, cut := whole.SuffixCounted(at, p.shift)
	if got := tail.Len(); got != len(ns)-at {
		t.Fatalf("the suffix holds %d elements, want %d", got, len(ns)-at)
	}
	if got := texts(tail.AppendTo(nil, p.shift)); got != texts(ns[at:]) {
		t.Fatalf("the suffix holds %q, want %q", got, texts(ns[at:]))
	}
	if got := texts(whole.AppendTo(nil, p.shift)); got != texts(ns) {
		t.Fatalf("the take changed the whole list: %q", got)
	}
	// Counted once: the suffix adds only the nodes that the take made, not the shared ones.
	seen := map[any]struct{}{}
	wholeEntries := whole.Unseen(seen).Entries
	tailNew := tail.Unseen(seen).Entries
	if tailNew > cut.Entries {
		t.Fatalf("the suffix adds %d entries to the whole list, the take made %d", tailNew, cut.Entries)
	}
	fresh := map[any]struct{}{}
	tailAlone := tail.Unseen(fresh).Entries
	if tailNew >= tailAlone || tailNew+wholeEntries < tailAlone {
		t.Fatalf("the suffix shares nothing with the whole list: %d new of %d entries", tailNew, tailAlone)
	}
	// A copy of the suffix holds new nodes for all its elements, so it adds more than the take.
	copied, _ := valueimpl.NewChunkedCounted(append([]*valueimpl.Node(nil), ns[at:]...))
	if n := copied.Unseen(map[any]struct{}{}).Entries; n == 0 {
		t.Fatalf("a copy of the suffix counts no entries")
	}
	copyNew := copied.Unseen(seen).Entries
	if copyNew <= tailNew {
		t.Fatalf("a copy adds %d entries to the whole list, not more than the shared suffix's %d", copyNew, tailNew)
	}

	// Walks that place their own elements before the same suffix each hold their own list, and change neither the
	// suffix, the whole list nor each other's.
	el := func(s string) (ns []*valueimpl.Node) {
		for _, c := range s {
			ns = append(ns, p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 0, 0, string(c), 0)))
		}
		return ns
	}
	place := func(own string, list *valueimpl.Chunked[*valueimpl.Node], at int) *valueimpl.Chunked[*valueimpl.Node] {
		w := &skipWalk{}
		w.vals.vals = el(own)
		w.hit.vals = recVals{list: list, at: at}
		w.valPlace(p, true)
		return w.vals.list
	}
	x := place("x", whole, at)
	y := place("y", x, 0)
	z := place("z", x, 0)
	for _, c := range []struct {
		name, want string
		list       *valueimpl.Chunked[*valueimpl.Node]
	}{
		{"x before the suffix", "x" + texts(ns[at:]), x},
		{"y before that list", "yx" + texts(ns[at:]), y},
		{"z before that list", "zx" + texts(ns[at:]), z},
		{"the suffix", texts(ns[at:]), tail},
		{"the whole list", texts(ns), whole},
	} {
		if got := texts(c.list.AppendTo(nil, p.shift)); got != c.want {
			t.Fatalf("%s holds %q, want %q", c.name, got, c.want)
		}
	}
	// No elements of its own: the walk takes the suffix as it is, without a copy.
	if taken := place("", whole, 0); taken != whole {
		t.Fatalf("a walk without elements of its own copies the list that it takes whole")
	}
	if n := place("", whole, at).Unseen(seen).Entries; n > cut.Entries {
		t.Fatalf("a walk without elements of its own adds %d entries, more than the %d of the take", n, cut.Entries)
	}
}

// TestUnseenCountsEachListOnce checks the memory count of a set of lists: every node counts once,
// the prefix of a list included, so the total of the set does not depend on the order its lists are
// counted in. A count that skipped a node because a shorter suffix counted it first would undercount.
func TestUnseenCountsEachListOnce(t *testing.T) {
	p := &Parser{}
	var ns []*valueimpl.Node
	for i := range 1000 {
		ns = append(ns, p.NewNode(valueimpl.NewString(valueimpl.MatchKind, 0, 0, string(rune('a'+i%26)), 0)))
	}
	whole, _ := valueimpl.NewChunkedCounted(ns)
	late, _ := whole.SuffixCounted(900, p.shift)
	early, _ := whole.SuffixCounted(0, p.shift)
	total := func(lists ...*valueimpl.Chunked[*valueimpl.Node]) int {
		seen := map[any]struct{}{}
		n := 0
		for _, l := range lists {
			n += l.Unseen(seen).Entries
		}
		return n
	}
	ab, ba := total(early, late), total(late, early)
	if ab != ba {
		t.Fatalf("the count depends on the order of the lists: %d then %d the other way", ab, ba)
	}
	if alone := total(whole); alone != total(early) {
		t.Fatalf("the whole list counts %d, the list from index 0 counts %d", alone, total(early))
	}
	// A take copies the nodes on the path to its first element, so late holds copies that the whole list does not:
	// the union counts those copies once each. A suffix of a list of height h creates at most 2h+1 nodes
	// (spec/runtime/parsing.md#run-sites). 1000 elements in chunks of 32 make 32 leaves under one root, height 1, so
	// the suffix creates at most 3 nodes of at most 32 entries each.
	const pathBound = 3 * 32
	if extra := ab - total(whole); extra <= 0 || extra > pathBound {
		t.Fatalf("the union counts %d, the whole list alone counts %d: the path copies are %d", ab, total(whole), extra)
	}
}

// TestRunSiteTurnsHotOnRestart checks that a run site keeps only the furthest position of its walks
// until a walk begins below it and walks RunHotSpan of the input below it, and then turns hot, for
// the lookahead state of the site separately. Walks that follow each other, walks apart and walks
// that go back less than RunHotSpan do not turn it hot, however they alternate.
func TestRunSiteTurnsHotOnRestart(t *testing.T) {
	walked := func(p *Parser, site, start, end int) {
		t.Helper()
		if p.RunHot(site) {
			t.Fatalf("site %d is hot before the walk from %d", site, start)
		}
		p.Pos = end
		p.RunWalked(site, start)
	}
	p := &Parser{}
	walked(p, 1, 10, 12) // an inner walk
	walked(p, 1, 4, 20)  // goes back 8 below 12
	walked(p, 1, 20, 30) // begins where the last ended
	walked(p, 1, 40, 40) // empty, apart
	walked(p, 1, 50, 60)
	if p.RunHot(1) || len(p.skipTables) != 0 || len(p.skips) != 0 {
		t.Fatalf("walks that do not go back keep state: hot %v, tables %d", p.RunHot(1), len(p.skipTables))
	}
	p.Silent++
	walked(p, 1, 51, 55) // another state of the site has its own position
	p.Silent--
	walked(p, 1, 55, 70) // goes back 5 below 60
	walked(p, 1, 10, 69) // goes back 59 below 70: less than RunHotSpan
	// Alternating walks, each of which ends where the next begins: [0,e) then [e,E), then [1,e) and
	// so on. A walk that begins below the furthest end and walks RunHotSpan below it is hot.
	q := &Parser{}
	e, far := 100, 200
	walked(q, 3, 0, e)
	walked(q, 3, e, far)
	q.Pos = e
	q.RunWalked(3, 1) // walks e-1 below far
	if !q.RunHot(3) {
		t.Fatal("a walk back over a span of an earlier walk did not turn the site hot")
	}
	if q.Silent = 1; q.RunHot(3) {
		t.Fatal("the site turned hot in the lookahead state too")
	}
	p.Silent = 0
	p.StartMissing(0)
	walked(p, 2, 0, 200)
	p.Pos = 300
	p.RunWalked(2, 100)
	if p.RunHot(2) {
		t.Fatal("a site turned hot with missing-token insertion")
	}
}

// TestSkipSlotsKeepListRecords checks that a record without values, which a walk of a value-free
// twin stores, does not replace one with values at the same key, while one with values replaces
// one without: a key holds a record without values only until a walk with values records it, and
// a walk that builds values that follows the twin's still finds the record it can take. Keys that
// share a hash but not their values keep records apart, under the same rule.
func TestSkipSlotsKeepListRecords(t *testing.T) {
	var s skipSlots
	p := &Parser{}
	k := walkKey{vals: []any{1}, h: 7}
	other := walkKey{vals: []any{2}, h: 7} // the hash of k, other values
	p.putSkip(&s, 5, k, skipRecord{state: skipRecorded, end: 9, list: true})
	p.putSkip(&s, 5, k, skipRecord{state: skipRecorded, end: 9})
	if r := p.getSkip(&s, 5, k); !r.list {
		t.Errorf("a record without values replaced one with values: %+v", r)
	}
	if r := p.getSkip(&s, 5, other); r.state == skipRecorded {
		t.Errorf("a record found under other values of the same hash: %+v", r)
	}
	p.putSkip(&s, 5, other, skipRecord{state: skipRecorded, end: 8, list: true})
	p.putSkip(&s, 5, other, skipRecord{state: skipRecorded, end: 8})
	if r := p.getSkip(&s, 5, other); !r.list || r.end != 8 {
		t.Errorf("the record of other values of the same hash: %+v", r)
	}
	if r := p.getSkip(&s, 5, k); r.end != 9 {
		t.Errorf("a record of other values of the same hash replaced the first: %+v", r)
	}
	s.put(6, nil, skipRecord{state: skipRecorded, end: 9})
	s.put(6, nil, skipRecord{state: skipRecorded, end: 9, list: true})
	if r := s.get(6, nil); !r.list {
		t.Errorf("a record with values did not replace one without: %+v", r)
	}
	if r := s.get(5, nil); r.state == skipRecorded {
		t.Errorf("a record found under another key: %+v", r)
	}
}
