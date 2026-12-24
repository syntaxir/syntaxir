package vm

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// s4Chunk is the number of frames in a chunk of the engine's call stack.
const s4Chunk = 32

// s4frame is a frame of a run of the engine: the run of its body over its register windows, the
// marks of the banks before the windows, the call that made it and the states that its save set
// holds (design record 093, The Frame). The root of a run has no rule.
type s4frame struct {
	fr    flowRun
	marks regMark
	rule  *state.Rule
	sr    *srule
	up    int32 // the caller's frame, or -1 for the root of a run
	call  int32 // the call instruction in the caller
	start int
	rec   int
	trail int
	miss  int
	env   *state.Env
	ftop  state.FrameMark
	prev  *state.Frame // the capture frame of the caller, for a rule with captures (kCaps)
	scope *state.Frame // the capture frame of the rule
	cut   bool
	chk   s4Saved // all the states, in the checker build (s4SaveCheck)
}

// s4Machine is the engine's call stack of a parse: chunks of frames that never move, so that a
// frame stays where it is while the runs above it push and pop theirs.
type s4Machine struct {
	chunks []*[s4Chunk]s4frame
	sp     int // the frames in use
}

func (m *s4Machine) reset() {
	for _, c := range m.chunks {
		clear(c[:])
	}
	m.sp = 0
}

func (m *s4Machine) at(i int) *s4frame { return &m.chunks[i/s4Chunk][i%s4Chunk] }

// push returns a new frame at the top of the stack and its index.
func (m *s4Machine) push() (*s4frame, int) {
	i := m.sp
	if i/s4Chunk == len(m.chunks) {
		m.chunks = append(m.chunks, new([s4Chunk]s4frame))
	}
	m.sp++
	return &m.chunks[i/s4Chunk][i%s4Chunk], i
}

// s4MachineOf returns the engine's call stack of the parse p, making it on first use. It is the
// driver state of the VM's machine, which only the iterative model uses otherwise.
func s4MachineOf(mc *Machine) *s4Machine {
	if sm, ok := mc.driver.(*s4Machine); ok {
		return sm
	}
	sm := &s4Machine{}
	mc.driver = sm
	return sm
}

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

// mutate makes s the mutant name of its call kinds and save sets, which the suites must detect
// (design record 093, Testing): a save set that leaves out a row, a frame that does not enter the
// depth of a rule on a cycle, or a call of kindFirstM that neither charges the key nor tests and
// sets the seen bit.
func (s *s4prog) mutate(name string) {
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
	f, fi := sm.push()
	root := fi
	f.fr = flowRun{xf: bd.xf, committed: p.TakeCommitCall()}
	f.rule, f.sr, f.up, f.call = nil, nil, -1, -1
	regs.take(&f.fr, bd.xf, &f.marks)
	pc := int(bd.entry)

	var res *valueimpl.Node
	var ok bool
	for {
		fr := &f.fr
		w, n, vs, t, m := fr.w, fr.n, fr.v, fr.t, fr.m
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
					noProgress(p, fr.xf.srcPC(pc-int(s.bodies[s.bodyOf[pc]].entry)), last)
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
				if kf&kFrame == 0 || slow && kf&kFastParse != 0 || x.x[2] != 0 && fr.committed {
					ev = evGeneric
					break inner
				}
				r := vm.rules[in.x]
				p.Spend()
				if kf&kSeen != 0 {
					p.ChargeKey(r)
					if !p.FirstCall(r) {
						ev = evSeen
						break inner
					}
				}
				sr := &s.rules[in.x]
				cf, ci := sm.push()
				cf.rule, cf.sr, cf.up, cf.call, cf.start, cf.scope = r, sr, int32(fi), int32(pc), p.Pos, nil
				sv := sr.save
				if s4SaveCheck {
					cf.chk = s4SaveAll(p)
				}
				if sv&svRec != 0 {
					cf.rec = len(p.Recovered)
				}
				if sv&svMissing != 0 {
					cf.miss = p.MissingLen
				}
				if sv&svTrail != 0 {
					cf.trail = len(p.Trail)
				}
				if sv&svEnv != 0 {
					cf.env = p.Env
				}
				if sv&svFrameTop != 0 {
					cf.ftop = p.FrameTop()
				}
				if sv&svCut != 0 {
					cf.cut, p.Cut = p.Cut, false
				}
				if kf&kCaps != 0 {
					cf.prev = p.Frame
					cf.scope = p.ScopeFrame(r.Scope)
					p.Frame = cf.scope
				}
				if sr.rec {
					p.Enter()
				}
				p.Stats.Evaluated++
				cb := &s.bodies[sr.body]
				cf.fr = flowRun{xf: cb.xf}
				regs.take(&cf.fr, cb.xf, &cf.marks)
				f, fi = cf, ci
				pc = int(cb.entry)
				fr = &f.fr
				w, n, vs, t, m = fr.w, fr.n, fr.v, fr.t, fr.m
				continue
			default:
				break inner // sHost
			}
			pc++
		}
		switch {
		case isReturn(code[pc].op):
			if fi == root {
				regs.leave(f.fr.xf, &f.marks)
				sm.sp = root
				return res, ok
			}
			res, ok = s.ret(p, f, res, ok)
			call := int(f.call)
			regs.leave(f.fr.xf, &f.marks)
			sm.sp = fi
			fi = int(f.up)
			f = sm.at(fi)
			x := &xs[call]
			*at(f.fr.n, x.r[0]) = res
			*at(f.fr.w, x.r[1]) = b2i(ok)
			pc = call + 1
			if !ok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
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
				v, cok = s4Generic(vm, p, s.callOf(fr, p, x))
				fr.endCommitCall(p)
			}
			*at(f.fr.n, x.r[0]) = v
			*at(f.fr.w, x.r[1]) = b2i(cok)
			if !cok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
				pc = int(code[pc].fail)
			} else {
				pc++
			}
		default:
			pc = s.slowOp(p, fr, &xs[pc], pc+1)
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

// ret ends the frame f of a rule whose body returned v and ok, as InvokePlain ends its call: the
// states of its save set are restored, its value is finished while the frame is still on the stack,
// and only then are the capture frames given back and the environment restored.
func (s *s4prog) ret(p *state.Parser, f *s4frame, v *valueimpl.Node, ok bool) (*valueimpl.Node, bool) {
	sr, sv := f.sr, f.sr.save
	if sr.rec {
		p.Depth--
	}
	if f.scope != nil {
		p.Frame = f.prev
	}
	if sv&svCut != 0 {
		p.Cut = f.cut
	}
	if sv&svTrail != 0 {
		p.Trail = p.Trail[:min(f.trail, len(p.Trail))]
	}
	if ok {
		if sr.novalue {
			v = nil
		} else {
			fv := state.EmptyFrame
			if f.scope != nil {
				state.LiveFrame(f.scope)
				fv = f.scope
			}
			v = p.Finish(f.rule, fv, v, f.start)
		}
	} else {
		p.Pos = f.start
		if sv&svRec != 0 {
			p.Recovered = p.Recovered[:f.rec]
		}
		if sv&svMissing != 0 && p.Missing != nil {
			p.ResetMissing(f.miss)
		}
	}
	if sv&svFrameTop != 0 {
		p.RewindFrames(f.ftop)
	}
	if sv&svEnv != 0 {
		p.Env = f.env
	}
	if s4SaveCheck {
		s4CheckSaved(p, f, ok)
	}
	return v, ok
}
