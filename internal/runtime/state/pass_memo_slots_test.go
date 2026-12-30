package state

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// TestPassMemosMatchMap checks the slots of the two memos of a Document with recovery enabled against
// maps from the positions to the entries, in runs of parses with two passes and edits: the strict pass
// looks up and stores in the strict memo, the recovery pass does so in the recovery memo and reads the
// strict memo where its own has no entry, an edit applies to both, and the recovery memo is dropped
// alone now and then. After each step each memo has the entries of its map, a packed chunk has a slot
// for exactly the positions with entries, and an open one a mark for each of these. The mutants that
// keep the slot of a position whose last entry a lookup removes, and that store without a mark, fail.
func TestPassMemosMatchMap(t *testing.T) {
	t.Parallel()
	for _, mut := range []int{0, DocPassSlotStays, DocPassStoreUnmarked} {
		t.Run(fmt.Sprintf("mutant %d", mut), func(t *testing.T) {
			t.Parallel()
			var failed error
			dropped := 0
			for seed := range uint64(12) {
				m := passMemos{rng: rand.New(rand.NewPCG(seed, 9)), mut: mut, n: 3_000 + int(seed%3)*9_000}
				if err := m.run(); err != nil && failed == nil {
					failed = fmt.Errorf("seed %d: %w", seed, err)
				}
				dropped += m.dropped
			}
			if (failed != nil) != (mut != 0) {
				t.Errorf("the memos differ from the maps: %v", failed)
			}
			if mut == 0 && dropped == 0 {
				t.Error("no read of the strict memo removed the last entry of a position in a packed chunk")
			}
		})
	}
}

// passMemos is the two memos of a Document, each beside the map of its entries by position and rule.
type passMemos struct {
	rng      *rand.Rand
	mut      int
	n        int // positions of the text and its end
	edits    []DocEdit
	strict   passMemo
	recovery passMemo
	// dropped counts the reads by a recovery pass that took a slot out of a packed chunk of the strict memo.
	dropped int
}

type passMemo struct {
	table *MemoTable
	model map[int]map[int]*MemoEntry
}

func newPassMemo() passMemo {
	return passMemo{table: NewDocumentMemo(), model: map[int]map[int]*MemoEntry{}}
}

func (m *passMemos) run() error {
	m.strict, m.recovery = newPassMemo(), newPassMemo()
	for round := range 60 {
		if err := m.parse(); err != nil {
			return fmt.Errorf("round %d: %w", round, err)
		}
		if m.rng.IntN(12) == 0 {
			m.recovery = newPassMemo()
		}
		// More edits than an entry may lag behind (PendingEditLimit) come in some rounds.
		for range m.rng.IntN(4) * m.rng.IntN(60) {
			m.edit()
			if err := m.check("an edit"); err != nil {
				return fmt.Errorf("round %d: %w", round, err)
			}
		}
	}
	return nil
}

// parse makes the lookups and the stores of the two passes of a parse and closes the slots as the Document does.
func (m *passMemos) parse() error {
	pass := func(pm *passMemo, share *MemoTable) *Parser {
		p := &Parser{Memo: pm.table, StrictMemo: share, MemoAll: true, RecoveryPass: share != nil, Edits: m.edits, Gen: uint32(len(m.edits))}
		p.In = make([]rune, m.n-1)
		p.SetTuning(Tuning{DocPassMut: m.mut})
		return p
	}
	steps := func(p *Parser, pm *passMemo) error {
		// Some parses stop early, and the stores of some are dense in one range.
		reach := 1 + m.rng.IntN(m.n)
		from, dense := m.rng.IntN(reach), m.rng.IntN(3) == 0
		for i := range 60 + m.rng.IntN(400) {
			pos := m.rng.IntN(reach)
			if dense {
				pos = min(from+i, m.n-1)
			}
			rule := 1 + m.rng.IntN(3)
			// A lookup removes the entries of the position that lag, in the strict memo too if the
			// recovery memo has none for the call.
			e, found := p.MemoLookup(sharedRule(rule), MemoKey{Rule: rule, Pos: pos})
			pm.lookUp(p, pos)
			want := pm.model[pos][rule]
			if want == nil && p.StrictMemo != nil {
				chunk := m.strict.packed(pos)
				had := len(m.strict.model[pos])
				m.strict.lookUp(p, pos)
				if chunk && had != 0 && len(m.strict.model[pos]) == 0 {
					m.dropped++
				}
				want = m.strict.model[pos][rule]
			}
			if found != (want != nil) {
				return fmt.Errorf("a lookup of rule %d at %d found %v (%+v), want %+v", rule, pos, found, e, want)
			}
			if !found && m.rng.IntN(3) != 0 {
				e := p.Memo.Alloc()
				*e = MemoEntry{Ok: true, End: int32(pos), From: int32(pos), Examined: uint32(pos + 1)}
				e.setVgen(p.Memo, p.Gen)
				p.MemoPut(MemoKey{Rule: rule, Pos: pos}, e)
				if pm.model[pos] == nil {
					pm.model[pos] = map[int]*MemoEntry{}
				}
				pm.model[pos][rule] = e
			}
			if i%16 == 0 {
				if err := m.check("a step"); err != nil {
					return err
				}
			}
		}
		return m.check("the steps of a pass")
	}
	if err := steps(pass(&m.strict, nil), &m.strict); err != nil {
		return err
	}
	m.strict.table.CloseSlots()
	if err := m.check("the strict pass"); err != nil {
		return err
	}
	if m.rng.IntN(4) == 0 {
		return nil // the strict pass decides the parse
	}
	if err := steps(pass(&m.recovery, m.strict.table), &m.recovery); err != nil {
		return err
	}
	m.recovery.table.CloseSlots()
	m.strict.table.CloseSlots()
	return m.check("the recovery pass")
}

