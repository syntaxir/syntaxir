package vm

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// flowBody returns the body of rule r run from its decoded Flow body xf with the recursive model:
// each call of a rule is a host call of the parser, and a rule called directly is called plainly.
func flowBody(vm *Program, xf *xflow) func(p *state.Parser, min int) (*valueimpl.Node, bool) {
	return func(p *state.Parser, min int) (*valueimpl.Node, bool) { return execFlow(vm, p, xf) }
}

// execFlow runs the decoded Flow body xf in p with the recursive model.
func execFlow(vm *Program, p *state.Parser, xf *xflow) (*valueimpl.Node, bool) {
	regs := &machineOf(p).regs
	var mark regMark
	fr := flowRun{xf: xf, committed: p.TakeCommitCall()}
	regs.take(&fr, xf, &mark)
	for {
		if !vm.runFlow(p, &fr) {
			regs.leave(xf, &mark)
			return fr.res, fr.ok
		}
		x := fr.call(p)
		var v *valueimpl.Node
		var ok bool
		switch rule := int(x.x[0]); {
		case vm.direct[rule]:
			v, ok = p.CallPlain(vm.rules[rule], int(x.x[1]))
		case x.flag && vm.inlined:
			v, ok = p.LeftAnswer(vm.rules[rule])
		case vm.step[rule] && x.x[1] == 0:
			v, ok = p.StepCall(vm.rules[rule])
		default:
			v, ok = p.Call(vm.rules[rule], int(x.x[1]))
		}
		fr.endCommitCall(p)
		fr.resume(v, ok)
	}
}

// flowRun is a run of a decoded Flow body: its register file, a file of slots in each bank the
// body uses (regFiles), and the instruction it is at. A run that reaches a CALL suspends there, so
// that a driver can run the call (with host recursion in the recursive model, as a frame of its own
// in the iterative model) and resume it with the result. When the body returns, res and ok hold its
// result.
type flowRun struct {
	xf  *xflow
	w   []int
	n   []*valueimpl.Node
	v   [][]*valueimpl.Node
	t   []string
	m   []state.Mark
	x   []state.ExpMark
	e   [][]state.ExpID
	f   []*state.Frame
	y   []*value.SyntaxError
	u   []*state.RunState
	pc  int
	res *valueimpl.Node
	ok  bool
	// committed reports that the body runs in a committed frame (state.Parser.TakeCommitCall).
	committed bool
	// anchors is one more than the number of anchors of the parse before the committed call that the
	// run is suspended at anchored its callee's start, which the call releases when it returns; 0 when
	// the call runs its callee in a frame that is not committed. It is an int32 so that it shares the
	// word of ok and committed: the frames of the iterative model are charged by their size, and the
	// parses without commit points pay nothing for it.
	anchors int32
}

// call returns the call that fr is suspended at. A committed call made in a committed frame whose
// guard, if any, holds runs its callee in a committed frame: call anchors the callee's start and sets
// the frame of the next body that starts as committed (commitCall). A call that is not committed
// takes the one test of its committed immediate, so that call inlines.
func (fr *flowRun) call(p *state.Parser) *xins {
	in := &fr.xf.code[fr.pc]
	if in.x[2] != 0 && fr.committed {
		fr.commitCall(p, in)
	}
	return in
}

// commitCall anchors the start of the callee of the committed call in, made in a committed frame,
// and runs the callee in a committed frame when the guard of a CALLIF or CALLJUMPIF holds.
func (fr *flowRun) commitCall(p *state.Parser, in *xins) {
	if (in.op == bytecode.FlowCallIf || in.op == bytecode.FlowCallJumpIf) && fr.w[in.r[2]] == 0 {
		return
	}
	fr.anchors = int32(p.Anchor(p.Pos, 0)) + 1
	p.SetCommitCall(true)
}

// resume stores the result of the call that fr is suspended at and continues after it, or at the
// target of a CALLJUMP or CALLJUMPIF whose call failed. The driver ends a committed callee's frame
// first (endCommitCall), so that resume inlines.
func (fr *flowRun) resume(v *valueimpl.Node, ok bool) {
	in := &fr.xf.code[fr.pc]
	fr.n[in.r[0]] = v
	fr.w[in.r[1]] = b2i(ok)
	if !ok && (in.op == bytecode.FlowCallJump || in.op == bytecode.FlowCallJumpIf) {
		fr.pc = int(in.target)
		return
	}
	fr.pc++
}

