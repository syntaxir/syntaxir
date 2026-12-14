package libgo

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// naivePoints is the model of the edit index: the points as a sorted list, with the operations of add
// done point by point.
type naivePoints struct{ pos, gen, move []int }

func (m *naivePoints) add(gen, a, b, delta int, moves bool) {
	var pos, gens, mv []int
	carried := 0
	for i, p := range m.pos {
		switch {
		case p < a:
			pos, gens, mv = append(pos, p), append(gens, m.gen[i]), append(mv, m.move[i])
		case p > b:
			pos, gens, mv = append(pos, p+delta), append(gens, m.gen[i]), append(mv, m.move[i])
		default:
			carried = max(carried, m.move[i])
		}
	}
	if moves {
		carried = gen
	}
	i, _ := slices.BinarySearch(pos, a)
	m.pos, m.gen, m.move = slices.Insert(pos, i, a), slices.Insert(gens, i, gen), slices.Insert(mv, i, carried)
}

func (m *naivePoints) left(g, pos int) bool {
	for i, p := range m.pos {
		if p < pos && m.move[i] > g {
			return true
		}
	}
	return false
}

func (m *naivePoints) anyLeft(g, pos int) bool {
	for i, p := range m.pos {
		if p < pos && m.gen[i] > g {
			return true
		}
	}
	return false
}

func (m *naivePoints) next(g, pos int) int {
	for i, p := range m.pos {
		if p > pos && m.gen[i] > g {
			return p
		}
	}
	return -1
}

// TestEditIndexMatchesPoints checks the B+ tree of the edit index against the list of its points under
// random edits up to the cap of the log, clustered and spread, and every query at random positions.
func TestEditIndexMatchesPoints(t *testing.T) {
	for seed := range uint64(40) {
		r := rand.New(rand.NewPCG(seed, 7))
		var x editIndex
		var m naivePoints
		n := 50 + r.IntN(2000)
		edits := 300 + r.IntN(3000)
		if seed == 0 {
			edits = editIndexCapEdits
		}
		for gen := 1; gen <= edits; gen++ {
			a := r.IntN(n + 1)
			if seed%3 == 1 {
				a = min(n, (gen*7)%max(1, n)) // edits that walk through the text
			}
			b := min(n, a+r.IntN(4))
			if r.IntN(3) == 0 {
				b = a
			}
			ins := r.IntN(5)
			delta := ins - (b - a)
			if n+delta < 1 {
				delta, ins = 0, b-a
			}
			// In code points an edit can change the length in offsets and not in positions, or the
			// reverse; the index takes whether it moves positions apart from its delta.
			moves := delta != 0
			if r.IntN(4) == 0 {
				moves = !moves
			}
			x.add(uint32(gen), a, b, delta, moves)
			m.add(gen, a, b, delta, moves)
			n += delta
			if gen%97 == 0 || gen == edits {
				for range 50 {
					g, pos := r.IntN(gen+1), r.IntN(n+2)
					if got, want := x.left(uint32(g), pos), m.left(g, pos); got != want {
						t.Fatalf("seed %d after %d edits: left(%d, %d) = %v, want %v", seed, gen, g, pos, got, want)
					}
					if got, want := x.anyLeft(uint32(g), pos), m.anyLeft(g, pos); got != want {
						t.Fatalf("seed %d after %d edits: anyLeft(%d, %d) = %v, want %v", seed, gen, g, pos, got, want)
					}
					if got, want := x.next(uint32(g), pos), m.next(g, pos); got != want {
						t.Fatalf("seed %d after %d edits: next(%d, %d) = %d, want %d", seed, gen, g, pos, got, want)
					}
				}
				if d := x.depth(); d > editIndexDepth {
					t.Fatalf("seed %d: depth %d > %d with %d points", seed, d, editIndexDepth, len(m.pos))
				}
				if got := x.count(); got != len(m.pos) {
					t.Fatalf("seed %d: %d points, want %d", seed, got, len(m.pos))
				}
				if nodes, inner := x.countNodes(); nodes != x.nodes || inner != x.inner {
					t.Fatalf("seed %d: counted %d nodes (%d inner), the index says %d (%d)", seed, nodes, inner, x.nodes, x.inner)
				}
			}
		}
	}
}

