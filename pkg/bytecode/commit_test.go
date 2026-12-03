package bytecode_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// The instructions of the bodies of the tests of the commits of reader parses. r0 holds the
// position, r1 and r2 the counts of anchors, r3 and r4 marks and r5 a guard.
var (
	pos      = bytecode.FlowInstr{Op: bytecode.FlowPos, Dst: []int{0}}
	anchorA  = bytecode.FlowInstr{Op: bytecode.FlowAnchor, Dst: []int{1}, Args: []int{0}, Imm: bytecode.FlowKeepOf{}}
	anchorB  = bytecode.FlowInstr{Op: bytecode.FlowAnchor, Dst: []int{2}, Args: []int{0}, Imm: bytecode.FlowKeepOf{UTF8: 4, UTF16: 2}}
	unA      = bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{1}}
	unB      = bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{2}}
	mark     = bytecode.FlowInstr{Op: bytecode.FlowMark, Dst: []int{3}}
	reset    = bytecode.FlowInstr{Op: bytecode.FlowReset, Args: []int{3}}
	commit   = bytecode.FlowInstr{Op: bytecode.FlowCommit}
	reached  = bytecode.FlowInstr{Op: bytecode.FlowMinReached, Dst: []int{5}, Args: []int{0, 0}}
	notGuard = bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{5}, Imm: true}
	commitIf = bytecode.FlowInstr{Op: bytecode.FlowCommitIf, Args: []int{5}}
	retFail  = bytecode.FlowInstr{Op: bytecode.FlowReturnFail}
)

// commitBody returns a body of the instructions code followed by RETURNFAIL.
func commitBody(code ...bytecode.FlowInstr) *bytecode.Flow {
	return &bytecode.Flow{Regs: 6, Code: append(code, retFail)}
}

// call returns a CALL of rule 0, committed if commit is set.
func call(commit bool) bytecode.FlowInstr {
	return bytecode.FlowInstr{Op: bytecode.FlowCall, Dst: []int{-1, -1}, Imm: bytecode.FlowCallOf{Commit: commit}}
}

// scanCommit returns a SCANCLASSCOMMIT of the scan site site with the minimum min, or a
// SCANCLASSCOMMITIF of the guard r5 if guarded, which counts into r2 from r0.
func scanCommit(site, min int, guarded bool) bytecode.FlowInstr {
	in := bytecode.FlowInstr{Op: bytecode.FlowScanClassCommit, Dst: []int{-1, -1, -1, 2}, Args: []int{0, 0, 0, 0},
		Imm: bytecode.FlowScanCommitOf{Site: site, Min: min, Span: 1024}}
	if guarded {
		in.Op, in.Args = bytecode.FlowScanClassCommitIf, append(in.Args, 5)
	}
	return in
}

// validScanCommit returns scanCommit(0, 0, guarded) with a class test that a loaded module accepts.
func validScanCommit(guarded bool) bytecode.FlowInstr {
	in := scanCommit(0, 0, guarded)
	in.Imm = bytecode.FlowScanCommitOf{Test: bytecode.FlowClassTestOf{Expect: bytecode.FlowExpectOf{Exp: 2}}, Span: 1024}
	return in
}

// jumpFalse returns a JUMPFALSE on the guard r5 to target.
func jumpFalse(target int) bytecode.FlowInstr {
	return bytecode.FlowInstr{Op: bytecode.FlowJumpFalse, Args: []int{5}, Target: target}
}