// endCommitCall ends the committed frame of the call that fr is suspended at, if the call made one:
// it releases the anchors that the call recorded. The drivers call it before resume.
func (fr *flowRun) endCommitCall(p *state.Parser) {
	if fr.anchors == 0 {
		return
	}
	p.SetCommitCall(false)
	p.Unanchor(int(fr.anchors) - 1)
	fr.anchors = 0
}

// runFlow runs the decoded Flow body of fr on the parser p until it returns, with its result in fr,
// or reaches a CALL, which it reports. Each operation calls the parser's primitive that the Go form
// of the same operation calls, so that results and charges agree.
func (vm *Program) runFlow(p *state.Parser, fr *flowRun) (call bool) {
	code := fr.xf.code
	pc := fr.pc
	// The loop keeps the banks of the run in locals. A host operation may start a nested run, so
	// the run comes back here after one to read them again: reading them inside the loop costs the
	// interpreter instructions at every operation.
banks:
	w, n, vs, t, m, xm, e, f := fr.w, fr.n, fr.v, fr.t, fr.m, fr.x, fr.e, fr.f
	for {
		in := &code[pc]
		pc++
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
			pc = int(in.target)
		case bytecode.FlowJumpFalse:
			if *at(w, r[0]) == 0 {
				pc = int(in.target)
			}
		case bytecode.FlowJumpTrue:
			if *at(w, r[0]) != 0 {
				pc = int(in.target)
			}
		case bytecode.FlowMatchClass:
			ch, size, ok := p.Peek()
			*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
			if !ok || !vm.has(p, in.x[0], ch) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowGuardJump:
			if vm.guardFails(p, in.x[0], in.k, rune(*at(w, r[0])), *at(w, r[1]) != 0) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowGuardLitJump:
			if litGuardFails(p, in.x[0], in.flag, in.k) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowMatchLitJump:
			ok := vm.flowMatchLit(p, in.x[0], in.x[1], in.flag)
			*at(w, r[1]) = b2i(ok)
			if !ok {
				pc = int(in.target)
			}
		case bytecode.FlowReturn:
			fr.res, fr.ok = *at(n, r[0]), *at(w, r[1]) != 0
			return false
		case bytecode.FlowReturnOk:
			fr.res, fr.ok = *at(n, r[0]), true
			return false
		case bytecode.FlowReturnFail:
			fr.res, fr.ok = nil, false
			return false
		case opZeroNReturnOk:
			*at(n, r[0]) = nil
			fr.res, fr.ok = *at(n, code[pc].r[0]), true
			return false
		case opPosConstW:
			*at(w, r[0]) = p.Pos
			b := &code[pc]
			pc++
			*at(w, b.r[0]) = b.k
		case opPosRecLen:
			*at(w, r[0]) = p.Pos
			b := &code[pc]
			pc++
			*at(w, b.r[0]) = len(p.Recovered)
		case opConstWAdd:
			*at(w, r[0]) = in.k
			b := &code[pc]
			pc++
			*at(w, b.r[0]) = *at(w, b.r[1]) + *at(w, b.r[2])
		case opScanAtEnd:
			vm.scanClass(p, w, in, *at(w, r[5]), *at(w, r[4]), int(in.x[2]))
			c := &code[pc]
			pc++
			if n := *at(w, c.r[1]); n >= p.Tuning().ScanHotSpan() {
				p.ScanEnd(c.k, *at(w, c.r[0]), n)
			}
		case opMarkGuardLitJump:
			*at(m, r[0]) = p.Mark()
			b := &code[pc]
			pc++
			if litGuardFails(p, b.x[0], b.flag, b.k) {
				p.Expect(p.Pos, state.ExpID(b.x[1]))
				pc = int(b.target)
			}
		case opPeekGuardJump:
			ch, size, ok := p.Peek()
			*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
			b := &code[pc]
			pc++
			if vm.guardFails(p, b.x[0], b.k, rune(*at(w, b.r[0])), *at(w, b.r[1]) != 0) {
				p.Expect(p.Pos, state.ExpID(b.x[1]))
				pc = int(b.target)
			}
		case opEqWJumpFalse:
			*at(w, r[0]) = b2i((*at(w, r[1]) == *at(w, r[2])) != in.flag)
			b := &code[pc]
			pc++
			if *at(w, b.r[0]) == 0 {
				pc = int(b.target)
			}
		case opEqWJumpTrue:
			*at(w, r[0]) = b2i((*at(w, r[1]) == *at(w, r[2])) != in.flag)
			b := &code[pc]
			pc++
			if *at(w, b.r[0]) != 0 {
				pc = int(b.target)
			}
		case opLtWJumpFalse:
			*at(w, r[0]) = b2i(*at(w, r[1]) < *at(w, r[2]))
			b := &code[pc]
			pc++
			if *at(w, b.r[0]) == 0 {
				pc = int(b.target)
			}
		case opLtWJumpTrue:
			*at(w, r[0]) = b2i(*at(w, r[1]) < *at(w, r[2]))
			b := &code[pc]
			pc++
			if *at(w, b.r[0]) != 0 {
				pc = int(b.target)
			}
		case opPosMarkPosEqWJumpFalse:
			*at(w, r[0]) = p.Pos
			b, c, d := &code[pc], &code[pc+1], &code[pc+2]
			pc += 3
			*at(w, b.r[0]) = (*at(m, b.r[1])).Pos
			*at(w, c.r[0]) = b2i((*at(w, c.r[1]) == *at(w, c.r[2])) != c.flag)
			if *at(w, d.r[0]) == 0 {
				pc = int(d.target)
			}
		case opPosMarkPos:
			*at(w, r[0]) = p.Pos
			b := &code[pc]
			pc++
			*at(w, b.r[0]) = (*at(m, b.r[1])).Pos
		case opMarkMatchLitJump:
			*at(m, r[0]) = p.Mark()
			b := &code[pc]
			pc++
			ok := vm.flowMatchLit(p, b.x[0], b.x[1], b.flag)
			*at(w, b.r[1]) = b2i(ok)
			if !ok {
				pc = int(b.target)
			}
		case opMatchClassAdvance:
			ch, size, ok := p.Peek()
			*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
			if !ok || !vm.has(p, in.x[0], ch) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
				break
			}
			b := &code[pc]
			pc++
			p.Advance(*at(w, b.r[0]))
		case opPosCallJump:
			// The CALL stays the instruction that fr is suspended at (flowRun.call).
			*at(w, r[0]) = p.Pos
			fr.pc = pc
			return true
		case opMarkCallJump:
			*at(m, r[0]) = p.Mark()
			fr.pc = pc
			return true
		case opResetCallJump:
			p.Reset(*at(m, r[0]))
			fr.pc = pc
			return true
		case bytecode.FlowScanClass:
			vm.scanClass(p, w, in, 0, -1, 0)
		case bytecode.FlowScanClassCount:
			vm.scanClass(p, w, in, *at(w, r[4]), -1, 0)
		case bytecode.FlowScanClassAt:
			vm.scanClass(p, w, in, *at(w, r[5]), *at(w, r[4]), int(in.x[2]))
		case bytecode.FlowScanClassCommit, bytecode.FlowScanClassCommitIf:
			// Args[2] to Args[4], the start of the walk, its threshold and the guard, are in the opArgs
			// after the instruction.
			a := &code[pc].r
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
				pc = int(in.target)
				break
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
				pc = int(in.target)
				break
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
		case bytecode.FlowCall, bytecode.FlowCallJump, bytecode.FlowCallIf, bytecode.FlowCallJumpIf:
			fr.pc = pc - 1
			return true
		case bytecode.FlowStep:
			// The step of a loop iteration is no event (spec/runtime/parsing.md#compute-units) and
			// counts nothing: the counter of the machine checks itself at each event it counts. The
			// step requires the position to have advanced past the one of the loop's last step,
			// which bounds the loop by the input whatever the limits (bytecode.FlowStep).
			if last := *at(w, r[1]); p.Pos <= last {
				noProgress(p, int(fr.xf.srcPC(pc-1)), last)
			}
			*at(w, r[0]) = p.Pos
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
			// As the Go library's Restore.
			p.Pos = *at(w, r[0])
			p.Recovered = p.Recovered[:*at(w, r[1])]
		default:
			pc = vm.hostOp(p, fr, in, pc)
			goto banks
		}
	}
}