// lagEntry is an entry of the model of a Document's memo: its position, examined range, whether it read
// a position (pinned), which an edit before it that changes the length of the text drops, and whether it
// holds recovered errors, whose lines and columns any edit before it may change, both as the index sees
// it (gen, at) and as applying every edit in order gives it (truth).
type lagEntry struct {
	gen          uint32
	pos, l, h    int // as of gen edits
	pinned, errs bool
	// alive, tpos, tl, th: the entry after applying every edit since it was made, one by one.
	alive        bool
	tpos, tl, th int
}

// moves reports whether the entry moves past an edit before it that changes the length of the text by
// delta: it holds no recovered errors, and reads no position unless delta is 0.
func (e *lagEntry) moves(delta int) bool { return !e.errs && (!e.pinned || delta == 0) }

// TestEditIndexDecidesAsEditsInOrder checks that the two queries of the index decide every entry that
// no splice decided as applying the edits one by one does, however many edits it lags behind, under the
// protocol of the memo: an edit decides at once the entries at its positions a to b, both included.
func TestEditIndexDecidesAsEditsInOrder(t *testing.T) {
	apply := func(e *lagEntry, a, b, delta int) {
		if !e.alive {
			// A dropped entry stays at its position, which moves as the text does, so that a lookup finds
			// it there.
			if e.tpos > b {
				e.tpos += delta
			}
			return
		}
		switch {
		case e.th <= a:
		case e.tl >= b && e.moves(delta):
			e.tpos, e.tl, e.th = e.tpos+delta, e.tl+delta, e.th+delta
		default:
			e.alive = false
		}
	}
	// check is the lookup: the index decides e at its current position pos.
	check := func(x *editIndex, e *lagEntry, gen uint32, pos int) (bool, int) {
		if e.gen == gen {
			return true, pos
		}
		if x.left(e.gen, pos) && e.pinned || x.anyLeft(e.gen, pos) && e.errs {
			return false, 0
		}
		if nx := x.next(e.gen, pos); nx >= 0 && pos+(e.h-e.pos) > nx {
			return false, 0
		}
		return true, pos
	}
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 11))
		var x editIndex
		n := 40 + r.IntN(200)
		var ents []*lagEntry
		edits := 200 + r.IntN(800)
		for gen := uint32(1); gen <= uint32(edits); gen++ {
			// New entries of the text of gen-1 edits.
			for range 3 {
				p := r.IntN(n + 1)
				l := p
				if p > 0 && r.IntN(4) == 0 {
					l = p - 1
				}
				h := p + r.IntN(min(6, n-p+1))
				if r.IntN(10) == 0 {
					h = p
				}
				e := &lagEntry{gen: gen - 1, pos: p, l: l, h: h, pinned: r.IntN(3) == 0, errs: r.IntN(4) == 0, alive: true, tpos: p, tl: l, th: h}
				ents = append(ents, e)
			}
			a := r.IntN(n + 1)
			b := min(n, a+r.IntN(3))
			ins := r.IntN(4)
			if n+ins-(b-a) < 1 || r.IntN(3) == 0 {
				ins = b - a // an edit of the same length, which moves no entry after it
			}
			delta := ins - (b - a)
			// The splice: the entries at a..b are decided now, through the index of the edits before. An
			// insertion keeps an entry that examined nothing at its point where it is and adds a copy after
			// the inserted text, when the entry moves with the input.
			var copies []*lagEntry
			for _, e := range ents {
				// Every entry at a..b that the memo still holds is decided, the dropped ones too.
				if e.gen == ^uint32(0) || e.tpos < a || e.tpos > b {
					continue
				}
				ok, _ := check(&x, e, gen-1, e.tpos)
				if ok {
					// The entry accounts for gen-1 edits at tpos, then takes edit gen.
					e.gen, e.h, e.l, e.pos = gen-1, e.th, e.tl, e.tpos
					switch {
					case e.h <= a:
						e.gen = gen
						if e.l >= b && delta != 0 && e.moves(delta) {
							c := *e
							c.pos, c.l, c.h, c.tpos, c.tl, c.th = e.pos+delta, e.l+delta, e.h+delta, e.tpos+delta, e.tl+delta, e.th+delta
							copies = append(copies, &c)
						}
					case e.l >= b && e.moves(delta):
						e.gen, e.pos, e.l, e.h = gen, e.pos+delta, e.l+delta, e.h+delta
					default:
						ok = false
					}
				}
				apply(e, a, b, delta)
				if ok != e.alive {
					t.Fatalf("seed %d edit %d [%d,%d)+%d: the splice keeps %v an entry that applying the edits in order keeps %v", seed, gen, a, b, delta, ok, e.alive)
				}
				if !ok {
					e.gen = ^uint32(0)
				}
			}
			for _, e := range ents {
				if e.gen != ^uint32(0) && (e.tpos < a || e.tpos > b) {
					apply(e, a, b, delta)
				}
			}
			ents = append(ents, copies...)
			x.add(gen, a, b, delta, delta != 0)
			n += delta
			// Lookups of some lazy entries, at their positions in the current text.
			for _, e := range ents {
				if e.gen == ^uint32(0) || r.IntN(8) != 0 && gen != uint32(edits) {
					continue
				}
				ok, _ := check(&x, e, gen, e.tpos)
				if ok != e.alive {
					t.Fatalf("seed %d after %d edits: an entry of gen %d at %d [%d,%d) pinned %v errs %v: the index keeps %v, the edits in order %v",
						seed, gen, e.gen, e.tpos, e.l, e.h, e.pinned, e.errs, ok, e.alive)
				}
				if ok {
					e.gen, e.pos, e.l, e.h = gen, e.tpos, e.tl, e.th
				} else {
					e.gen = ^uint32(0)
				}
			}
		}
	}
}

