package vm

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// flowBody returns the body of rule r run from its decoded Flow body xf with the recursive model:
// each call of a rule is a host call of the parser, and a rule called directly is called plainly.
func flowBody(vm *Program, xf *xflow) func(p *state.Parser, min int) (*value.Node, bool) {
	return func(p *state.Parser, min int) (*value.Node, bool) { return execFlow(vm, p, xf) }
}

// execFlow runs the decoded Flow body xf in p with the recursive model.
func execFlow(vm *Program, p *state.Parser, xf *xflow) (*value.Node, bool) {
	return vm.execFlowIn(p, &machineOf(p).regs, xf)
}

// execFlowIn runs the decoded Flow body xf in p with the recursive model, its registers on regs, the
// register files of the parse. The call of a plain rule with a Flow body runs that body directly,
// with the steps of state.Parser.CallPlain around it (callPlainFlow), as the iterative model does.
func (vm *Program) execFlowIn(p *state.Parser, regs *regFiles, xf *xflow) (*value.Node, bool) {
	fr := flowRun{xf: xf}
	regs.push(&fr, xf)
	for {
		if !vm.runFlow(p, &fr) {
			regs.release(xf)
			return fr.res, fr.ok
		}
		x := fr.call()
		var v *value.Node
		var ok bool
		switch rule := int(x.x[0]); {
		case vm.direct[rule]:
			r := vm.rules[rule]
			if f := vm.ruleFlow(p, r); f != nil {
				v, ok = vm.callPlainFlow(p, regs, r, f)
			} else {
				v, ok = p.CallPlain(r, int(x.x[1]))
			}
		case x.flag && vm.inlined:
			v, ok = p.LeftAnswer(vm.rules[rule])
		case vm.step[rule] && x.x[1] == 0:
			v, ok = p.StepCall(vm.rules[rule])
		default:
			v, ok = p.Call(vm.rules[rule], int(x.x[1]))
		}
		fr.resume(v, ok)
	}
}

// callPlainFlow is state.Parser.CallPlain of the plain rule r whose call runs the Flow body xf: the
// unit of the call, then the steps of state.Parser.InvokePlain around the body.
func (vm *Program) callPlainFlow(p *state.Parser, regs *regFiles, r *state.Rule, xf *xflow) (*value.Node, bool) {
	p.Spend()
	start, rec, trail, missing := p.Pos, len(p.Recovered), len(p.Trail), p.MissingLen
	prevEnv, prevCut := p.Env, p.Cut
	p.Cut = false
	if r.Rec {
		p.Enter()
	}
	p.Stats.Evaluated++
	v, ok := vm.execFlowIn(p, regs, xf)
	if r.Rec {
		p.Depth--
	}
	p.Cut = prevCut
	p.Trail = p.Trail[:state.Min2(trail, len(p.Trail))]
	if ok {
		v = p.Finish(r, state.EmptyFrame, v, start)
	} else {
		p.Pos = start
		p.Recovered = p.Recovered[:rec]
		p.ResetMissing(missing)
	}
	p.Env = prevEnv
	return v, ok
}

// plainCall is the state of an unmemoized call of a rule without captures, whose steps
// (state.Parser.InvokePlain) the frame of the iterative model that runs the rule's Flow body does:
// begin before the body and end after it.
type plainCall struct {
	inv     state.InvokeState // the state saved by the call
	rec     int               // recovered errors before the call
	missing int               // insertions on the path before the call
}

// begin does the start of InvokePlain for a call of r.
func (c *plainCall) begin(p *state.Parser, r *state.Rule) {
	*c = plainCall{inv: state.InvokeState{PrevEnv: p.Env, PrevCut: p.Cut, Trail: len(p.Trail), Start: p.Pos}, rec: len(p.Recovered), missing: p.MissingLen}
	p.Cut = false
	if r.Rec {
		p.Enter()
	}
	p.Stats.Evaluated++
}