// TestRestoreAcrossReaderCommit checks the rule of the commits of a reader parse at load: a reset
// after an unguarded commit (a COMMIT, a SCANCLASSCOMMIT with no minimum at no scan site, or a
// committed call) may read a mark only if, on every path
// to the commit, the mark was saved while an anchor was held that is still held at the commit.
// Releasing an anchor releases those recorded while it was held, and writing the register of an
// anchor again releases it.
func TestRestoreAcrossReaderCommit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		f    *bytecode.Flow
		pc   int // the reset that the rule rejects, or -1
	}{
		{"saved under the anchor", commitBody(pos, anchorA, mark, commit, reset, unA), -1},
		{"saved under an inner anchor still held", commitBody(pos, anchorA, anchorB, mark, commit, reset, unB, unA), -1},
		{"inner anchor released, outer held", commitBody(pos, anchorA, mark, anchorB, unB, commit, reset, unA), -1},
		{"no commit", commitBody(pos, mark, reset), -1},
		{"call that is not committed", commitBody(pos, mark, call(false), reset), -1},
		{"guarded commit", commitBody(pos, reached, mark, commitIf, reset), -1},
		{"saved before the anchor", commitBody(pos, mark, anchorA, commit, reset, unA), 4},
		{"saved after the release", commitBody(pos, anchorA, unA, mark, commit, reset), 5},
		{"anchor released before the commit", commitBody(pos, anchorA, mark, unA, commit, reset), 5},
		{"outer release releases the inner", commitBody(pos, anchorA, anchorB, mark, unA, commit, reset), 6},
		{"anchor register written again", commitBody(pos, anchorA, mark, bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{1}, Imm: 0}, commit, reset), 5},
		{"anchor recorded again", commitBody(pos, anchorA, mark, anchorA, unA, commit, reset), 6},
		{"committed call", commitBody(pos, mark, call(true), reset), 3},
		{"committed call under the anchor", commitBody(pos, anchorA, mark, call(true), reset, unA), -1},
		{"no anchor on one path", commitBody(pos, reached, jumpFalse(4), anchorA, mark, commit, reset), 6},
		{"anchor on both paths", commitBody(pos, reached, anchorA, jumpFalse(5), mark, mark, commit, reset), -1},
		{"released on one path", commitBody(pos, reached, anchorA, mark, jumpFalse(6), unA, commit, reset), 7},
		{"moved mark keeps its anchor", commitBody(pos, anchorA, mark,
			bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{3}}, commit,
			bytecode.FlowInstr{Op: bytecode.FlowReset, Args: []int{4}}), -1},
		{"emit stream", commitBody(pos, anchorA, mark, bytecode.FlowInstr{Op: bytecode.FlowEmitStream, Args: []int{0}}, reset), 4},
		{"anchor released after the commit", commitBody(pos, anchorA, mark, commit, unA, reset), 5},
		{"copy of a kept mark after the release", commitBody(pos, anchorA, mark,
			bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{3}}, commit, unA,
			bytecode.FlowInstr{Op: bytecode.FlowReset, Args: []int{4}}), 6},
		{"mark copied after the commit, then released", commitBody(pos, anchorA, mark, commit,
			bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{3}}, unA,
			bytecode.FlowInstr{Op: bytecode.FlowReset, Args: []int{4}}), 6},
		{"inner anchor released after the commit, outer held", commitBody(pos, anchorA, anchorB, mark, commit, unB, reset, unA), -1},
		{"outer anchor released after the commit", commitBody(pos, anchorA, anchorB, mark, commit, unA, reset), 6},
		{"kept register written again after the release", commitBody(pos, anchorA, mark, commit, unA, mark, reset), -1},
		{"released after the commit on one path", commitBody(pos, reached, anchorA, mark, commit, jumpFalse(7), unA, reset), 7},
		{"scan commit", commitBody(pos, mark, scanCommit(0, 0, false), reset), 3},
		{"scan commit under the anchor", commitBody(pos, anchorA, mark, scanCommit(0, 0, false), reset, unA), -1},
		{"scan commit with a minimum", commitBody(pos, mark, scanCommit(0, 1, false), reset), -1},
		{"scan commit at a scan site", commitBody(pos, mark, scanCommit(1, 0, false), reset), -1},
		{"guarded scan commit", commitBody(pos, reached, mark, scanCommit(0, 0, true), reset), -1},
	} {
		pc, ok := c.f.RestoreAcrossCommit()
		switch {
		case c.pc < 0 && ok:
			t.Errorf("%s: the reset at %d is rejected", c.name, pc)
		case c.pc >= 0 && (!ok || pc != c.pc):
			t.Errorf("%s: RestoreAcrossCommit = %d, %v, want %d", c.name, pc, ok, c.pc)
		}
	}
}

