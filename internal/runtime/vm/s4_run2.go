package vm

import (
	"math"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// s4units is the counter of the units of a run of the engine in arm 2 (design record 093, Units):
// the units counted since the last charge, and the units after which the next event reaches a check
// of the parse's counter (state.BudgetControl.TripIn). A parse without a counter counts nothing; a
// parse that charges each event (s4Batched) has a trip of 1.
type s4units struct {
	c    *state.BudgetControl
	u    uint64
	trip uint64
	each bool
}

func (k *s4units) reload() {
	switch {
	case !state.BudgetControlsEnabled || k.c == nil:
		k.trip = math.MaxUint64
	case k.each:
		k.trip = 1
	default:
		k.trip = k.c.TripIn()
	}
}

// add counts n units, and charges the run of them at the event that reaches a check.
func (k *s4units) add(n uint64) {
	k.u += n
	if k.u >= k.trip {
		k.flush()
	}
}

// flush charges the units counted since the last charge.
func (k *s4units) flush() {
	if k.u != 0 {
		if state.BudgetControlsEnabled && k.c != nil {
			k.c.ChargeBatch(k.u)
		}
		k.u = 0
	}
	k.reload()
}

// s4Flat reports whether the input of p is a whole loaded byte string that the engine reads in place:
// no reads of a reader, no pieces of a Document, no floor, no input past the Input limit and no
// budget that the demand raises.
func s4Flat(p *state.Parser) bool {
	return p.Unit == input.Bytes && p.Eof && p.Pieces == nil && p.Floor == 0 && p.Base == 0 &&
		(p.MaxInput <= 0 || len(p.Bs) <= p.MaxInput) && (p.Control == nil || !p.Control.Adaptive)
}

// run2 is run in arm 2 of the prototype: as run1, with the position and the units in locals of the
// loop. Each step that leaves the loop, and each primitive that reads the parser's position, finds
// the position written back; each that charges or checks the counter finds the units charged.
func (s *s4prog) run2(p *state.Parser, b int32) (*valueimpl.Node, bool) {
	vm := s.vm
	mc := machineOf(p)
	regs := &mc.regs
	sm := s4MachineOf(mc)
	code, xs := s.code, s.xs
	slow := s4Slow(p)
	flat := s4Flat(p)
	var bs []byte
	if flat {
		bs = p.Bs
	}
	k := s4units{c: p.Control, each: slow || !flat}
	k.reload()

	bd := &s.bodies[b]
	f, fi := sm.push()
	root := fi
	f.fr = flowRun{xf: bd.xf, committed: p.TakeCommitCall()}
	f.rule, f.sr, f.up, f.call = nil, nil, -1, -1
	regs.take(&f.fr, bd.xf, &f.marks)
	pc := int(bd.entry)
	pos := p.Pos

	// peek reads the character at pos as state.Parser.Peek reads it at the position.
	peek := func(pos int) (rune, int, bool) {
		if flat && pos < len(bs) && bs[pos] < utf8.RuneSelf {
			if pos+1 > p.Hw {
				p.Hw = pos + 1
			}
			return rune(bs[pos]), 1, true
		}
		r, size, examined, ok := p.Decode(pos)
		if examined > p.Hw {
			p.Hw = examined
		}
		return r, size, ok
	}
	expect := func(pos int, id state.ExpID) {
		if p.Silent == 0 && pos >= p.Farthest {
			p.Expect(pos, id)
		}
	}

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
				x := &xs[pc]
				*at(w, x.r[0]) = b2i((*at(w, x.r[1]) == *at(w, x.r[2])) != x.flag)
			case sEqN:
				x := &xs[pc]
				*at(w, x.r[0]) = b2i((*at(n, x.r[1]) == *at(n, x.r[2])) != x.flag)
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
				*at(w, int32(in.a)) = pos
			case sSetPos:
				pos = *at(w, int32(in.a))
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
				ch, size, ok := peek(pos)
				*at(w, x.r[0]), *at(w, x.r[1]), *at(w, x.r[2]) = int(ch), size, b2i(ok)
				if !ok || !vm.has(p, int32(in.a), ch) {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sAdvance:
				if size := *at(w, int32(in.a)); size > 0 {
					pos += size
					k.add(uint64(size))
				} else {
					pos += size
				}
			case sPeek:
				r := &xs[pc].r
				ch, size, ok := peek(pos)
				*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
			case sGuardJump:
				x := &xs[pc]
				if vm.guardFails(p, int32(in.a), x.k, rune(*at(w, x.r[0])), *at(w, x.r[1]) != 0) {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sGuardLitJump:
				x := &xs[pc]
				var hit bool
				if ch := x.x[0]; flat && !x.flag && ch < utf8.RuneSelf && ch != utf8.RuneError {
					// As MatchChar compares a one-byte character.
					hit = pos < len(bs) && bs[pos] == byte(ch)
					if pos+1 > p.Hw {
						p.Hw = pos + 1
					}
				} else {
					p.Pos = pos
					_, hit = p.MatchChar(ch, x.flag)
				}
				if !hit && p.Depth+x.k <= p.MaxDepth {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sMatchLitJump, sMatchLit:
				x := &xs[pc]
				lok := s.matchLit(p, &k, x, &pos, flat, bs)
				*at(w, x.r[1]) = b2i(lok)
				if !lok && in.op == sMatchLitJump {
					pc = int(in.fail)
					continue
				}
			case sMark:
				p.Pos = pos
				*at(m, xs[pc].r[0]) = p.Mark()
			case sReset:
				p.Reset(*at(m, xs[pc].r[0]))
				pos = p.Pos
			case sMarkPos:
				r := &xs[pc].r
				*at(w, r[0]) = (*at(m, r[1])).Pos
			case sExpect:
				expect(*at(w, xs[pc].r[0]), state.ExpID(in.x))
			case sStep:
				r := &xs[pc].r
				if last := *at(w, r[1]); pos <= last {
					k.flush()
					p.Pos = pos
					noProgress(p, fr.xf.srcPC(pc-int(s.bodies[s.bodyOf[pc]].entry)), last)
				}
				*at(w, r[0]) = pos
			case sRecLen:
				*at(w, int32(in.a)) = len(p.Recovered)
			case sRestore:
				r := &xs[pc].r
				pos = *at(w, r[0])
				p.Recovered = p.Recovered[:*at(w, r[1])]
			case sScanClass:
				x := &xs[pc]
				c := 0
				if x.op == bytecode.FlowScanClassCount {
					c = *at(w, x.r[4])
				}
				for {
					ch, size, ok := peek(pos)
					if !ok || !vm.has(p, x.x[0], ch) {
						expect(pos, state.ExpID(x.x[1]))
						*at(w, x.r[0]), *at(w, x.r[1]), *at(w, x.r[2]) = int(ch), size, b2i(ok)
						if x.op != bytecode.FlowScanClass {
							*at(w, x.r[3]) = c
						}
						break
					}
					pos += size
					if size > 0 {
						k.add(uint64(size))
					}
					c++
				}
			case sMatchClassAdvance:
				x := &xs[pc]
				ch, size, ok := peek(pos)
				*at(w, x.r[0]), *at(w, x.r[1]), *at(w, x.r[2]) = int(ch), size, b2i(ok)
				if !ok || !vm.has(p, int32(in.a), ch) {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
				pc++
				if size := *at(w, int32(code[pc].a)); size > 0 {
					pos += size
					k.add(uint64(size))
				} else {
					pos += size
				}
			case sPeekGuardJump:
				r := &xs[pc].r
				ch, size, ok := peek(pos)
				*at(w, r[0]), *at(w, r[1]), *at(w, r[2]) = int(ch), size, b2i(ok)
				pc++
				g, x := &code[pc], &xs[pc]
				if vm.guardFails(p, int32(g.a), x.k, rune(*at(w, x.r[0])), *at(w, x.r[1]) != 0) {
					expect(pos, state.ExpID(g.x))
					pc = int(g.fail)
					continue
				}
			case sEqWJumpFalse, sEqWJumpTrue:
				x := &xs[pc]
				v := b2i((*at(w, x.r[1]) == *at(w, x.r[2])) != x.flag)
				*at(w, x.r[0]) = v
				pc++
				if (v != 0) == (in.op == sEqWJumpTrue) {
					pc = int(code[pc].fail)
					continue
				}
			case sMarkMatchLitJump, sMarkGuardLitJump:
				p.Pos = pos
				*at(m, xs[pc].r[0]) = p.Mark()
				pc++
				in = &code[pc]
				x := &xs[pc]
				if in.op == sGuardLitJump {
					var hit bool
					if ch := x.x[0]; flat && !x.flag && ch < utf8.RuneSelf && ch != utf8.RuneError {
						hit = pos < len(bs) && bs[pos] == byte(ch)
						if pos+1 > p.Hw {
							p.Hw = pos + 1
						}
					} else {
						_, hit = p.MatchChar(ch, x.flag)
					}
					if !hit && p.Depth+x.k <= p.MaxDepth {
						expect(pos, state.ExpID(in.x))
						pc = int(in.fail)
						continue
					}
					break
				}
				if !s.matchLit(p, &k, x, &pos, flat, bs) {
					*at(w, x.r[1]) = 0
					pc = int(in.fail)
					continue
				}
				*at(w, x.r[1]) = 1
			case sReturn:
				r := &xs[pc].r
				res, ok = *at(n, r[0]), *at(w, r[1]) != 0
				if fi == root {
					break inner
				}
				fallthrough
			case sReturnOk, sReturnFail:
				if in.op == sReturnOk {
					res, ok = *at(n, xs[pc].r[0]), true
				} else if in.op == sReturnFail {
					res, ok = nil, false
				}
				if fi == root {
					break inner
				}
				// The frame's return, in place: its finish, which may charge, sees the units charged.
				if ok && !f.sr.novalue {
					k.flush()
				}
				p.Pos = pos
				res, ok = s.ret(p, f, res, ok)
				pos = p.Pos
				call := int(f.call)
				regs.leave(f.fr.xf, &f.marks)
				sm.sp = fi
				fi = int(f.up)
				f = sm.at(fi)
				x := &xs[call]
				fr = &f.fr
				w, n, vs, t, m = fr.w, fr.n, fr.v, fr.t, fr.m
				*at(n, x.r[0]) = res
				*at(w, x.r[1]) = b2i(ok)
				pc = call + 1
				if !ok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
					pc = int(code[call].fail)
				}
				continue
			case sCall:
				kf := kindFlags(in.fl)
				x := &xs[pc]
				if kf&kFrame == 0 || slow && kf&kFastParse != 0 || x.x[2] != 0 && fr.committed {
					ev = evGeneric
					break inner
				}
				r := vm.rules[in.x]
				k.add(1)
				if kf&kSeen != 0 {
					k.flush()
					p.ChargeKey(r)
					k.reload()
					p.Pos = pos
					if !p.FirstCall(r) {
						ev = evSeen
						break inner
					}
				}
				sr := &s.rules[in.x]
				cf, ci := sm.push()
				cf.rule, cf.sr, cf.up, cf.call, cf.start, cf.scope = r, sr, int32(fi), int32(pc), pos, nil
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
					if p.Depth >= p.MaxDepth {
						// The nesting limit ends the parse: with the units counted so far.
						k.flush()
						p.Pos = pos
					}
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
		// Every step out of the loop finds the position written back and the units charged.
		k.flush()
		p.Pos = pos
		switch {
		case isReturn(code[pc].op):
			regs.leave(f.fr.xf, &f.marks)
			sm.sp = root
			return res, ok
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
		pos = p.Pos
		k.reload()
		if flat {
			bs = p.Bs
		}
	}
}

// matchLit matches the literal of the decoded MATCHLIT or MATCHLITJUMP x at *pos, as flowMatchLit
// matches it at the position: in place in the loaded bytes flat for a literal that compares byte by
// byte, and otherwise through flowMatchLit with the position written back and the units charged.
func (s *s4prog) matchLit(p *state.Parser, k *s4units, x *xins, pos *int, flat bool, bs []byte) bool {
	if lit := s.vm.bytes[x.x[0]]; flat && !x.flag && !s.litRepl[x.x[0]] {
		// As advanceLiteral compares a loaded input, and MatchLiteral counts.
		at := *pos
		rest := bs[at:]
		l, c := len(lit), 0
		for c < l && c < len(rest) && rest[c] == lit[c] {
			c++
		}
		if c == l {
			if at+l > p.Hw {
				p.Hw = at + l
			}
			*pos = at + l
			if l > 0 {
				k.add(uint64(l))
			}
			return true
		}
		if at+c+1 > p.Hw {
			p.Hw = at + c + 1
		}
		if p.Silent == 0 && at >= p.Farthest {
			p.Expect(at, state.ExpID(x.x[1]))
		}
		return false
	}
	k.flush()
	p.Pos = *pos
	ok := s.vm.flowMatchLit(p, x.x[0], x.x[1], x.flag)
	*pos = p.Pos
	k.reload()
	return ok
}