// end does the end of InvokePlain for a call of r whose body returned v and ok, and returns the
// call's value.
func (c *plainCall) end(p *state.Parser, r *state.Rule, v *value.Node, ok bool) *value.Node {
	if r.Rec {
		p.Depth--
	}
	p.Cut = c.inv.PrevCut
	p.Trail = p.Trail[:state.Min2(c.inv.Trail, len(p.Trail))]
	if ok {
		v = p.Finish(r, state.EmptyFrame, v, c.inv.Start)
	} else {
		p.Pos = c.inv.Start
		p.Recovered = p.Recovered[:c.rec]
		p.ResetMissing(c.missing)
	}
	p.Env = c.inv.PrevEnv
	return v
}

// flowRun is a run of a decoded Flow body: its register file, a file of slots in each bank the
// body uses (regFiles), and the instruction it is at. A run that reaches a CALL suspends there, so
// that a driver can run the call (with host recursion in the recursive model, as a frame of its own
// in the iterative model) and resume it with the result. When the body returns, res and ok hold its
// result.
type flowRun struct {
	xf  *xflow
	w   []int
	n   []*value.Node
	v   [][]*value.Node
	t   []string
	m   []state.Mark
	x   []state.ExpMark
	e   [][]state.ExpID
	f   []*state.Frame
	y   []*value.SyntaxError
	u   []*state.RunState
	pc  int
	res *value.Node
	ok  bool
}

// call returns the CALL or CALLJUMP that fr is suspended at.
func (fr *flowRun) call() *xins { return &fr.xf.code[fr.pc] }

// resume stores the result of the CALL or CALLJUMP that fr is suspended at and continues after it,
// or at the target of a CALLJUMP whose call failed.
func (fr *flowRun) resume(v *value.Node, ok bool) {
	in := &fr.xf.code[fr.pc]
	fr.n[in.r[0]] = v
	fr.w[in.r[1]] = b2i(ok)
	if !ok && in.op == bytecode.FlowCallJump {
		fr.pc = int(in.target)
		return
	}
	fr.pc++
}