// srcPC returns the instruction of the body that the decoded instruction i was decoded from.
func (xf *xflow) srcPC(i int) int {
	pc := 0
	for pc+1 < len(xf.pcs) && int(xf.pcs[pc+1]) <= i {
		pc++
	}
	return pc
}

// noProgress ends the parse with the error of invalid bytecode: the step at pc found the position
// not past last, the position of the loop's last step. Compiled code advances the position from
// one step of a loop to the next, so only made-up code gets here.
//
//go:noinline
func noProgress(p *state.Parser, pc, last int) {
	p.Fail("invalid bytecode: STEP at %d: the position %d is not past %d, the position of the loop's last step", pc, p.Pos, last)
}

// expID returns the parser's ID of the expectation x.
func expID(x bytecode.FlowExpectOf) state.ExpID {
	id := state.ExpID(x.Exp)
	if x.Message {
		id |= state.MsgBit
	}
	return id
}

// newTerminal returns the terminal node of the text from start to the position (flow.newTerminalNode).
func newTerminal(p *state.Parser, start int, text string) *valueimpl.Node {
	return p.NewNode(valueimpl.NewString(valueimpl.MatchKind, int32(start), int32(p.Pos), text, valueimpl.FlagFresh|valueimpl.FlagTerminal))
}

// expect records the expectation x at the position (flow.expect).
func expect(p *state.Parser, x bytecode.FlowExpectOf) { p.Expect(p.Pos, expID(x)) }

