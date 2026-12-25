package vm

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The events by which the inner loop leaves for the outer loop, at the instruction pc.
const (
	evHost    = iota // run the instruction through its slow twin
	evGeneric        // run the call through the generic protocol
	evSeen           // a call of kindFirstM whose first call memoizes: the rest of Call
)

// s4Attach makes the S4 engine run the Flow bodies of vm, when the loader accepts its module: each
// rule with a Flow body and no stream body, and each line and skip of its Operators Rules. It
// reports whether it did.
func s4Attach(vm *Program) bool {
	s, err := s4Load(vm)
	if err != nil {
		return false
	}
	for i, r := range vm.rules {
		if b := s.flows[i]; b >= 0 && vm.streams[i] == nil {
			r.Body = func(p *state.Parser, min int) (*valueimpl.Node, bool) { return s.run(p, b) }
		}
		if pr := r.OperatorsRule; pr != nil {
			line := func(l *state.OperatorsRuleLine) {
				b := s.lines[l.Entry]
				l.M = func(p *state.Parser) (*valueimpl.Node, bool) { return s.run(p, b) }
			}
			for _, l := range pr.Operands {
				line(l)
			}
			for _, o := range pr.Prefix {
				line(o.Line)
			}
			for _, o := range pr.Led {
				line(o.Line)
			}
			if pr.SkipEntry >= 0 {
				b := s.lines[pr.SkipEntry]
				pr.Skip = func(p *state.Parser) (*valueimpl.Node, bool) { return s.run(p, b) }
			}
		}
	}
	if S4Mutant != "" {
		s.mutate(S4Mutant)
	}
	vm.s4 = s
	return true
}

// mutate makes s the mutant name of its call kinds and save sets or of its code, which the suites
// must detect (design record 093, Testing): a save set that leaves out a row, a frame that does not
// enter the depth of a rule on a cycle, a call of kindFirstM that neither charges the key nor tests
// and sets the seen bit, or one of the code mutants (s4MutantKeepPos...).
func (s *s4prog) mutate(name string) {
	codes := map[string]uint8{"keep-pos": s4MutantKeepPos, "depth-leave": s4MutantDepthLeave, "no-charge-key": s4MutantNoChargeKey, "drop-ok-missing": s4MutantDropOkMissing}
	s.mut |= codes[name]
	rows := map[string]saveSet{"rec": svRec, "missing": svMissing, "trail": svTrail, "env": svEnv, "cut": svCut, "frametop": svFrameTop}
	for i := range s.rules {
		sr := &s.rules[i]
		if row, ok := rows[name]; ok {
			sr.save &^= row
		}
		if name == "depth" {
			sr.rec = false
		}
	}
	if name == "seen" {
		for pc := range s.code {
			if in := &s.code[pc]; in.op == sCall && kindFlags(in.fl)&kSeen != 0 {
				in.fl &^= uint8(kSeen)
			}
		}
	}
}

// run runs the body b as the root of a run of the engine, and the bodies of the calls it makes as
// frames above it where their kinds allow, until the root returns.
func (s *s4prog) run(p *state.Parser, b int32) (*valueimpl.Node, bool) {
	if s4Arm2 {
		return s.run2(p, b)
	}
	return s.run1(p, b)
}