// TestEditIndexCarriesMovingGen checks that an edit of the same length that removes the point of an
// edit that changed the length keeps it to the left of the entries after both: an entry that accounts
// for neither edit, and read a position, is dropped; one that accounts for the first is not.
func TestEditIndexCarriesMovingGen(t *testing.T) {
	var x editIndex
	x.add(1, 10, 12, 3, true) // [10,12) by 5 units: the text after it moves by 3
	x.add(2, 8, 20, 0, false) // [8,20) by 12 units, which removes the point 10 of edit 1
	if !x.left(0, 30) {
		t.Fatal("an entry at 30 that accounts for no edit: no moving edit lies before it")
	}
	if x.left(1, 30) {
		t.Fatal("an entry at 30 that accounts for edit 1: the edit of the same length counts as moving it")
	}
	// The mutant that drops the carried moving gen keeps the first entry.
	var y editIndex
	y.add(1, 10, 12, 3, true)
	y.cut(y.root, 8, 20, 0)
	y.settle()
	y.insert(8, 2, 0)
	if y.left(0, 30) {
		t.Fatal("the mutant index without the carry reports a moving edit")
	}
}

// depth returns the number of levels of the index.
func (x *editIndex) depth() int {
	d := 0
	for nd := x.root; nd != nil; nd = nd.kidAt(0) {
		d++
	}
	return d
}

// count returns the number of points of the index.
func (x *editIndex) count() int {
	var walk func(*editNode) int
	walk = func(nd *editNode) int {
		if nd.kids == nil {
			return nd.n
		}
		s := 0
		for i := range nd.n {
			s += walk(nd.kids[i])
		}
		return s
	}
	if x.root == nil {
		return 0
	}
	return walk(x.root)
}

// countNodes returns the number of nodes of the index and of its inner nodes.
func (x *editIndex) countNodes() (int, int) {
	var walk func(*editNode) (int, int)
	walk = func(nd *editNode) (int, int) {
		if nd.kids == nil {
			return 1, 0
		}
		a, b := 1, 1
		for i := range nd.n {
			c, d := walk(nd.kids[i])
			a, b = a+c, b+d
		}
		return a, b
	}
	if x.root == nil {
		return 0, 0
	}
	return walk(x.root)
}