// scanClass runs the repetition of the class test of the decoded SCANCLASS, SCANCLASSCOUNT,
// SCANCLASSAT, or of a SCANCLASSCOMMIT or SCANCLASSCOMMITIF that does not commit, in (the class
// in.x[0], the expectation in.x[1]): each character is tested as FlowMatchClass tests it, and one in
// the class is passed as FlowAdvance passes it and counted from n; a walk of the scan site site,
// begun at start, reaches as FlowScanReachAt does when the count is the scan hot span. The peek of
// the test that ends it goes to the first three destinations, the count to the fourth if there is
// one.
func (vm *Program) scanClass(p *state.Parser, w []int, in *xins, n, start, site int) {
	for {
		ch, size, ok := p.Peek()
		if !ok || !vm.has(p, in.x[0], ch) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			w[in.r[0]], w[in.r[1]], w[in.r[2]] = int(ch), size, b2i(ok)
			if in.src.Op != bytecode.FlowScanClass {
				w[in.r[3]] = n
			}
			return
		}
		p.Advance(size)
		n++
		if site > 0 && n == p.Tuning().ScanHotSpan() {
			n = p.ScanReach(site, start, n)
		}
	}
}

// scanClassCommit runs the repetition of the decoded SCANCLASSCOMMIT or SCANCLASSCOMMITIF in in a
// committed frame whose guard holds, as scanClass does with the count n and the walk of the scan site
// in.x[2] begun at start: after each character, once the count has reached due, the count at which
// the scan has reached its minimum, the threshold of its walk and the end of its chunk, the position
// becomes the commit point of the parse and the next chunk ends span characters further.
func (vm *Program) scanClassCommit(p *state.Parser, w []int, in *xins, n, start, due, span int) {
	site := int(in.x[2])
	for {
		ch, size, ok := p.Peek()
		if !ok || !vm.has(p, in.x[0], ch) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			w[in.r[0]], w[in.r[1]], w[in.r[2]], w[in.r[3]] = int(ch), size, b2i(ok), n
			return
		}
		p.Advance(size)
		n++
		if site > 0 && n == p.Tuning().ScanHotSpan() {
			n = p.ScanReach(site, start, n)
		}
		if n >= due {
			p.MarkCommitPoint()
			due = n + span
		}
	}
}

// guardFails reports whether the guard of the class class that adds the depth depth fails for the
// character ch, read if ok (flow.guardFails): the character is not in the class and the alternative
// would not nest too deep.
func (vm *Program) guardFails(p *state.Parser, class int32, depth int, ch rune, ok bool) bool {
	hit := ok && vm.has(p, class, ch)
	return !hit && p.Depth+depth <= p.MaxDepth
}

