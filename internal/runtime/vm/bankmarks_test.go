package vm

import (
	"strings"
	"testing"
)

// usesFlow returns a body that uses the banks of uses, with as many slots in each, and no code.
func usesFlow(uses ...bankUse) *xflow {
	xf := &xflow{uses: uses}
	for _, u := range uses {
		xf.mask |= 1 << u.bank
	}
	return xf
}

// TestBankMarksNested checks that runs of bodies that use different banks, nested as calls nest,
// return every bank to where it was when they end, also when a file takes a chunk of its own and
// when a body uses a bank that the body around it does not (mechanism G320).
func TestBankMarksNested(t *testing.T) {
	var regs regFiles
	big := 2 * MinRegChunkBytes // more words than the first chunk holds
	outer := usesFlow(bankUse{bankWord, 3}, bankUse{bankNode, 2})
	middle := usesFlow(bankUse{bankWord, big}, bankUse{bankMark, 4}, bankUse{bankRun, 1})
	inner := usesFlow(bankUse{bankNode, 5}, bankUse{bankText, big}, bankUse{bankExps, 1})
	start := regs.mark()
	var mo, mm, mi regMark
	var fo, fm, fi flowRun
	regs.take(&fo, outer, &mo)
	afterOuter := regs.mark()
	regs.take(&fm, middle, &mm)
	afterMiddle := regs.mark()
	regs.take(&fi, inner, &mi)
	if len(fo.w) != 3 || len(fm.w) != big || len(fi.n) != 5 || len(fi.t) != big || len(fm.u) != 1 {
		t.Fatalf("files of %d, %d, %d, %d and %d slots", len(fo.w), len(fm.w), len(fi.n), len(fi.t), len(fm.u))
	}
	regs.leave(inner, &mi)
	if got := regs.mark(); got != afterMiddle {
		t.Errorf("after the inner run the tops are %v, not %v", got, afterMiddle)
	}
	regs.leave(middle, &mm)
	if got := regs.mark(); got != afterOuter {
		t.Errorf("after the middle run the tops are %v, not %v", got, afterOuter)
	}
	regs.leave(outer, &mo)
	if got := regs.mark(); got != start {
		t.Errorf("after the outer run the tops are %v, not %v", got, start)
	}
}

// TestBankMarksTaken checks which tops a run saves: with the mechanism only those of the banks its
// body uses, in the reference build those of every bank (mechanism G320).
func TestBankMarksTaken(t *testing.T) {
	var regs regFiles
	xf := usesFlow(bankUse{bankWord, 1}, bankUse{bankFrame, 1})
	var pre flowRun
	regs.take(&pre, usesFlow(bankUse{bankNode, 7}), new(regMark)) // the node bank is above 0
	sentinel := bankTop{-1, -1}
	var m regMark
	for b := range m {
		m[b] = sentinel
	}
	var fr flowRun
	regs.take(&fr, xf, &m)
	for b := range numBanks {
		used := xf.mask&(1<<b) != 0
		switch saved := m[b] != sentinel; {
		case used && !saved:
			t.Errorf("bank %d, which the body uses, has no saved top", b)
		case !used && saved && usedBankMarks:
			t.Errorf("bank %d, which the body does not use, has its top saved", b)
		case !used && !saved && !usedBankMarks:
			t.Errorf("the reference build saves no top of bank %d", b)
		}
	}
	if m[bankNode] != sentinel && m[bankNode] != (bankTop{0, 7}) {
		t.Errorf("node bank saved at %v", m[bankNode])
	}
}

// TestBankMarksUnreleased checks a mutant run that gives back less than it took, here by a body whose
// uses miss a bank its run took. The check of the banks a body does not use finds the bank: the
// reference build stops at the end of the mutant run, and with the mechanism the bank stays above
// its top, where the check finds it at the end of the run around it.
func TestBankMarksUnreleased(t *testing.T) {
	var regs regFiles
	outer := usesFlow(bankUse{bankWord, 2})
	took := usesFlow(bankUse{bankWord, 1}, bankUse{bankMark, 3})
	mutant := usesFlow(bankUse{bankWord, 1}) // forgets the marks it took
	var mo, mi regMark
	var fo, fi flowRun
	regs.take(&fo, outer, &mo)
	regs.take(&fi, took, &mi)
	defer func() {
		x := recover()
		if !usedBankMarks {
			if s, _ := x.(string); !strings.Contains(s, "bank 4, which the ending body does not use") {
				t.Errorf("the reference build ends the mutant run with %v", x)
			}
			return
		}
		if x != nil {
			t.Fatalf("the mechanism checks the banks it does not use: %v", x)
		}
		if b, ok := regs.unusedAtMarks(outer, &mo); ok || b != bankMark {
			t.Errorf("unusedAtMarks = %d, %v after the mutant run; want the mark bank %d, false", b, ok, bankMark)
		}
	}()
	regs.leave(mutant, &mi)
}
