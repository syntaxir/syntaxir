package state

import "testing"

// TestObsOutcomeByValue checks that outcomes are compared by value alone: lookaheads at a position far
// into the input that match get one identity whatever ranges they examined, also a range of 2^40 units,
// and those that fail another; each outcome is stored and found in the table of its context, which keeps
// its range for the reuses that compare it.
func TestObsOutcomeByValue(t *testing.T) {
	const pos = 1 << 41
	ids := map[bool]uint64{}
	for _, d := range []int{0, 5, 1 << 30, 1 << 31, 1 << 40} {
		for _, ok := range []bool{false, true} {
			for _, r := range [][2]int{{pos + d, pos}, {pos, pos - d}, {pos + d, pos - d}} {
				p := &Parser{tune: Tuning{ContextMemoExamined: true}}
				v, found := lookaheadAt(p, pos, r[0], r[1], ok)
				if !found {
					t.Fatalf("ok %v, range [%d, %d): the outcome is not found in its context", ok, r[1]-pos, r[0]-pos)
				}
				if prev, seen := ids[ok]; seen && prev != v {
					t.Errorf("ok %v, range [%d, %d): identity %#x, another range %#x", ok, r[1]-pos, r[0]-pos, v, prev)
				}
				ids[ok] = v
				if v == obsNone || v == obsIgnored {
					t.Errorf("ok %v: identity %#x is not an outcome", ok, v)
				}
				s := p.lookSlot(pos, 0, p.present(0), lookSite)
				if s == nil || s.examined != r[0] || s.from != r[1] {
					t.Errorf("ok %v, range [%d, %d): slot %+v does not keep the range", ok, r[1]-pos, r[0]-pos, s)
				}
			}
		}
	}
	if ids[true] == ids[false] {
		t.Errorf("both outcomes have identity %#x", ids[true])
	}
}

// TestObsOutcomeByValueControl checks that TestObsOutcomeByValue detects outcomes compared with their
// examined ranges (CtxOutcomeRanges).
func TestObsOutcomeByValueControl(t *testing.T) {
	const pos = 1 << 20
	var vs []uint64
	for _, d := range []int{0, 5} {
		p := &Parser{tune: Tuning{ContextMemoExamined: true}}
		p.SetTuning(Tuning{ContextMemoExamined: true, MemoMut: CtxOutcomeRanges})
		v, _ := lookaheadAt(p, pos, pos+d, pos, true)
		vs = append(vs, v)
	}
	if vs[0] == vs[1] {
		t.Error("CtxOutcomeRanges not detected")
	}
}

// lookSite is the site of the lookaheads of lookaheadAt.
const lookSite = 7

// lookaheadAt ends a lookahead at pos that read the seed of a growth in a context there, matched if ok
// and examined [from, examined). It returns the identity of its outcome and whether the outcome is
// then found in the context.
func lookaheadAt(p *Parser, pos, examined, from int, ok bool) (uint64, bool) {
	p.Pos = pos
	p.gamma = []growRec{
		{key: MemoKey{Rule: 1, Pos: pos}, id: failSeed, num: 0, cycle: 1},
		{key: MemoKey{Rule: 2, Pos: pos}, id: failSeed + 1, num: 1, cycle: 1},
	}
	p.pushFrame(pos, 0)
	p.LookBegin(lookSite)
	p.noteSeedRead(1)
	p.Hw, p.lw = examined, from
	p.LookEnd(ok)
	v := p.obsValue(pos, 0, p.present(0), lookSite)
	return v, v != obsNone
}