// TestUnguardedReaderCommit checks that a guarded commit (COMMITIF, SCANCLASSCOMMITIF, CALLIF or
// CALLJUMPIF) loads
// only if a MINREACHED or MINREACHEDAND wrote its guard last on every path to it.
func TestUnguardedReaderCommit(t *testing.T) {
	t.Parallel()
	callIf := bytecode.FlowInstr{Op: bytecode.FlowCallIf, Dst: []int{-1, -1}, Args: []int{5}, Imm: bytecode.FlowCallOf{Commit: true}}
	callJumpIf := bytecode.FlowInstr{Op: bytecode.FlowCallJumpIf, Dst: []int{-1, -1}, Args: []int{5}, Target: 2, Imm: bytecode.FlowCallOf{Commit: true}}
	and := bytecode.FlowInstr{Op: bytecode.FlowMinReachedAnd, Dst: []int{5}, Args: []int{5, 0, 0}}
	for _, c := range []struct {
		name string
		f    *bytecode.Flow
		pc   int // the guarded commit that the rule rejects, or -1
	}{
		{"commit after MINREACHED", commitBody(pos, reached, commitIf), -1},
		{"commit after MINREACHEDAND", commitBody(pos, reached, and, commitIf), -1},
		{"call after MINREACHED", commitBody(pos, reached, callIf), -1},
		{"call jump after MINREACHED", commitBody(pos, reached, callJumpIf), -1},
		{"guard of a constant", commitBody(pos, notGuard, commitIf), 2},
		{"call guard of a constant", commitBody(pos, notGuard, callIf), 2},
		{"call jump guard of a constant", commitBody(pos, notGuard, callJumpIf), 2},
		{"guard written again", commitBody(pos, reached, notGuard, commitIf), 3},
		{"guard on one path", commitBody(pos, notGuard, jumpFalse(4), reached, commitIf), 4},
		{"scan commit after MINREACHED", commitBody(pos, reached, scanCommit(0, 0, true)), -1},
		{"scan commit guard of a constant", commitBody(pos, notGuard, scanCommit(1, 0, true)), 2},
		{"scan commit that reads no guard", commitBody(pos, notGuard, scanCommit(0, 0, false)), -1},
	} {
		pc, ok := c.f.UnguardedCommit()
		switch {
		case c.pc < 0 && ok:
			t.Errorf("%s: the commit at %d is rejected", c.name, pc)
		case c.pc >= 0 && (!ok || pc != c.pc):
			t.Errorf("%s: UnguardedCommit = %d, %v, want %d", c.name, pc, ok, c.pc)
		}
	}
}

// TestUnheldRelease checks that an UNANCHOR loads only if an ANCHOR wrote its register last on
// every path to it, so that it releases only anchors that its own body recorded.
func TestUnheldRelease(t *testing.T) {
	t.Parallel()
	moveA := bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{1}}
	zero := bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{4}, Imm: 0}
	unR4 := bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{4}}
	for _, c := range []struct {
		name string
		f    *bytecode.Flow
		pc   int // the UNANCHOR that the rule rejects, or -1
	}{
		{"release of the anchor", commitBody(pos, anchorA, mark, commit, reset, unA), -1},
		{"anchor on both paths", commitBody(pos, reached, jumpFalse(5), anchorA, bytecode.FlowInstr{Op: bytecode.FlowJump, Target: 6}, anchorA, unA), -1},
		{"copy of the anchor's register", commitBody(pos, anchorA, mark, moveA, unR4, commit, reset), 4},
		{"constant", commitBody(pos, anchorA, mark, zero, unR4, commit, reset), 4},
		{"constant in a callee", commitBody(zero, unR4), 1},
		{"anchor register written again", commitBody(pos, anchorA, zero, bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{1}, Args: []int{4}}, unA), 4},
		{"anchor on one path", commitBody(pos, zero, reached, jumpFalse(5), anchorA, unA), 5},
	} {
		pc, ok := c.f.UnheldRelease()
		switch {
		case c.pc < 0 && ok:
			t.Errorf("%s: the UNANCHOR at %d is rejected", c.name, pc)
		case c.pc >= 0 && (!ok || pc != c.pc):
			t.Errorf("%s: UnheldRelease = %d, %v, want %d", c.name, pc, ok, c.pc)
		}
	}
}

// TestReaderCommitValidation checks that loading a module rejects a body that breaks the rules of
// the commits of reader parses, with the instruction that breaks them.
func TestReaderCommitValidation(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		f    *bytecode.Flow
		want string
	}{
		{"reset across a commit", commitBody(pos, mark, commit, reset), "RESET at 3 may restore a state saved before a commit"},
		{"unguarded commit", commitBody(pos, notGuard, commitIf), "COMMITIF at 2 reads a guard that no MINREACHED wrote"},
		{"unguarded scan commit", commitBody(pos, notGuard, validScanCommit(true)),
			"SCANCLASSCOMMITIF at 2 reads a guard that no MINREACHED wrote"},
		{"release of a copied anchor register", commitBody(pos, anchorA, mark,
			bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{1}},
			bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{4}}, commit, reset),
			"UNANCHOR at 4 releases a register that no ANCHOR wrote"},
		{"release of a constant", commitBody(pos, anchorA, mark,
			bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{4}, Imm: 0},
			bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{4}}, commit, reset),
			"UNANCHOR at 4 releases a register that no ANCHOR wrote"},
		{"release of a constant in a callee", commitBody(
			bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{4}, Imm: 0},
			bytecode.FlowInstr{Op: bytecode.FlowUnanchor, Args: []int{4}}),
			"UNANCHOR at 1 releases a register that no ANCHOR wrote"},
		{"reset after the anchor is released", commitBody(pos, anchorA, mark, commit, unA, reset),
			"RESET at 5 may restore a state saved before a commit"},
	} {
		m := flowModule()
		m.Flows[0] = c.f
		if err := bytecode.ValidateModule(m, noFieldTypes); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}