// runFlow runs the decoded Flow body of fr on the parser p until it returns, with its result in fr,
// or reaches a CALL, which it reports. Each operation calls the parser's primitive that the Go form
// of the same operation calls, so that results and charges agree.
func (vm *Program) runFlow(p *state.Parser, fr *flowRun) (call bool) {
	code := fr.xf.code
	w, n, vs, t, m, xm, e, f := fr.w, fr.n, fr.v, fr.t, fr.m, fr.x, fr.e, fr.f
	for pc := fr.pc; ; {
		in := &code[pc]
		pc++
		r := &in.r
		switch in.op {
		case opConstW:
			w[r[0]] = in.k
		case opNop:
		case opMoveW:
			w[r[0]] = w[r[1]]
		case opMoveN:
			n[r[0]] = n[r[1]]
		case opMoveV:
			vs[r[0]] = vs[r[1]]
		case opMoveT:
			t[r[0]] = t[r[1]]
		case opMoveM:
			m[r[0]] = m[r[1]]
		case opMoveX:
			xm[r[0]] = xm[r[1]]
		case opMoveE:
			e[r[0]] = e[r[1]]
		case opMoveF:
			f[r[0]] = f[r[1]]
		case opMoveY:
			fr.y[r[0]] = fr.y[r[1]]
		case opMoveU:
			fr.u[r[0]] = fr.u[r[1]]
		case opZeroW:
			w[r[0]] = 0
		case opZeroN:
			n[r[0]] = nil
		case opZeroV:
			vs[r[0]] = nil
		case opZeroT:
			t[r[0]] = ""
		case opZeroM:
			m[r[0]] = state.Mark{}
		case opZeroX:
			xm[r[0]] = state.ExpMark{}
		case opZeroE:
			e[r[0]] = nil
		case opZeroF:
			f[r[0]] = nil
		case opZeroY:
			fr.y[r[0]] = nil
		case opZeroU:
			fr.u[r[0]] = nil
		case opEqW:
			w[r[0]] = b2i((w[r[1]] == w[r[2]]) != in.flag)
		case opEqN:
			w[r[0]] = b2i((n[r[1]] == n[r[2]]) != in.flag)
		case opEqT:
			w[r[0]] = b2i((t[r[1]] == t[r[2]]) != in.flag)
		case opEqF:
			w[r[0]] = b2i((f[r[1]] == f[r[2]]) != in.flag)
		case opEqY:
			w[r[0]] = b2i((fr.y[r[1]] == fr.y[r[2]]) != in.flag)
		case opEqU:
			w[r[0]] = b2i((fr.u[r[1]] == fr.u[r[2]]) != in.flag)
		case opLtW:
			w[r[0]] = b2i(w[r[1]] < w[r[2]])
		case opLeW:
			w[r[0]] = b2i(w[r[1]] <= w[r[2]])
		case opTrap:
			panic(fmt.Sprintf("internal error: vm: %v at an instruction that no path reaches", in.src.Op))
		case bytecode.FlowNot:
			w[r[0]] = 1 - w[r[1]]
		case bytecode.FlowPos:
			w[r[0]] = p.Pos
		case bytecode.FlowSetPos:
			p.Pos = w[r[0]]
		case bytecode.FlowCut:
			w[r[0]] = b2i(p.Cut)
		case bytecode.FlowSetCut:
			p.Cut = w[r[0]] != 0
		case bytecode.FlowJump:
			pc = int(in.target)
		case bytecode.FlowJumpFalse:
			if w[r[0]] == 0 {
				pc = int(in.target)
			}
		case bytecode.FlowJumpTrue:
			if w[r[0]] != 0 {
				pc = int(in.target)
			}
		case bytecode.FlowMatchClass:
			ch, size, ok := p.Peek()
			w[r[0]], w[r[1]], w[r[2]] = int(ch), size, b2i(ok)
			if !ok || !vm.has(p, in.x[0], ch) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowGuardJump:
			if vm.guardFails(p, in.x[0], in.k, rune(w[r[0]]), w[r[1]] != 0) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowGuardLitJump:
			if litGuardFails(p, in.x[0], in.flag, in.k) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowTriviaGuardJump:
			if vm.triviaSkips(p, in.src.Imm.(bytecode.FlowTriviaOf)) {
				pc = int(in.target)
			}
		case bytecode.FlowAssertJump:
			if !atAnchor(p, int(in.x[0])) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
			}
		case bytecode.FlowMatchLitJump:
			ok := vm.flowMatchLit(p, in.x[0], in.x[1], in.flag)
			w[r[1]] = b2i(ok)
			if !ok {
				pc = int(in.target)
			}
		case bytecode.FlowReturn:
			fr.res, fr.ok = n[r[0]], w[r[1]] != 0
			return false
		case bytecode.FlowReturnOk:
			fr.res, fr.ok = n[r[0]], true
			return false
		case bytecode.FlowReturnFail:
			fr.res, fr.ok = nil, false
			return false
		case bytecode.FlowScanClass:
			vm.scanClass(p, w, in, 0, -1, 0)
		case bytecode.FlowScanClassCount:
			vm.scanClass(p, w, in, w[r[4]], -1, 0)
		case bytecode.FlowScanClassAt:
			vm.scanClass(p, w, in, w[r[5]], w[r[4]], int(in.x[2]))
		case bytecode.FlowMatchClassNode:
			ch, size, ok := p.Peek()
			w[r[0]], w[r[1]], w[r[2]] = int(ch), size, b2i(ok)
			if !ok || !vm.has(p, in.x[0], ch) {
				p.Expect(p.Pos, state.ExpID(in.x[1]))
				pc = int(in.target)
				break
			}
			start := p.Pos
			w[r[3]] = start
			p.Advance(size)
			n[r[4]] = newTerminal(p, start, p.Text(start, p.Pos))
		case bytecode.FlowMatchLitNode:
			start := p.Pos
			w[r[0]] = start
			ok := vm.flowMatchLit(p, in.x[0], in.x[1], in.flag)
			w[r[2]] = b2i(ok)
			if !ok {
				pc = int(in.target)
				break
			}
			n[r[3]] = newTerminal(p, start, vm.m.Strings[in.x[2]])
		case bytecode.FlowMark:
			m[r[0]] = p.Mark()
		case bytecode.FlowReset:
			p.Reset(m[r[0]])
		case bytecode.FlowPeek:
			ch, size, ok := p.Peek()
			w[r[0]], w[r[1]], w[r[2]] = int(ch), size, b2i(ok)
		case bytecode.FlowGuard:
			w[r[0]] = b2i(vm.guardFails(p, in.x[0], in.k, rune(w[r[1]]), w[r[2]] != 0))
		case bytecode.FlowGuardLit:
			w[r[0]] = b2i(litGuardFails(p, in.x[0], in.flag, in.k))
		case bytecode.FlowTriviaGuard:
			w[r[0]] = b2i(vm.triviaSkips(p, in.src.Imm.(bytecode.FlowTriviaOf)))
		case bytecode.FlowExpect:
			p.Expect(w[r[0]], state.ExpID(in.x[0]))
		case bytecode.FlowCall, bytecode.FlowCallJump:
			fr.pc = pc - 1
			return true
		case bytecode.FlowUnfresh:
			if v := n[r[0]]; v != nil {
				nodes.D(v).Fresh = false
			}
		case bytecode.FlowAdd:
			w[r[0]] = w[r[1]] + w[r[2]]
		case bytecode.FlowSub:
			w[r[0]] = w[r[1]] - w[r[2]]
		case bytecode.FlowStep:
			// The step of a loop iteration is no event (spec/runtime/parsing.md#compute-units) and
			// counts nothing: the counter of the machine checks itself at each event it counts. The
			// step requires the position to have advanced past the one of the loop's last step,
			// which bounds the loop by the input whatever the limits (bytecode.FlowStep).
			if last := w[r[1]]; p.Pos <= last {
				noProgress(p, int(fr.xf.srcPC(pc-1)), last)
			}
			w[r[0]] = p.Pos
		case bytecode.FlowSilent:
			// Enters or leaves a lookahead that records no expectations (flow.silent).
			x := in.src.Imm.(bytecode.FlowSilenceOf)
			if x.Delta > 0 {
				p.Silent++
				p.LookBegin(x.Site)
			} else {
				p.LookEnd(x.Ok)
				p.Silent--
			}
		case bytecode.FlowAdvance:
			p.Advance(w[r[0]])
		case bytecode.FlowInClass:
			w[r[0]] = b2i(vm.has(p, int32(in.k), rune(w[r[1]])))
		case bytecode.FlowAtAnchor:
			w[r[0]] = b2i(atAnchor(p, in.k))
		case bytecode.FlowMatchLit:
			w[r[1]] = b2i(vm.flowMatchLit(p, in.x[0], in.x[1], in.flag))
		case bytecode.FlowIsolate:
			xm[r[0]] = p.Isolate(p.Pos)
		case bytecode.FlowUnisolate:
			w[r[0]], e[r[1]] = p.Unisolate(xm[r[2]])
		case bytecode.FlowMergeExpected:
			p.MergeExpected(w[r[0]], e[r[1]])
		case bytecode.FlowMergeRenamed:
			p.MergeExpected(w[r[0]], state.RenamedExpected(p, e[r[1]], state.ExpID(in.x[0])))
		case bytecode.FlowNewTerminal:
			n[r[0]] = newTerminal(p, w[r[1]], t[r[2]])
		case bytecode.FlowNewSeq, bytecode.FlowNewList:
			kind := valueimpl.SeqKind
			if in.op == bytecode.FlowNewList {
				kind = valueimpl.ListKind
			}
			nd := nodes.Data{Kind: kind, Start: int32(w[r[1]]), End: int32(p.Pos), Fresh: true}
			nd.InitElems(vs[r[2]])
			n[r[0]] = p.NewNode(nd)
		case bytecode.FlowNewVals:
			vs[r[0]] = p.Nodes(in.k)[:0]
		case bytecode.FlowAppend:
			vs[r[0]] = append(vs[r[1]], n[r[2]])
		case bytecode.FlowSpread:
			vs[r[0]] = nodes.D(n[r[2]]).AppendElems(vs[r[1]])
		case bytecode.FlowText:
			t[r[0]] = p.Text(w[r[1]], p.Pos)
		case bytecode.FlowLiteralText:
			t[r[0]] = p.LiteralText(w[r[1]], vm.literals[in.k])
		case bytecode.FlowStr:
			// A string constant keeps its bytes: it is no matching text (nodes.LiteralValue).
			t[r[0]] = vm.m.Strings[in.k]
		case bytecode.FlowKidsLen:
			w[r[0]] = len(p.KidStack)
		case bytecode.FlowKids:
			vs[r[0]] = p.Kids(w[r[1]])
		case bytecode.FlowDropKids:
			p.TruncateKids(w[r[0]])
		case bytecode.FlowPushKid:
			// As a framed body of the Go library pushes a value, uncharged.
			p.KidStack = append(p.KidStack, n[r[0]])
		case bytecode.FlowShapeSingle:
			x := in.src.Imm.(bytecode.FlowShapeOf)
			v, start := n[r[2]], w[r[3]]
			switch x.Mode {
			case int(program.SinglePass):
				e, ok := flowShaper(x).OneFlat(v)
				if !ok {
					e = flowShaper(x).One(v)
				}
				n[r[0]], w[r[1]] = e, 1
			case int(program.SingleTuple):
				n[r[0]], w[r[1]] = flowShapeTuple(p, x, v, start), 1
			default:
				n[r[0]], w[r[1]] = nil, 0
			}
		case bytecode.FlowScopeValue:
			x := in.src.Imm.(bytecode.FlowShapeOf)
			v, start := n[r[1]], w[r[2]]
			if x.Tuple {
				n[r[0]] = flowShapeTuple(p, x, v, start)
			} else {
				e, ok := flowShaper(x).OneFlat(v)
				if !ok {
					e = flowShaper(x).One(v)
				}
				n[r[0]] = e
			}
		case bytecode.FlowSetCapture:
			p.SetCapture(flowSlot(p, p.Frame, in.k), n[r[0]])
		case bytecode.FlowMarkPos:
			w[r[0]] = m[r[1]].Pos
		case bytecode.FlowFrame:
			f[r[0]] = p.Frame
		case bytecode.FlowNewFrame:
			f[r[0]] = p.ScopeFrame(vm.scopeOf[in.k])
		case bytecode.FlowSetFrame:
			p.Frame = f[r[0]]
		case bytecode.FlowClearVals:
			clear(f[r[0]].Vals)
		case bytecode.FlowFrameVal:
			fv := f[r[1]]
			n[r[0]] = fv.Vals[flowSlot(p, fv, in.k)]
		case bytecode.FlowAttachFrame:
			sc, fv := vm.scopeOf[in.k], f[r[3]]
			if len(sc.Names) != len(fv.Vals) {
				p.Fail("vm: a scope of %d names attached from a frame of %d slots", len(sc.Names), len(fv.Vals))
			}
			n[r[0]] = p.AttachCaptures(n[r[1]], sc, fv, w[r[2]], p.Pos)
		case bytecode.FlowShapeCapture:
			// As the Go library's ShapeCapture: ShapeSingle, or the unit node of the range, which
			// charges a unit for the value (spec/runtime/parsing.md#cost).
			x := in.src.Imm.(bytecode.FlowShapeOf)
			v, start := n[r[1]], w[r[2]]
			switch x.Mode {
			case int(program.SinglePass):
				if e, ok := flowShaper(x).OneFlat(v); ok {
					v = e
				} else {
					v = flowShaper(x).One(v)
				}
			case int(program.SingleTuple):
				v = flowShapeTuple(p, x, v, start)
			default:
				v = p.NewNode(nodes.Data{Kind: valueimpl.SeqKind, Start: int32(start), End: int32(p.Pos), Fresh: true})
			}
			n[r[0]] = v
		case bytecode.FlowRunHot:
			w[r[0]] = b2i(p.RunHot(in.k))
		case bytecode.FlowRunBegin:
			x := in.src.Imm.(bytecode.FlowRunWalkOf)
			if x.Build {
				p.SkipBeginList(x.Site, x.KeyEnv)
			} else {
				p.SkipBegin(x.Site, x.KeyEnv)
			}
		case bytecode.FlowRunWalked:
			p.RunWalked(in.k, w[r[0]])
		case bytecode.FlowSkipVisit:
			p.SkipVisit()
		case bytecode.FlowSkipHit:
			w[r[0]] = b2i(p.SkipHit())
		case bytecode.FlowSkipValue:
			p.SkipValue(n[r[0]])
		case bytecode.FlowSkipEnd:
			p.SkipEndDrop()
		case bytecode.FlowSkipKids:
			vs[r[0]] = p.SkipKids()
		case bytecode.FlowScanReach:
			w[r[0]] = p.ScanReach(in.k, w[r[1]], w[r[2]])
		case bytecode.FlowScanEnd:
			p.ScanEnd(in.k, w[r[0]], w[r[1]])
		case bytecode.FlowScanReachAt:
			c := w[r[2]]
			if c == p.Tuning().ScanHotSpan() {
				c = p.ScanReach(in.k, w[r[1]], c)
			}
			w[r[0]] = c
		case bytecode.FlowScanEndAt:
			if c := w[r[1]]; c >= p.Tuning().ScanHotSpan() {
				p.ScanEnd(in.k, w[r[0]], c)
			}
		case bytecode.FlowScanKids:
			vs[r[0]] = p.ScanKids(in.k, w[r[1]], w[r[2]], w[r[3]])
		case bytecode.FlowPred:
			// Evaluates the predicate's action expression in the current frame.
			w[r[0]] = b2i(vm.predicate(p, in.k))
		case bytecode.FlowBind:
			// Evaluates the bound action expression in the current frame.
			x := in.src.Imm.(bytecode.FlowBindOf)
			w[r[0]] = b2i(vm.bind(p, x.Var, x.Action))
		case bytecode.FlowKeep:
			// Keeps the expectations of a failed recovery body beyond their scope.
			e[r[0]] = p.Keep(e[r[1]])
		case bytecode.FlowMakeError:
			fr.y[r[0]] = p.RecoveryError(w[r[1]], e[r[2]])
		case bytecode.FlowAppendError:
			p.PushRecovered(fr.y[r[0]])
		case bytecode.FlowNewErrorNode:
			n[r[0]] = errorNode(p, w[r[1]], fr.y[r[2]])
		case bytecode.FlowRecLen:
			w[r[0]] = len(p.Recovered)
		case bytecode.FlowInserting:
			w[r[0]] = b2i(p.Inserting())
		case bytecode.FlowInsertMissing:
			se, ok := p.InsertMissingAt(in.src.Imm.(bytecode.FlowInsertionOf).Site, e[r[2]])
			fr.y[r[0]], w[r[1]] = se, b2i(ok)
		case bytecode.FlowNewMissingNode:
			x := in.src.Imm.(bytecode.FlowInsertionOf)
			n[r[0]] = p.MissingNode(w[r[1]], vm.m.Strings[x.Text], fr.y[r[2]])
		case bytecode.FlowMissingScope:
			w[r[0]] = int(p.EnterMissingScope(state.ExpID(in.x[0])))
		case bytecode.FlowMissingScopeEnd:
			p.LeaveMissingScope(state.ExpID(w[r[0]]))
		case bytecode.FlowMissingLen:
			w[r[0]] = p.MissingLen
		case bytecode.FlowResetMissing:
			p.ResetMissing(w[r[0]])
		case bytecode.FlowRestore:
			// As the Go library's Restore.
			p.Pos = w[r[0]]
			p.Recovered = p.Recovered[:w[r[1]]]
		case bytecode.FlowStreamOn:
			rule := vm.rules[in.k]
			w[r[0]] = b2i(p.StreamsIn(rule.ID, rule.Rec))
		case bytecode.FlowStreamStart:
			// Begins the chunks of a #stream repetition.
			if state.StreamPrefixIsolation {
				p.StartStreamChunks()
			}
		case bytecode.FlowEmitStream:
			p.EmitStream(n[r[0]], p.Pos)
		case bytecode.FlowResumeOn:
			w[r[0]] = b2i(p.Runs != nil && p.Silent == 0)
		case bytecode.FlowResumeStart:
			// A run lives until its repetition ends, which may be after nested calls that start runs
			// of their own, so each has its own state.
			x, run := in.src.Imm.(bytecode.FlowResumeOf), &state.RunState{}
			p.RunStart(run, x.Site, x.Min, x.Max, x.Shiftable)
			fr.u[r[0]] = run
		case bytecode.FlowResumeMore:
			w[r[0]] = b2i(p.RunMore(fr.u[r[1]]))
		case bytecode.FlowResumeNext:
			v, ok := p.RunNext(fr.u[r[2]])
			n[r[0]], w[r[1]] = v, b2i(ok)
		case bytecode.FlowResumeBegin:
			p.RunBegin(fr.u[r[0]])
		case bytecode.FlowResumeEnd:
			p.RunEnd(fr.u[r[0]], w[r[1]] != 0, n[r[2]])
		case bytecode.FlowResumeFinish:
			p.RunFinish(fr.u[r[0]])
		default:
			panic(fmt.Sprintf("internal error: vm: flow operation %d", in.op))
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
func newTerminal(p *state.Parser, start int, text string) *value.Node {
	return p.NewNode(nodes.Data{Kind: valueimpl.MatchKind, Start: int32(start), End: int32(p.Pos), Text: text, Terminal: true, Fresh: true})
}

// expect records the expectation x at the position (flow.expect).
func expect(p *state.Parser, x bytecode.FlowExpectOf) { p.Expect(p.Pos, expID(x)) }

// scanClass runs the repetition of the class test of the decoded SCANCLASS, SCANCLASSCOUNT or
// SCANCLASSAT in (the class in.x[0], the expectation in.x[1]): each character is tested as
// FlowMatchClass tests it, and one in the class is passed as FlowAdvance passes it and counted from
// n; a walk of the scan site site, begun at start, reaches as FlowScanReachAt does when the count is
// the scan hot span. The peek of the test that ends it goes to the first three destinations, the
// count to the fourth if there is one.
func (vm *Program) scanClass(p *state.Parser, w []int, in *xins, n, start, site int) {
	for {
		ch, size, ok := p.Peek()
		if !ok || !vm.has(p, in.x[0], ch) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			w[in.r[0]], w[in.r[1]], w[in.r[2]] = int(ch), size, b2i(ok)
			if in.op != bytecode.FlowScanClass {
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
func (vm *Program) triviaSkips(p *state.Parser, x bytecode.FlowTriviaOf) bool {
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
	if slot >= len(f.Vals) {
		p.Fail("vm: capture slot %d of a frame of %d slots", slot, len(f.Vals))
	}
	return slot
}

func flowShaper(x bytecode.FlowShapeOf) program.Shaper {
	return program.Shaper{Elems: x.Elems, Shared: x.Shared, K: x.K}
}

// flowShapeTuple returns the tuple node of the result v of a match from start, as the Go library's
// shapeTuple does.
func flowShapeTuple(p *state.Parser, x bytecode.FlowShapeOf, v *value.Node, start int) *value.Node {
	if x.Elems && !(x.Shared && v != nil) {
		return v
	}
	return state.ShapeTuple(p, flowShaper(x), v, start)
}