// run1 is run in arm 1 of the prototype: frames and register windows over the operations of the
// recursive driver, which read and write the parser's position and charge each event.
func (s *s4prog) run1(p *state.Parser, b int32) (*valueimpl.Node, bool) {
	vm := s.vm
	mc := machineOf(p)
	regs := &mc.regs
	sm := s4MachineOf(mc)
	code, xs := s.code, s.xs
	slow := s4Slow(p)

	bd := &s.bodies[b]
	committed := p.TakeCommitCall()
	root := sm.recs.sp
	var win s4win
	s.push(regs, sm, bd, -1-b, p.Pos, &win)
	cb := bd // the body of the running frame
	pc := int(bd.entry)

	var res *valueimpl.Node
	var ok bool
	for {
		w, n, vs, t, m := win.w, win.n, win.vs, win.t, win.m
		atRoot := sm.recs.sp-1 == root
		ev := evHost
	inner:
		for {
			in := &code[pc]
			switch in.op {
			case sConstW:
				*at(w, int32(in.a)) = int(in.x)
			case sNop:
			case sMoveW:
				*at(w, int32(in.a)) = *at(w, in.x)
			case sZeroW:
				*at(w, int32(in.a)) = 0
			case sMoveN:
				*at(n, int32(in.a)) = *at(n, in.x)
			case sZeroN:
				*at(n, int32(in.a)) = nil
			case sMoveV:
				*at(vs, int32(in.a)) = *at(vs, in.x)
			case sZeroV:
				*at(vs, int32(in.a)) = nil
			case sMoveT:
				*at(t, int32(in.a)) = *at(t, in.x)
			case sZeroT:
				*at(t, int32(in.a)) = ""
			case sMoveM:
				*at(m, int32(in.a)) = *at(m, in.x)
			case sNot:
				*at(w, int32(in.a)) = 1 - *at(w, in.x)
			case sEqW:
				r := &xs[pc].r
				*at(w, r[0]) = b2i((*at(w, r[1]) == *at(w, r[2])) != xs[pc].flag)
			case sEqN:
				r := &xs[pc].r
				*at(w, r[0]) = b2i((*at(n, r[1]) == *at(n, r[2])) != xs[pc].flag)
			case sLtW:
				r := &xs[pc].r
				*at(w, r[0]) = b2i(*at(w, r[1]) < *at(w, r[2]))
			case sLeW:
				r := &xs[pc].r
				*at(w, r[0]) = b2i(*at(w, r[1]) <= *at(w, r[2]))
			case sAdd:
				r := &xs[pc].r
				*at(w, r[0]) = *at(w, r[1]) + *at(w, r[2])
			case sSub:
				r := &xs[pc].r
				*at(w, r[0]) = *at(w, r[1]) - *at(w, r[2])
			case sPos:
				*at(w, int32(in.a)) = p.Pos
			case sSetPos:
				p.Pos = *at(w, int32(in.a))
			case sJump:
				pc = int(in.fail)
				continue
			case sJumpFalse:
				if *at(w, int32(in.a)) == 0 {
					pc = int(in.fail)
					continue
				}
			case sJumpTrue:
				if *at(w, int32(in.a)) != 0 {
					pc = int(in.fail)
					continue
				}
			case sMatchClass:
				x := &xs[pc]
				ch, size, ok := p.Peek()
				*at(w, x.r[0]), *at(w, x.r[1]), *at(w, x.r[2]) = int(ch), size, b2i(ok)
				if !ok || !vm.has(p, int32(in.a), ch) {
					p.Expect(p.Pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sAdvance:
				p.Advance(*at(w, int32(in.a)))
			case sPeek:
				r := &xs[pc].r
				ch, size, ok := p.Peek()
				*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
			case sGuardJump:
				x := &xs[pc]
				if vm.guardFails(p, int32(in.a), x.k, rune(*at(w, x.r[0])), *at(w, x.r[1]) != 0) {
					p.Expect(p.Pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sGuardLitJump:
				x := &xs[pc]
				if litGuardFails(p, x.x[0], x.flag, x.k) {
					p.Expect(p.Pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sMatchLitJump:
				x := &xs[pc]
				ok := vm.flowMatchLit(p, x.x[0], x.x[1], x.flag)
				*at(w, x.r[1]) = b2i(ok)
				if !ok {
					pc = int(in.fail)
					continue
				}
			case sMatchLit:
				x := &xs[pc]
				*at(w, x.r[1]) = b2i(vm.flowMatchLit(p, x.x[0], x.x[1], x.flag))
			case sMark:
				*at(m, xs[pc].r[0]) = p.Mark()
			case sReset:
				p.Reset(*at(m, xs[pc].r[0]))
			case sMarkPos:
				r := &xs[pc].r
				*at(w, r[0]) = (*at(m, r[1])).Pos
			case sExpect:
				p.Expect(*at(w, xs[pc].r[0]), state.ExpID(in.x))
			case sStep:
				r := &xs[pc].r
				if last := *at(w, r[1]); p.Pos <= last {
					noProgress(p, cb.xf.srcPC(pc-int(cb.entry)), last)
				}
				*at(w, r[0]) = p.Pos
			case sRecLen:
				*at(w, int32(in.a)) = len(p.Recovered)
			case sRestore:
				r := &xs[pc].r
				p.Pos = *at(w, r[0])
				p.Recovered = p.Recovered[:*at(w, r[1])]
			case sScanClass:
				x := &xs[pc]
				c := 0
				if x.op == bytecode.FlowScanClassCount {
					c = *at(w, x.r[4])
				}
				vm.scanClass(p, w, x, c, -1, 0)
			case sReturn:
				r := &xs[pc].r
				res, ok = *at(n, r[0]), *at(w, r[1]) != 0
				break inner
			case sReturnOk:
				res, ok = *at(n, xs[pc].r[0]), true
				break inner
			case sReturnFail:
				res, ok = nil, false
				break inner
			case sCall:
				kf := kindFlags(in.fl)
				x := &xs[pc]
				if kf&kFrame == 0 || slow && kf&kFastParse != 0 || x.x[2] != 0 && committed && atRoot {
					ev = evGeneric
					break inner
				}
				p.Spend()
				if kf&kSeen != 0 {
					if s.mut&s4MutantNoChargeKey == 0 {
						p.ChargeKey(vm.rules[in.x])
					}
					if !p.FirstCall(vm.rules[in.x]) {
						ev = evSeen
						break inner
					}
				}
				cb = s.enter(p, regs, sm, pc, in.x, kf, p.Pos, &win)
				pc = int(cb.entry)
				w, n, vs, t, m = win.w, win.n, win.vs, win.t, win.m
				atRoot = false
				continue
			default:
				break inner // sHost
			}
			pc++
		}
		switch {
		case isReturn(code[pc].op):
			if atRoot {
				s.pop(regs, sm, cb)
				return res, ok
			}
			call, v, cok := s.leave(p, regs, sm, res, ok, &win)
			cb = s.frameBody(sm.recs.top())
			x := &xs[call]
			*at(win.n, x.r[0]) = v
			*at(win.w, x.r[1]) = b2i(cok)
			pc = call + 1
			if !cok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
				pc = int(code[call].fail)
			}
		case ev == evGeneric || ev == evSeen:
			x := &xs[pc]
			rule := vm.rules[x.x[0]]
			var v *valueimpl.Node
			var cok bool
			if ev == evSeen {
				v, cok = s4CallMemo(p, rule, int(x.x[1]))
			} else {
				fr := s.view(regs, sm, cb, &win, committed && atRoot)
				v, cok = s4Generic(vm, p, s.callOf(&fr, p, x))
				fr.endCommitCall(p)
			}
			*at(win.n, x.r[0]) = v
			*at(win.w, x.r[1]) = b2i(cok)
			if !cok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
				pc = int(code[pc].fail)
			} else {
				pc++
			}
		default:
			fr := s.view(regs, sm, cb, &win, committed && atRoot)
			pc = s.slowOp(p, &fr, &xs[pc], pc+1)
		}
	}
}

// isReturn reports whether op ends a body.
func isReturn(op sop) bool { return op == sReturn || op == sReturnOk || op == sReturnFail }

// callOf returns the call that the run fr is suspended at, the decoded instruction x, anchoring a
// committed call as flowRun.call does.
func (s *s4prog) callOf(fr *flowRun, p *state.Parser, x *xins) *xins {
	if x.x[2] != 0 && fr.committed {
		fr.commitCall(p, x)
	}
	return x
}

// s4Generic runs the call x through the generic protocol, as execFlow does.
func s4Generic(vm *Program, p *state.Parser, x *xins) (*valueimpl.Node, bool) {
	switch rule := int(x.x[0]); {
	case vm.direct[rule]:
		return p.CallPlain(vm.rules[rule], int(x.x[1]))
	case x.flag && vm.inlined:
		return p.LeftAnswer(vm.rules[rule])
	case vm.step[rule] && x.x[1] == 0:
		return p.StepCall(vm.rules[rule])
	default:
		return p.Call(vm.rules[rule], int(x.x[1]))
	}
}

// s4CallMemo is the rest of Call for a memoized rule without captures that is no leader, after
// the unit, the key and the first call that memoizes it (state.Parser.Call).
func s4CallMemo(p *state.Parser, r *state.Rule, min int) (*valueimpl.Node, bool) {
	st := &state.CallState{}
	v, ok, hit := p.CallBegin(r, min, st)
	if hit {
		return v, ok
	}
	ist := p.InvokeBegin(r)
	v, ok = r.Body(p, min)
	v, ok = p.InvokeEnd(r, &ist, v, ok)
	return p.CallEnd(r, st, v, ok)
}
