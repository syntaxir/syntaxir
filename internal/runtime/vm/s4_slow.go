package vm

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// slowOp runs the decoded instruction in of the frame run fr, an operation that the engine's inner
// loop does not run, as runFlow runs it, and returns the instruction the run continues at. pc is the
// instruction after in. An operation that runFlow's own loop does not run runs through hostOp.
func (s *s4prog) slowOp(p *state.Parser, fr *flowRun, in *xins, pc int) int {
	vm := s.vm
	w, n, vs, t, m, xm, e, f := fr.w, fr.n, fr.v, fr.t, fr.m, fr.x, fr.e, fr.f
	r := &in.r
	switch in.op {
	case opConstW:
		*at(w, r[0]) = in.k
	case opNop:
	case opMoveW:
		*at(w, r[0]) = *at(w, r[1])
	case opMoveN:
		*at(n, r[0]) = *at(n, r[1])
	case opMoveV:
		*at(vs, r[0]) = *at(vs, r[1])
	case opMoveT:
		*at(t, r[0]) = *at(t, r[1])
	case opMoveM:
		*at(m, r[0]) = *at(m, r[1])
	case opMoveX:
		*at(xm, r[0]) = *at(xm, r[1])
	case opMoveE:
		*at(e, r[0]) = *at(e, r[1])
	case opMoveF:
		*at(f, r[0]) = *at(f, r[1])
	case opMoveY:
		*at(fr.y, r[0]) = *at(fr.y, r[1])
	case opMoveU:
		*at(fr.u, r[0]) = *at(fr.u, r[1])
	case opZeroW:
		*at(w, r[0]) = 0
	case opZeroN:
		*at(n, r[0]) = nil
	case opZeroV:
		*at(vs, r[0]) = nil
	case opZeroT:
		*at(t, r[0]) = ""
	case opZeroM:
		*at(m, r[0]) = state.Mark{}
	case opZeroX:
		*at(xm, r[0]) = state.ExpMark{}
	case opZeroE:
		*at(e, r[0]) = nil
	case opZeroF:
		*at(f, r[0]) = nil
	case opZeroY:
		*at(fr.y, r[0]) = nil
	case opZeroU:
		*at(fr.u, r[0]) = nil
	case opEqW:
		*at(w, r[0]) = b2i((*at(w, r[1]) == *at(w, r[2])) != in.flag)
	case opEqN:
		*at(w, r[0]) = b2i((*at(n, r[1]) == *at(n, r[2])) != in.flag)
	case opEqT:
		*at(w, r[0]) = b2i((*at(t, r[1]) == *at(t, r[2])) != in.flag)
	case opEqF:
		*at(w, r[0]) = b2i((*at(f, r[1]) == *at(f, r[2])) != in.flag)
	case opEqY:
		*at(w, r[0]) = b2i((*at(fr.y, r[1]) == *at(fr.y, r[2])) != in.flag)
	case opEqU:
		*at(w, r[0]) = b2i((*at(fr.u, r[1]) == *at(fr.u, r[2])) != in.flag)
	case opLtW:
		*at(w, r[0]) = b2i(*at(w, r[1]) < *at(w, r[2]))
	case opLeW:
		*at(w, r[0]) = b2i(*at(w, r[1]) <= *at(w, r[2]))
	case bytecode.FlowPos:
		*at(w, r[0]) = p.Pos
	case bytecode.FlowSetPos:
		p.Pos = *at(w, r[0])
	case bytecode.FlowJump:
		return int(in.target)
	case bytecode.FlowJumpFalse:
		if *at(w, r[0]) == 0 {
			return int(in.target)
		}
	case bytecode.FlowJumpTrue:
		if *at(w, r[0]) != 0 {
			return int(in.target)
		}
	case bytecode.FlowMatchClass:
		ch, size, ok := p.Peek()
		*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
		if !ok || !vm.has(p, in.x[0], ch) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			return int(in.target)
		}
	case bytecode.FlowGuardJump:
		if vm.guardFails(p, in.x[0], in.k, rune(*at(w, r[0])), *at(w, r[1]) != 0) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			return int(in.target)
		}
	case bytecode.FlowScanClass:
		vm.scanClass(p, w, in, 0, -1, 0)
	case bytecode.FlowScanClassCount:
		vm.scanClass(p, w, in, *at(w, r[4]), -1, 0)
	case bytecode.FlowScanClassAt:
		vm.scanClass(p, w, in, *at(w, r[5]), *at(w, r[4]), int(in.x[2]))
	case opScanAtEnd:
		// SCANCLASSAT and the SCANENDAT after it, as the recursive driver runs them.
		vm.scanClass(p, w, in, *at(w, r[5]), *at(w, r[4]), int(in.x[2]))
		c := &s.xs[pc]
		pc++
		if n := *at(w, c.r[1]); n >= p.Tuning().ScanHotSpan() {
			p.ScanEnd(c.k, *at(w, c.r[0]), n)
		}
	case bytecode.FlowScanClassCommit, bytecode.FlowScanClassCommitIf:
		// Args[2] to Args[4], the start of the walk, its threshold and the guard, are in the opArgs
		// after the instruction.
		a := &s.xs[pc].r
		pc++
		site, start := int(in.x[2]), -1
		if site > 0 {
			start = *at(w, a[0])
		}
		if !fr.committed || in.op == bytecode.FlowScanClassCommitIf && *at(w, a[2]) == 0 {
			vm.scanClass(p, w, in, *at(w, r[4]), start, site)
			break
		}
		x := in.src.Imm.(bytecode.FlowScanCommitOf)
		due := max(x.Min, *at(w, r[5]))
		if site > 0 {
			due = max(due, *at(w, a[1]))
		}
		vm.scanClassCommit(p, w, in, *at(w, r[4]), start, due, x.Span)
	case bytecode.FlowMatchClassNode:
		ch, size, ok := p.Peek()
		*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
		if !ok || !vm.has(p, in.x[0], ch) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			return int(in.target)
		}
		start := p.Pos
		*at(w, r[3]) = start
		p.Advance(size)
		*at(n, r[4]) = newTerminal(p, start, p.Text(start, p.Pos))
	case bytecode.FlowMatchLitNode:
		start := p.Pos
		*at(w, r[0]) = start
		ok := vm.flowMatchLit(p, in.x[0], in.x[1], in.flag)
		*at(w, r[2]) = b2i(ok)
		if !ok {
			return int(in.target)
		}
		*at(n, r[3]) = newTerminal(p, start, vm.m.Strings[in.x[2]])
	case bytecode.FlowMark:
		*at(m, r[0]) = p.Mark()
	case bytecode.FlowReset:
		p.Reset(*at(m, r[0]))
	case bytecode.FlowPeek:
		ch, size, ok := p.Peek()
		*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
	case bytecode.FlowExpect:
		p.Expect(*at(w, r[0]), state.ExpID(in.x[0]))
	case bytecode.FlowSilent:
		// Enters or leaves a lookahead that records no expectations (flow.silent).
		if in.x[0] > 0 {
			p.Silent++
			p.LookBegin(int(in.x[1]))
		} else {
			p.LookEnd(in.flag)
			p.Silent--
		}
	case bytecode.FlowAdvance:
		p.Advance(*at(w, r[0]))
	case bytecode.FlowNewTerminal:
		*at(n, r[0]) = newTerminal(p, *at(w, r[1]), *at(t, r[2]))
	case bytecode.FlowNewSeq, bytecode.FlowNewList:
		kind := valueimpl.SeqKind
		if in.op == bytecode.FlowNewList {
			kind = valueimpl.ListKind
		}
		nd := valueimpl.NewData(kind, int32(*at(w, r[1])), int32(p.Pos), valueimpl.FlagFresh)
		nd.InitElems(*at(vs, r[2]))
		*at(n, r[0]) = p.NewNode(nd)
	case bytecode.FlowNewVals:
		*at(vs, r[0]) = p.Nodes(in.k)[:0]
	case bytecode.FlowAppend:
		*at(vs, r[0]) = append(*at(vs, r[1]), *at(n, r[2]))
	case bytecode.FlowText:
		*at(t, r[0]) = p.Text(*at(w, r[1]), p.Pos)
	case bytecode.FlowKidsLen:
		*at(w, r[0]) = len(p.KidStack)
	case bytecode.FlowKids:
		*at(vs, r[0]) = p.Kids(*at(w, r[1]))
	case bytecode.FlowPushKid:
		// As a framed body of the Go library pushes a value, uncharged.
		p.KidStack = append(p.KidStack, *at(n, r[0]))
	case bytecode.FlowSetCapture:
		p.SetCapture(flowSlot(p, p.Frame, in.k), *at(n, r[0]))
	case bytecode.FlowFrame:
		*at(f, r[0]) = p.Frame
	case bytecode.FlowNewFrame:
		*at(f, r[0]) = p.ScopeFrame(vm.scopeOf[in.k])
	case bytecode.FlowSetFrame:
		state.LiveFrame(*at(f, r[0]))
		p.Frame = *at(f, r[0])
	case bytecode.FlowClearVals:
		state.LiveFrame(*at(f, r[0]))
		clear((*at(f, r[0])).Vals)
	case bytecode.FlowFrameVal:
		fv := *at(f, r[1])
		*at(n, r[0]) = fv.Vals[flowSlot(p, fv, in.k)]
	case bytecode.FlowRunHot:
		*at(w, r[0]) = b2i(p.RunHot(in.k))
	case bytecode.FlowRunWalked:
		p.RunWalked(in.k, *at(w, r[0]))
	case bytecode.FlowRestore:
		p.Pos = *at(w, r[0])
		p.Recovered = p.Recovered[:*at(w, r[1])]
	default:
		next, ev := vm.hostOp(p, fr, in, pc)
		if ev != hostNext {
			panic("internal error: vm: s4: a host operation suspended its run")
		}
		return next
	}
	return pc
}
