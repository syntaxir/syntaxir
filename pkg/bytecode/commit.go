package bytecode

import "slices"

// RestoreAcrossCommit returns the first instruction of f, in instruction order, that may restore
// the parse to a state saved before a commit that ran since: a RESET, SETPOS, RESTORE or
// RESETMISSING that reads, on some path, a register that held a mark, a position, a number of
// recovered errors or a number of insertions (MARK, POS, RECLEN or MISSINGLEN, or a MOVE, MARKPOS,
// ADD or SUB of one) when a commit ran. ok is false if there is none. The commits are an EMITSTREAM,
// which commits the input and the recovered errors before the position, and the unguarded commits of
// a reader parse: a COMMIT, and a CALL or CALLJUMP of a committed call, whose callee may commit in
// the committed frame it opens. A loaded module has no such instruction (ValidateModule), on any
// path, whether a choice, a loop or a recovery takes it.
//
// A commit of a reader parse leaves a register anchored: one that, on every path to the commit, was
// saved while an ANCHOR was held that is still held at the commit. An ANCHOR is held from where it
// writes its count register until an UNANCHOR releases it, or an anchor recorded before it, or the
// register is written again; the parse keeps the input from a held anchor on, so a reset to an
// anchored register reads input that the parse kept. The register stays anchored only while one of
// those anchors is held: once the last is released, a reset to it may restore a state saved before
// the commit. The validator does not relate the saved
// position to the anchor's: a module that moves the position below a held anchor before it saves a
// mark there is answered at run time by the floor of the parse, which ends it with the error of
// invalid bytecode. The guarded commits (COMMITIF, CALLIF and CALLJUMPIF) have the paths on which
// their guard was false, where they did nothing; the validator checks of them only that a
// MINREACHED wrote the guard (UnguardedCommit).
//
// An instruction continues at the next one unless it is JUMP or RETURN, and at its target if its
// operation has one (FlowShape.Target). The operations, registers and targets must be in range.
func (f *Flow) RestoreAcrossCommit() (pc int, ok bool) {
	n := len(f.Code)
	commits, readerCommits := false, false
	// anchor numbers the registers that an ANCHOR writes, from 0, and is -1 for the others.
	anchor := make([]int, f.Regs)
	for i := range anchor {
		anchor[i] = -1
	}
	k := 0
	for i := range f.Code {
		in := &f.Code[i]
		switch {
		case in.Op == FlowEmitStream:
			commits = true
		case readerCommit(in):
			commits, readerCommits = true, true
		case in.Op == FlowAnchor:
			if d := in.Dst[0]; d >= 0 && anchor[d] < 0 {
				anchor[d] = k
				k++
			}
		}
	}
	if !commits {
		return 0, false
	}
	if !readerCommits {
		k = 0
	}
	words := (f.Regs + 63) / 64
	kw := (k + 63) / 64
	regs := f.Regs
	// For each reached instruction: on some path to it, the registers that may hold a saved state
	// (saved) and those that may hold one saved before a commit that ran since (stale); on every path
	// to it, the anchors held (held) and, for each register, the anchors held since it was saved
	// (under; every anchor for a register that holds no saved state); and on some path to it, for each
	// anchor, the anchors held when it was recorded (outer).
	saved := make([]uint64, n*words)
	stale := make([]uint64, n*words)
	kept := make([]uint64, n*words)
	held := make([]uint64, n*kw)
	under := make([]uint64, n*regs*kw)
	outer := make([]uint64, n*k*kw)
	reached := make([]bool, n)
	queued := make([]bool, n)
	sv, st, kp := make([]uint64, words), make([]uint64, words), make([]uint64, words)
	hd, un, ou := make([]uint64, kw), make([]uint64, regs*kw), make([]uint64, k*kw)
	gone := make([]uint64, kw)
	has := func(set []uint64, r int) bool { return set[r/64]&(1<<(r%64)) != 0 }
	put := func(set []uint64, r int, v bool) {
		if v {
			set[r/64] |= 1 << (r % 64)
		} else {
			set[r/64] &^= 1 << (r % 64)
		}
	}
	all := func(set []uint64) {
		for i := range set {
			set[i] = ^uint64(0)
		}
	}
	// The entry holds no anchor and no saved state.
	all(un)
	copy(under[:regs*kw], un)
	reached[0], queued[0] = true, true
	work := []int{0}
	flow := func(to int) {
		s, t, kt := saved[to*words:(to+1)*words], stale[to*words:(to+1)*words], kept[to*words:(to+1)*words]
		h, u, o := held[to*kw:(to+1)*kw], under[to*regs*kw:(to+1)*regs*kw], outer[to*k*kw:(to+1)*k*kw]
		changed := !reached[to]
		if !reached[to] {
			reached[to] = true
			copy(s, sv)
			copy(t, st)
			copy(kt, kp)
			copy(h, hd)
			copy(u, un)
			copy(o, ou)
		} else {
			merge := func(dst, src []uint64, and bool) {
				for i := range dst {
					v := dst[i] | src[i]
					if and {
						v = dst[i] & src[i]
					}
					if v != dst[i] {
						dst[i], changed = v, true
					}
				}
			}
			merge(s, sv, false)
			merge(t, st, false)
			merge(kt, kp, false)
			merge(h, hd, true)
			merge(u, un, true)
			merge(o, ou, false)
		}
		if changed && !queued[to] {
			queued[to] = true
			work = append(work, to)
		}
	}
	// release ends the anchors of gone: they are no longer held, and no register is held under them.
	// A register that a commit left to the anchors that it was saved under is stale once none of
	// them is held.
	release := func() {
		for i := range hd {
			hd[i] &^= gone[i]
		}
		for r := 0; r < regs; r++ {
			if !has(sv, r) {
				continue
			}
			u := un[r*kw : (r+1)*kw]
			for i := range u {
				u[i] &^= gone[i]
			}
			if has(kp, r) && !anchored(u, hd) {
				put(kp, r, false)
				put(st, r, true)
			}
		}
	}
	// clobber records that the register d no longer holds what it held: no saved state, and, if it
	// counted an anchor, that anchor is released.
	clobber := func(d int) {
		put(sv, d, false)
		put(st, d, false)
		put(kp, d, false)
		if k == 0 {
			return
		}
		all(un[d*kw : (d+1)*kw])
		if a := anchor[d]; a >= 0 {
			clear(gone)
			put(gone, a, true)
			release()
		}
	}
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		queued[pc] = false
		in := &f.Code[pc]
		copy(sv, saved[pc*words:(pc+1)*words])
		copy(st, stale[pc*words:(pc+1)*words])
		copy(kp, kept[pc*words:(pc+1)*words])
		copy(hd, held[pc*kw:(pc+1)*kw])
		copy(un, under[pc*regs*kw:(pc+1)*regs*kw])
		copy(ou, outer[pc*k*kw:(pc+1)*k*kw])
		switch {
		case in.Op == FlowEmitStream:
			for i := range st {
				st[i] |= sv[i]
			}
		case readerCommit(in):
			// A register saved under an anchor that is still held stays fresh while one of those
			// anchors is held (kept).
			for r := 0; r < regs; r++ {
				switch {
				case !has(sv, r) || has(st, r):
				case anchored(un[r*kw:(r+1)*kw], hd):
					put(kp, r, true)
				default:
					put(st, r, true)
				}
			}
		}
		switch in.Op {
		case FlowMark, FlowPos, FlowRecLen, FlowMissingLen:
			if d := in.Dst[0]; d >= 0 {
				clobber(d)
				put(sv, d, true)
				if k > 0 {
					copy(un[d*kw:(d+1)*kw], hd)
				}
			}
		case FlowMove, FlowMarkPos, FlowAdd, FlowSub:
			s, t, kt := false, false, false
			u := make([]uint64, kw)
			all(u)
			for _, a := range in.Args {
				if has(sv, a) {
					s = true
					for i := range u {
						u[i] &= un[a*kw+i]
					}
				}
				t = t || has(st, a)
				kt = kt || has(kp, a)
			}
			if d := in.Dst[0]; d >= 0 {
				clobber(d)
				put(sv, d, s)
				// A copy of a register that an anchor kept across a commit is kept while an anchor
				// that every argument was saved under is held.
				lost := kt && !anchored(u, hd)
				put(st, d, t || lost)
				put(kp, d, kt && !t && !lost)
				if k > 0 {
					copy(un[d*kw:(d+1)*kw], u)
				}
			}
		case FlowAnchor:
			if d := in.Dst[0]; d >= 0 {
				clobber(d)
				if a := anchor[d]; a >= 0 && k > 0 {
					copy(ou[a*kw:(a+1)*kw], hd)
					put(hd, a, true)
				}
			}
		case FlowUnanchor:
			if a := anchor[in.Args[0]]; a >= 0 && k > 0 {
				// Releasing an anchor releases those recorded while it was held.
				clear(gone)
				put(gone, a, true)
				for b := 0; b < k; b++ {
					if has(ou[b*kw:(b+1)*kw], a) {
						put(gone, b, true)
					}
				}
				release()
			}
		default:
			for _, d := range in.Dst {
				if d >= 0 {
					clobber(d)
				}
			}
		}
		if !in.Op.Ends() && pc+1 < n {
			flow(pc + 1)
		}
		if s, _ := in.Op.Shape(); s.Target {
			flow(in.Target)
		}
	}
	for pc := range f.Code {
		in := &f.Code[pc]
		if !reached[pc] {
			continue
		}
		switch in.Op {
		case FlowReset, FlowSetPos, FlowRestore, FlowResetMissing:
			t := stale[pc*words : (pc+1)*words]
			for _, a := range in.Args {
				if has(t, a) {
					return pc, true
				}
			}
		}
	}
	return 0, false
}

