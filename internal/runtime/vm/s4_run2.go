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
// parse that charges each event (each: a parse on the slow path, or one that neither flat path
// reads) has a trip of 1.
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

// s4Flat reports whether the input of p is a whole loaded byte string that the engine reads in place
// for the whole run: no reads of a reader, no pieces of a Document, no floor, no input past the Input
// limit, no budget that the demand raises, and no reader commits, whose commit points drop the input
// below them and so move the window during the run even when a single read loaded all of it.
func s4Flat(p *state.Parser) bool {
	return p.Unit == input.Bytes && p.Eof && p.Pieces == nil && p.Floor == 0 && p.Base == 0 && !p.ReaderCommits &&
		(p.MaxInput <= 0 || len(p.Bs) <= p.MaxInput) && (p.Control == nil || !p.Control.Adaptive)
}

// s4FlatRunes reports whether the input of p is a whole code-point input, decoded up front, that the
// engine reads in place for the whole run, on the conditions of s4Flat: Decode then returns the code
// point at a position of p.In, and Fill neither reads nor raises a budget.
func s4FlatRunes(p *state.Parser) bool {
	return p.Unit == input.CodePoints && p.Eof && p.Pieces == nil && p.Floor == 0 && p.Base == 0 && !p.ReaderCommits &&
		(p.MaxInput <= 0 || len(p.In) <= p.MaxInput) && (p.Control == nil || !p.Control.Adaptive)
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
	// runes is the flat path of a code-point input: the whole input decoded up front, which the
	// terminals read in place in p.In as Decode reads it. The rarer path keeps no local slice, so
	// that the byte path holds no more state across the loop.
	runes := !flat && s4FlatRunes(p)
	var bs []byte
	if flat {
		bs = p.Bs
	}
	k := s4units{c: p.Control, each: slow || !flat && !runes}
	k.reload()

	bd := &s.bodies[b]
	committed := p.TakeCommitCall()
	root := sm.recs.sp
	var win s4win
	s.push(regs, sm, bd, -1-b, p.Pos, &win)
	cb := bd // the body of the running frame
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
		if runes && pos < len(p.In) {
			if pos+1 > p.Hw {
				p.Hw = pos + 1
			}
			return p.In[pos], 1, true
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
		w, n, vs, t, m := win.w, win.n, win.vs, win.t, win.m
		atRoot := sm.recs.sp-1 == root
		ev := evHost
	inner:
		for {
			in := &code[pc]
			switch in.op {
			case sConstW:
				*wat(w, int32(in.a)) = int(in.x)
			case sNop:
			case sMoveW:
				*wat(w, int32(in.a)) = *wat(w, in.x)
			case sZeroW:
				*wat(w, int32(in.a)) = 0
			case sMoveN:
				*wat(n, int32(in.a)) = *wat(n, in.x)
			case sZeroN:
				*wat(n, int32(in.a)) = nil
			case sMoveV:
				*wat(vs, int32(in.a)) = *wat(vs, in.x)
			case sZeroV:
				*wat(vs, int32(in.a)) = nil
			case sMoveT:
				*wat(t, int32(in.a)) = *wat(t, in.x)
			case sZeroT:
				*wat(t, int32(in.a)) = ""
			case sMoveM:
				*wat(m, int32(in.a)) = *wat(m, in.x)
			case sNot:
				*wat(w, int32(in.a)) = 1 - *wat(w, in.x)
			case sEqW:
				x := &xs[pc]
				*wat(w, x.r[0]) = b2i((*wat(w, x.r[1]) == *wat(w, x.r[2])) != x.flag)
			case sEqN:
				x := &xs[pc]
				*wat(w, x.r[0]) = b2i((*wat(n, x.r[1]) == *wat(n, x.r[2])) != x.flag)
			case sLtW:
				r := &xs[pc].r
				*wat(w, r[0]) = b2i(*wat(w, r[1]) < *wat(w, r[2]))
			case sLeW:
				r := &xs[pc].r
				*wat(w, r[0]) = b2i(*wat(w, r[1]) <= *wat(w, r[2]))
			case sAdd:
				r := &xs[pc].r
				*wat(w, r[0]) = *wat(w, r[1]) + *wat(w, r[2])
			case sSub:
				r := &xs[pc].r
				*wat(w, r[0]) = *wat(w, r[1]) - *wat(w, r[2])
			case sPos:
				*wat(w, int32(in.a)) = pos
			case sSetPos:
				pos = *wat(w, int32(in.a))
			case sJump:
				pc = int(in.fail)
				continue
			case sJumpFalse:
				if *wat(w, int32(in.a)) == 0 {
					pc = int(in.fail)
					continue
				}
			case sJumpTrue:
				if *wat(w, int32(in.a)) != 0 {
					pc = int(in.fail)
					continue
				}
			case sMatchClass:
				ch, size, ok := peek(pos)
				if in.fl != 0 {
					r := &xs[pc].r
					*wat(w, r[0]), *wat(w, r[1]), *wat(w, r[2]) = int(ch), size, b2i(ok)
				}
				if !ok || !vm.has(p, int32(in.a), ch) {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
			case sAdvance:
				if size := *wat(w, int32(in.a)); size > 0 {
					pos += size
					k.add(uint64(size))
				} else {
					pos += size
				}
			case sPeek:
				r := &xs[pc].r
				ch, size, ok := peek(pos)
				*wat(w, r[0]), *wat(w, r[1]), *wat(w, r[2]) = int(ch), size, b2i(ok)
			case sGuardJump:
				x := &xs[pc]
				if vm.guardFails(p, int32(in.a), x.k, rune(*wat(w, x.r[0])), *wat(w, x.r[1]) != 0) {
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
				} else if runes && !x.flag && ch != utf8.RuneError {
					// As MatchChar compares a character of a decoded input.
					hit = pos < len(p.In) && p.In[pos] == ch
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
				lok := s.matchLit(p, &k, x, &pos, flat, runes, bs)
				if in.fl != 0 {
					*wat(w, x.r[1]) = b2i(lok)
				}
				if !lok && in.op == sMatchLitJump {
					pc = int(in.fail)
					continue
				}
			case sMark:
				p.Pos = pos
				*wat(m, xs[pc].r[0]) = p.Mark()
			case sReset:
				p.Reset(*wat(m, xs[pc].r[0]))
				pos = p.Pos
			case sMarkPos:
				r := &xs[pc].r
				*wat(w, r[0]) = (*wat(m, r[1])).Pos
			case sExpect:
				expect(*wat(w, xs[pc].r[0]), state.ExpID(in.x))
			case sStep:
				r := &xs[pc].r
				if last := *wat(w, r[1]); pos <= last {
					k.flush()
					p.Pos = pos
					noProgress(p, cb.xf.srcPC(pc-int(cb.entry)), last)
				}
				*wat(w, r[0]) = pos
			case sRecLen:
				*wat(w, int32(in.a)) = len(p.Recovered)
			case sRestore:
				r := &xs[pc].r
				pos = *wat(w, r[0])
				p.Recovered = p.Recovered[:*wat(w, r[1])]
			case sScanClass:
				x := &xs[pc]
				c := 0
				if x.op == bytecode.FlowScanClassCount {
					c = *wat(w, x.r[4])
				}
				for {
					ch, size, ok := peek(pos)
					if !ok || !vm.has(p, x.x[0], ch) {
						expect(pos, state.ExpID(x.x[1]))
						if in.fl != 0 {
							*wat(w, x.r[0]), *wat(w, x.r[1]), *wat(w, x.r[2]) = int(ch), size, b2i(ok)
							if x.op != bytecode.FlowScanClass {
								*wat(w, x.r[3]) = c
							}
						}
						break
					}
					pos += size
					if size > 0 {
						k.add(uint64(size))
					}
					c++
				}
			case sSetCapture:
				// As the slow twins of s4InLoop run these operations.
				x := &xs[pc]
				p.SetCapture(flowSlot(p, p.Frame, x.k), *wat(n, x.r[0]))
			case sPushKid:
				p.KidStack = append(p.KidStack, *wat(n, xs[pc].r[0]))
			case sNewTerminal:
				r := &xs[pc].r
				p.Pos = pos
				*wat(n, r[0]) = newTerminal(p, *wat(w, r[1]), *wat(t, r[2]))
			case sText:
				r := &xs[pc].r
				*wat(t, r[0]) = p.Text(*wat(w, r[1]), pos)
			case sRunHot:
				x := &xs[pc]
				*wat(w, x.r[0]) = b2i(p.RunHot(x.k))
			case sRunWalked:
				x := &xs[pc]
				p.Pos = pos
				p.RunWalked(x.k, *wat(w, x.r[0]))
			case sScanAtEnd:
				// As the slow twin runs opScanAtEnd: scanClass with the count, the start of the walk
				// and the site of the SCANCLASSAT, then the SCANENDAT. The walk of the site at the hot
				// span and the end of a hot run find the position written back and the units charged.
				x := &xs[pc]
				c, start, site := *wat(w, x.r[5]), *wat(w, x.r[4]), int(x.x[2])
				hot := p.Tuning().ScanHotSpan()
				for {
					ch, size, ok := peek(pos)
					if !ok || !vm.has(p, x.x[0], ch) {
						expect(pos, state.ExpID(x.x[1]))
						*wat(w, x.r[0]), *wat(w, x.r[1]), *wat(w, x.r[2]), *wat(w, x.r[3]) = int(ch), size, b2i(ok), c
						break
					}
					pos += size
					if size > 0 {
						k.add(uint64(size))
					}
					c++
					if site > 0 && c == hot {
						k.flush()
						p.Pos = pos
						c = p.ScanReach(site, start, c)
						pos = p.Pos
						k.reload()
						if flat {
							bs = p.Bs
						}
					}
				}
				pc++
				if e := &xs[pc]; *wat(w, e.r[1]) >= hot {
					k.flush()
					p.Pos = pos
					p.ScanEnd(e.k, *wat(w, e.r[0]), *wat(w, e.r[1]))
					pos = p.Pos
					k.reload()
					if flat {
						bs = p.Bs
					}
				}
			case sMatchClassAdvance:
				ch, size, ok := peek(pos)
				live := in.fl != 0
				if live {
					r := &xs[pc].r
					*wat(w, r[0]), *wat(w, r[1]), *wat(w, r[2]) = int(ch), size, b2i(ok)
				}
				if !ok || !vm.has(p, int32(in.a), ch) {
					expect(pos, state.ExpID(in.x))
					pc = int(in.fail)
					continue
				}
				pc++
				if live {
					size = *wat(w, int32(code[pc].a))
				}
				if size > 0 {
					pos += size
					k.add(uint64(size))
				} else {
					pos += size
				}
			case sPeekGuardJump:
				r := &xs[pc].r
				ch, size, ok := peek(pos)
				*wat(w, r[0]), *wat(w, r[1]), *wat(w, r[2]) = int(ch), size, b2i(ok)
				pc++
				g, x := &code[pc], &xs[pc]
				if vm.guardFails(p, int32(g.a), x.k, rune(*wat(w, x.r[0])), *wat(w, x.r[1]) != 0) {
					expect(pos, state.ExpID(g.x))
					pc = int(g.fail)
					continue
				}
			case sPosConstW:
				*wat(w, int32(in.a)) = pos
				pc++
				in = &code[pc]
				*wat(w, int32(in.a)) = int(in.x)
			case sPosRecLen:
				*wat(w, int32(in.a)) = pos
				pc++
				*wat(w, int32(code[pc].a)) = len(p.Recovered)
			case sConstWAdd:
				*wat(w, int32(in.a)) = int(in.x)
				pc++
				r := &xs[pc].r
				*wat(w, r[0]) = *wat(w, r[1]) + *wat(w, r[2])
			case sPosMarkPos:
				*wat(w, int32(in.a)) = pos
				pc++
				r := &xs[pc].r
				*wat(w, r[0]) = (*wat(m, r[1])).Pos
			case sPosMarkPosEqWJumpFalse:
				*wat(w, int32(in.a)) = pos
				pc++
				r := &xs[pc].r
				*wat(w, r[0]) = (*wat(m, r[1])).Pos
				pc++
				x := &xs[pc]
				v := b2i((*wat(w, x.r[1]) == *wat(w, x.r[2])) != x.flag)
				*wat(w, x.r[0]) = v
				pc++
				if v == 0 {
					pc = int(code[pc].fail)
					continue
				}
			case sLtWJumpFalse, sLtWJumpTrue:
				r := &xs[pc].r
				v := b2i(*wat(w, r[1]) < *wat(w, r[2]))
				*wat(w, r[0]) = v
				pc++
				if (v != 0) == (in.op == sLtWJumpTrue) {
					pc = int(code[pc].fail)
					continue
				}
			case sEqWJumpFalse, sEqWJumpTrue:
				x := &xs[pc]
				v := b2i((*wat(w, x.r[1]) == *wat(w, x.r[2])) != x.flag)
				*wat(w, x.r[0]) = v
				pc++
				if (v != 0) == (in.op == sEqWJumpTrue) {
					pc = int(code[pc].fail)
					continue
				}
			case sMarkMatchLitJump, sMarkGuardLitJump:
				p.Pos = pos
				*wat(m, xs[pc].r[0]) = p.Mark()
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
					} else if runes && !x.flag && ch != utf8.RuneError {
						hit = pos < len(p.In) && p.In[pos] == ch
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
				lok := s.matchLit(p, &k, x, &pos, flat, runes, bs)
				if in.fl != 0 {
					*wat(w, x.r[1]) = b2i(lok)
				}
				if !lok {
					pc = int(in.fail)
					continue
				}
			case sReturn, sReturnOk, sReturnFail, sZeroNReturnOk:
				if in.op == sZeroNReturnOk {
					*wat(n, int32(in.a)) = nil
					pc++
					in = &code[pc]
				}
				switch in.op {
				case sReturn:
					r := &xs[pc].r
					res, ok = *wat(n, r[0]), *wat(w, r[1]) != 0
				case sReturnOk:
					res, ok = *wat(n, xs[pc].r[0]), true
				default:
					res, ok = nil, false
				}
				if atRoot {
					break inner
				}
				// The frame's return, in place: its finish, which may charge, sees the units charged.
				if ok && !s.rules[code[sm.recs.top().call].x].novalue {
					k.flush()
				}
				p.Pos = pos
				call, v, cok := s.leave(p, regs, sm, res, ok, &win)
				pos = p.Pos
				cb = s.frameBody(sm.recs.top())
				atRoot = sm.recs.sp-1 == root
				w, n, vs, t, m = win.w, win.n, win.vs, win.t, win.m
				x := &xs[call]
				if live := code[call].a; live != 0 {
					*wat(n, x.r[0]) = v
					*wat(w, x.r[1]) = b2i(cok)
				}
				pc = call + 1
				if !cok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
					pc = int(code[call].fail)
				}
				continue
			case sCall, sPosCall, sMarkCall, sResetCall:
				if in.op != sCall {
					// The instruction before the call, which a jump may reach on its own.
					switch in.op {
					case sPosCall:
						*wat(w, int32(in.a)) = pos
					case sMarkCall:
						p.Pos = pos
						*wat(m, xs[pc].r[0]) = p.Mark()
					default:
						p.Reset(*wat(m, xs[pc].r[0]))
						pos = p.Pos
					}
					pc++
					in = &code[pc]
				}
				kf := kindFlags(in.fl)
				x := &xs[pc]
				if kf&kFrame == 0 || slow && kf&kFastParse != 0 || x.x[2] != 0 && committed && atRoot {
					ev = evGeneric
					break inner
				}
				k.add(1)
				if kf&kSeen != 0 {
					r := vm.rules[in.x]
					p.Pos = pos
					if !p.FirstCall(r) {
						ev = evSeen
						break inner
					}
				}
				if s.rules[in.x].rec && p.Depth >= p.MaxDepth {
					// The nesting limit ends the parse: with the units counted so far.
					k.flush()
					p.Pos = pos
				}
				cb = s.enter(p, regs, sm, pc, in.x, kf, pos, &win)
				pc = int(cb.entry)
				w, n, vs, t, m = win.w, win.n, win.vs, win.t, win.m
				atRoot = false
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
			s.pop(regs, sm, cb)
			return res, ok
		case ev == evGeneric || ev == evSeen:
			x := &xs[pc]
			rule := vm.rules[x.x[0]]
			var v *valueimpl.Node
			var cok bool
			if ev == evSeen {
				v, cok = s4CallMemo(p, rule, int(x.x[1]))
			} else {
				var fr flowRun
				s.view(&fr, regs, sm, cb, &win, committed && atRoot)
				v, cok = s4Generic(vm, p, s.callOf(&fr, p, x))
				fr.endCommitCall(p)
			}
			*wat(win.n, x.r[0]) = v
			*wat(win.w, x.r[1]) = b2i(cok)
			if !cok && (x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf) {
				pc = int(code[pc].fail)
			} else {
				pc++
			}
		default:
			var fr flowRun
			s.view(&fr, regs, sm, cb, &win, committed && atRoot)
			pc = s.slowOp(p, &fr, &xs[pc], pc+1)
		}
		pos = p.Pos
		k.reload()
		if flat {
			bs = p.Bs
		}
	}
}

// matchLit matches the literal of the decoded MATCHLIT or MATCHLITJUMP x at *pos, as flowMatchLit
// matches it at the position: in place in the loaded bytes bs of a flat input for a literal that
// compares byte by byte, in place in the decoded code points p.In of a flat code-point input
// (runes), and otherwise through flowMatchLit with the position written back and the units charged.
func (s *s4prog) matchLit(p *state.Parser, k *s4units, x *xins, pos *int, flat, runes bool, bs []byte) bool {
	if flat && !x.flag && !s.litRepl[x.x[0]] {
		lit := s.vm.bytes[x.x[0]]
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
	if runes && !x.flag {
		lit := s.vm.runes[x.x[0]]
		// As advanceLiteral compares a loaded code-point input, and MatchLiteral counts.
		at := *pos
		rest := p.In[at:]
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