// packed reports whether the position is in a packed chunk.
func (pm *passMemo) packed(pos int) bool {
	d := pm.table.Doc
	return pos < d.n && d.list[d.chunkOf(pos)].packed
}

// lookUp removes from the map what a lookup by p at the position removes from the memo: the entries that lag.
func (pm *passMemo) lookUp(p *Parser, pos int) {
	for rule, e := range pm.model[pos] {
		if p.Gen-e.Vgen() > PendingEditLimit {
			delete(pm.model[pos], rule)
		}
	}
	if len(pm.model[pos]) == 0 {
		delete(pm.model, pos)
	}
}

// edit replaces a range of the text, whose end no edit replaces, in both memos and both maps.
func (m *passMemos) edit() {
	start := m.rng.IntN(m.n)
	end := min(start+m.rng.IntN(1+m.rng.IntN([]int{3, 3, 200}[m.rng.IntN(3)])), m.n-1)
	delta := m.rng.IntN(4) + start - end
	gen := len(m.edits)
	for _, pm := range []*passMemo{&m.strict, &m.recovery} {
		next := make(map[int]map[int]*MemoEntry, len(pm.model))
		for pos, rules := range pm.model {
			switch {
			case pos < start:
				next[pos] = rules
			case pos > end:
				next[pos+delta] = rules
			case pos == end:
				// An entry examined its own position only, so it follows the edit, unless it lags.
				for rule, e := range rules {
					if gen+1-int(e.Vgen()) > PendingEditLimit {
						delete(rules, rule)
					}
				}
				if len(rules) != 0 {
					next[pos+delta] = rules
				}
			}
		}
		pm.model = next
	}
	m.edits = EditMemo(m.strict.table, m.edits, DocEdit{Start: start, End: end, Delta: delta})
	m.recovery.table.Splice(m.edits)
	m.n += delta
}

// check compares both memos with their maps and checks the forms of their chunks.
func (m *passMemos) check(after string) error {
	if err := m.strict.check(); err != nil {
		return fmt.Errorf("after %s: strict memo: %w", after, err)
	}
	if err := m.recovery.check(); err != nil {
		return fmt.Errorf("after %s: recovery memo: %w", after, err)
	}
	return nil
}

func (pm *passMemo) check() error {
	want := 0
	for _, rules := range pm.model {
		want += len(rules)
	}
	got := 0
	var wrong error
	pm.table.EachAt(func(pos int, e *MemoEntry) {
		got++
		if pm.model[pos][int(e.Rule)] != e && wrong == nil {
			wrong = fmt.Errorf("the entry of rule %d at %d is not that of the map", e.Rule, pos)
		}
	})
	if wrong != nil {
		return wrong
	}
	if got != want {
		return fmt.Errorf("%d entries, want %d", got, want)
	}
	for k := range pm.table.Doc.list {
		c := &pm.table.Doc.list[k]
		if c.marks == nil {
			continue
		}
		entries := 0
		c.each(func(i int, _ *MemoEntry) {
			entries++
			if c.marks[i>>6].mask>>(i&63)&1 == 0 && wrong == nil {
				wrong = fmt.Errorf("chunk %d has no mark for its position %d, which has entries", k, i)
			}
		})
		if wrong != nil {
			return wrong
		}
		if c.packed && len(c.s) != entries {
			return fmt.Errorf("packed chunk %d has %d slots for %d positions with entries", k, len(c.s), entries)
		}
	}
	return nil
}