// anchored reports whether one of the anchors of under, held since a register was saved, is held
// now (held).
func anchored(under, held []uint64) bool {
	for i := range under {
		if under[i]&held[i] != 0 {
			return true
		}
	}
	return false
}

// readerCommit reports an unguarded commit of a reader parse: a COMMIT, a SCANCLASSCOMMIT that
// compares its count with no minimum and no threshold, whose first commit point needs one
// character, or a CALL or CALLJUMP of a committed call.
func readerCommit(in *FlowInstr) bool {
	switch in.Op {
	case FlowCommit:
		return true
	case FlowScanClassCommit:
		x, ok := in.Imm.(FlowScanCommitOf)
		return ok && x.Min == 0 && x.Site == 0
	case FlowCall, FlowCallJump:
		c, ok := in.Imm.(FlowCallOf)
		return ok && c.Commit
	}
	return false
}

// UnguardedCommit returns the first instruction of f, in instruction order, that is a guarded
// commit (COMMITIF, SCANCLASSCOMMITIF, CALLIF or CALLJUMPIF) whose guard register a MINREACHED or
// MINREACHEDAND did not write last on every path to it. ok is false if there is none. A loaded module has no such
// instruction (ValidateModule). That the guard is false wherever a repetition on the path has not
// reached its minimum is not checked: a module whose guard is wrong is answered by the floor of the
// parse at run time, with the error of invalid bytecode.
func (f *Flow) UnguardedCommit() (pc int, ok bool) {
	return f.notWrittenBy(func(op FlowOp) bool {
		return op == FlowCommitIf || op == FlowScanClassCommitIf || op == FlowCallIf || op == FlowCallJumpIf
	}, func(op FlowOp) bool { return op == FlowMinReached || op == FlowMinReachedAnd })
}