// triviaSkips reports whether the guard through trivia x skips its alternative, and then makes the
// events of its evaluation (flow.triviaSkips). Only the inlined family takes the guard: a Document's
// parse memoizes the calls on the way and an observed one reports them, and the program runs both. It
// reads the run of the trivia from the position, as the scan reads it, and the character after it, as
// each term reads it, without advancing; where no term can begin there, it counts one unit for each
// call on the way, makes the walk of the run as the scan makes it, records the expectation of the
// class and of each term where the run stops, and leaves the position where it was. A run as long as
// the hot span of scan sites at a scan site is walked as FlowScanReachAt and FlowScanEndAt walk it,
// with the records and the state of the site; a shorter run touches no state of the site, so
// counting its position units is its walk.
func (vm *Program) triviaSkips(p *state.Parser, x *bytecode.FlowTriviaOf) bool {
	if !vm.inlined || p.Inserting() || p.Depth+x.Depth > p.MaxDepth {
		return false
	}
	start, count := p.Pos, 0
	for {
		ch, size, ok := p.Peek()
		if !ok || !vm.has(p, int32(x.Scan.Class), ch) {
			break
		}
		p.Pos += size
		count++
	}
	var ch rune
	var more, read bool
	for i := range x.Terms {
		t := &x.Terms[i]
		var hit bool
		if t.Lit {
			_, hit = p.MatchChar(t.Rune, t.Fold)
		} else {
			if !read {
				ch, _, more = p.Peek()
				read = true
			}
			hit = more && vm.has(p, int32(t.Class), ch)
		}
		if hit {
			p.Pos = start
			return false
		}
	}
	if span := p.Tuning().ScanHotSpan(); x.Site != 0 && count >= span {
		p.Pos = start
		p.SpendN(uint64(x.Calls))
		n := 0
		for {
			ch, size, ok := p.Peek()
			if !ok || !vm.has(p, int32(x.Scan.Class), ch) {
				expect(p, x.Scan.Expect)
				break
			}
			p.Advance(size)
			if n++; n == span {
				n = p.ScanReach(x.Site, start, n)
			}
		}
		p.ScanEnd(x.Site, start, n)
		for i := range x.Terms {
			expect(p, x.Terms[i].Expect)
		}
		p.Pos = start
		return true
	}
	expect(p, x.Scan.Expect)
	for i := range x.Terms {
		expect(p, x.Terms[i].Expect)
	}
	run := p.Pos - start
	p.Pos = start
	p.SpendN(uint64(x.Calls + run))
	return true
}

// litGuardFails reports whether the guard of a literal whose first character is ch, folded if fold,
// that adds the depth depth fails (flow.guardLitFails): the input at the position does not begin
// with the character, compared as the literal compares it (state.Parser.MatchChar), and the
// alternative would not nest too deep.
func litGuardFails(p *state.Parser, ch rune, fold bool, depth int) bool {
	_, hit := p.MatchChar(ch, fold)
	return !hit && p.Depth+depth <= p.MaxDepth
}

// atAnchor reports whether the position is at the anchor of an immediate (flow.atAnchor).
func atAnchor(p *state.Parser, anchor int) bool {
	switch anchor {
	case 0:
		return p.AtInputStart()
	case 1:
		return p.AtEOF()
	case 2:
		return p.AtLineStart()
	}
	return p.AtLineEnd()
}

// flowMatchLit matches the literal str, an index of the string table, case-folded if fold, at the
// position and reports whether it matched (flow.matchLit): a failure records the literal's
// expectation exp and leaves the position where it was.
func (vm *Program) flowMatchLit(p *state.Parser, str, exp int32, fold bool) bool {
	start := p.Pos
	var ok bool
	if fold {
		ok = p.MatchLiteralFold(vm.runes[str])
	} else {
		ok = p.MatchLiteral(vm.runes[str], vm.bytes[str])
	}
	if !ok {
		p.Expect(start, state.ExpID(exp))
		p.Pos = start
	}
	return ok
}

// flowSlot returns the capture slot of the frame f that an instruction names, and fails the parse
// if f has no such slot: a loaded body names slots of the frames it may run with
// (bytecode.ValidateModule), but which frame is current is known only when it runs.
func flowSlot(p *state.Parser, f *state.Frame, slot int) int {
	state.LiveFrame(f)
	if slot >= len(f.Vals) {
		p.Fail("vm: capture slot %d of a frame of %d slots", slot, len(f.Vals))
	}
	return slot
}

func flowShaper(x *bytecode.FlowShapeOf) program.Shaper {
	return program.Shaper{Elems: x.Elems, Shared: x.Shared, K: x.K}
}

// flowShapeTuple returns the tuple node of the result v of a match from start, as the Go library's
// shapeTuple does.
func flowShapeTuple(p *state.Parser, x *bytecode.FlowShapeOf, v *valueimpl.Node, start int) *valueimpl.Node {
	if x.Elems && !(x.Shared && v != nil) {
		return v
	}
	return state.ShapeTuple(p, flowShaper(x), v, start)
}