// UnheldRelease returns the first UNANCHOR of f, in instruction order, whose register an ANCHOR did
// not write last on every path to it. ok is false if there is none. A loaded module has no such
// instruction (ValidateModule): an UNANCHOR releases only the anchors recorded since an ANCHOR of
// its own body, in the frame that recorded them, never those of a caller.
func (f *Flow) UnheldRelease() (pc int, ok bool) {
	return f.notWrittenBy(func(op FlowOp) bool { return op == FlowUnanchor },
		func(op FlowOp) bool { return op == FlowAnchor })
}

// notWrittenBy returns the first reached instruction of f, in instruction order, whose operation
// reads reports and whose guard register, Args[4] of a SCANCLASSCOMMITIF and Args[0] of the others,
// an instruction whose operation writes reports did not write last on every path to it.
func (f *Flow) notWrittenBy(reads, writes func(FlowOp) bool) (pc int, ok bool) {
	n := len(f.Code)
	if !slices.ContainsFunc(f.Code, func(in FlowInstr) bool { return reads(in.Op) }) {
		return 0, false
	}
	words := (f.Regs + 63) / 64
	// For each reached instruction, the registers that a writer wrote last on every path to it.
	written := make([]uint64, n*words)
	reached := make([]bool, n)
	queued := make([]bool, n)
	cur := make([]uint64, words)
	reached[0], queued[0] = true, true
	work := []int{0}
	flow := func(to int) {
		w := written[to*words : (to+1)*words]
		changed := !reached[to]
		if !reached[to] {
			reached[to] = true
			copy(w, cur)
		} else {
			for i := range w {
				if v := w[i] & cur[i]; v != w[i] {
					w[i], changed = v, true
				}
			}
		}
		if changed && !queued[to] {
			queued[to] = true
			work = append(work, to)
		}
	}
	for len(work) > 0 {
		pc := work[len(work)-1]
		work = work[:len(work)-1]
		queued[pc] = false
		in := &f.Code[pc]
		copy(cur, written[pc*words:(pc+1)*words])
		for _, d := range in.Dst {
			if d < 0 {
				continue
			}
			if writes(in.Op) {
				cur[d/64] |= 1 << (d % 64)
			} else {
				cur[d/64] &^= 1 << (d % 64)
			}
		}
		if !in.Op.Ends() && pc+1 < n {
			flow(pc + 1)
		}
		if s, _ := in.Op.Shape(); s.Target {
			flow(in.Target)
		}
	}
	for pc := range f.Code {
		in := &f.Code[pc]
		if !reached[pc] || !reads(in.Op) {
			continue
		}
		w := written[pc*words : (pc+1)*words]
		g := in.Args[0]
		if in.Op == FlowScanClassCommitIf {
			g = in.Args[4] // the guard of the repetitions around the scan
		}
		if w[g/64]&(1<<(g%64)) == 0 {
			return pc, true
		}
	}
	return 0, false
}
