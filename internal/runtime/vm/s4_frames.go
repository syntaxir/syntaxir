package vm

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// s4Chunk is the number of entries in a chunk of each stack of the engine.
const s4Chunk = 64

// s4stack is a stack of the engine: chunks of entries that never move, so that an entry stays
// where it is while the runs above it push and pop theirs (design record 093, Stacks that never
// move).
type s4stack[T any] struct {
	chunks []*[s4Chunk]T
	sp     int // the entries in use
}

func (s *s4stack[T]) at(i int) *T { return &s.chunks[i/s4Chunk][i%s4Chunk] }

// push returns a new entry at the top of the stack, which holds what the entry there last held.
func (s *s4stack[T]) push() *T {
	i := s.sp
	if i/s4Chunk == len(s.chunks) {
		s.chunks = append(s.chunks, new([s4Chunk]T))
	}
	s.sp++
	return &s.chunks[i/s4Chunk][i%s4Chunk]
}

func (s *s4stack[T]) top() *T { return s.at(s.sp - 1) }

func (s *s4stack[T]) pop() { s.sp-- }

// reset empties the stack and clears its entries, so that they keep no value of the last parse alive.
func (s *s4stack[T]) reset() {
	for _, c := range s.chunks {
		clear(c[:])
	}
	s.sp = 0
}

// s4rec is the record of a frame (design record 093, Layout): the call instruction in the caller,
// which gives the kind, the callee and the failure target, or for the root of a run -1-b of its body
// b; the top of the word bank below the frame's word window; and the start position. The frame's
// saved words are slots of its word window (srule.slots), its saved pointers an entry of the
// pointer stack (s4ptrs), and the tops of the typed banks below its typed windows entries of the
// stack of typed tops, one for each bank the body uses (sbody.tuses), in that order.
type s4rec struct {
	call  int32
	words bankTop
	start int
}

// s4ptrs are the saved states of a frame that are pointers: the environment and the capture-frame
// top of its save set, and for a rule with captures (kCaps) the capture frame of the caller and the
// rule's own.
type s4ptrs struct {
	env   *state.Env
	ftop  state.FrameMark
	prev  *state.Frame
	scope *state.Frame
}

// s4Machine is the engine's state of a parse beside the VM's register banks: the frame records,
// the tops of the typed banks below each frame's typed windows, the saved pointers, and in the
// checker build every saved state of each frame.
type s4Machine struct {
	recs  s4stack[s4rec]
	tops  s4stack[bankTop]
	ptrs  s4stack[s4ptrs]
	saved s4stack[s4Saved]
}

func (m *s4Machine) reset() {
	m.recs.reset()
	m.tops.reset()
	m.ptrs.reset()
	m.saved.reset()
}

// s4MachineOf returns the engine's state of the parse p, making it on first use. It is the
// driver state of the VM's machine, which only the iterative model uses otherwise.
func s4MachineOf(mc *Machine) *s4Machine {
	if sm, ok := mc.driver.(*s4Machine); ok {
		return sm
	}
	sm := &s4Machine{}
	mc.driver = sm
	return sm
}

// s4window returns the file of n slots that push took from the bank b at its top m: in the chunk
// of m when it fitted there, and otherwise at the start of the next chunk (bank.next).
func s4window[T any](b *bank[T], m bankTop, n int) []T {
	c, top := int(m.cur), int(m.top)
	if top+n > len(b.chunks[c]) {
		c, top = c+1, 0
	}
	return b.chunks[c][top : top+n : top+n]
}

// s4win is the register windows of the running frame that the inner loop reads.
type s4win struct {
	w  []int
	n  []*valueimpl.Node
	vs [][]*valueimpl.Node
	t  []string
	m  []state.Mark
}

// frameBody returns the body of the frame whose record is r.
func (s *s4prog) frameBody(r *s4rec) *sbody {
	if r.call < 0 {
		return &s.bodies[-1-r.call]
	}
	return &s.bodies[s.rules[s.code[r.call].x].body]
}

// push pushes a frame that runs the body bd, made by the call instruction call (or -1-b for the
// root of a run of the body b) at the position start, takes its windows and returns them in win.
func (s *s4prog) push(regs *regFiles, sm *s4Machine, bd *sbody, call int32, start int, win *s4win) {
	rec := sm.recs.push()
	rec.call, rec.words, rec.start = call, regs.words.mark(), start
	win.w = regs.words.push(int(bd.nw))
	// The frame has the windows of the banks its body uses and none of its caller's, as a run of
	// the recursive model has: an access to a bank outside its uses faults.
	win.n, win.vs, win.t, win.m = nil, nil, nil, nil
	for _, u := range bd.tuses {
		t := sm.tops.push()
		switch u.bank {
		case bankNode:
			*t = regs.nodes.mark()
			win.n = regs.nodes.push(u.n)
		case bankVals:
			*t = regs.vals.mark()
			win.vs = regs.vals.push(u.n)
		case bankText:
			*t = regs.texts.mark()
			win.t = regs.texts.push(u.n)
		case bankMark:
			*t = regs.marks.mark()
			win.m = regs.marks.push(u.n)
		case bankXMark:
			*t = regs.xmarks.mark()
			regs.xmarks.push(u.n)
		case bankExps:
			*t = regs.exps.mark()
			regs.exps.push(u.n)
		case bankFrame:
			*t = regs.frames.mark()
			regs.frames.push(u.n)
		case bankError:
			*t = regs.errs.mark()
			regs.errs.push(u.n)
		case bankRun:
			*t = regs.runs.mark()
			regs.runs.push(u.n)
		}
	}
}

// pop pops the top frame, whose body is bd, and gives back its windows.
func (s *s4prog) pop(regs *regFiles, sm *s4Machine, bd *sbody) {
	for i := len(bd.tuses) - 1; i >= 0; i-- {
		t := *sm.tops.top()
		sm.tops.pop()
		switch bd.tuses[i].bank {
		case bankNode:
			regs.nodes.release(t)
		case bankVals:
			regs.vals.release(t)
		case bankText:
			regs.texts.release(t)
		case bankMark:
			regs.marks.release(t)
		case bankXMark:
			regs.xmarks.release(t)
		case bankExps:
			regs.exps.release(t)
		case bankFrame:
			regs.frames.release(t)
		case bankError:
			regs.errs.release(t)
		case bankRun:
			regs.runs.release(t)
		}
	}
	regs.words.release(sm.recs.top().words)
	sm.recs.pop()
}

// windows returns in win the windows of the top frame, whose body is bd, as push took them.
func (s *s4prog) windows(regs *regFiles, sm *s4Machine, bd *sbody, win *s4win) {
	win.w = s4window(&regs.words, sm.recs.top().words, int(bd.nw))
	win.n, win.vs, win.t, win.m = nil, nil, nil, nil
	base := sm.tops.sp - len(bd.tuses)
	for i, u := range bd.tuses {
		t := *sm.tops.at(base + i)
		switch u.bank {
		case bankNode:
			win.n = s4window(&regs.nodes, t, u.n)
		case bankVals:
			win.vs = s4window(&regs.vals, t, u.n)
		case bankText:
			win.t = s4window(&regs.texts, t, u.n)
		case bankMark:
			win.m = s4window(&regs.marks, t, u.n)
		}
	}
}

// view returns the run of the top frame, whose body is bd, for the operations that leave the inner
// loop (hostOp and the generic protocol): its windows in every bank it uses, built only on that path.
func (s *s4prog) view(regs *regFiles, sm *s4Machine, bd *sbody, win *s4win, committed bool) flowRun {
	fr := flowRun{xf: bd.xf, w: win.w, n: win.n, v: win.vs, t: win.t, m: win.m, committed: committed}
	base := sm.tops.sp - len(bd.tuses)
	for i, u := range bd.tuses {
		t := *sm.tops.at(base + i)
		switch u.bank {
		case bankXMark:
			fr.x = s4window(&regs.xmarks, t, u.n)
		case bankExps:
			fr.e = s4window(&regs.exps, t, u.n)
		case bankFrame:
			fr.f = s4window(&regs.frames, t, u.n)
		case bankError:
			fr.y = s4window(&regs.errs, t, u.n)
		case bankRun:
			fr.u = s4window(&regs.runs, t, u.n)
		}
	}
	return fr
}

// enter makes the frame of the call at pc of the rule ri, of kind kf, at the position start: it
// saves the states of the rule's save set, takes the capture frame of a rule with captures, enters
// the depth of a rule on a cycle and pushes the frame with its windows. It returns the callee's body.
func (s *s4prog) enter(p *state.Parser, regs *regFiles, sm *s4Machine, pc int, ri int32, kf kindFlags, start int, win *s4win) *sbody {
	r, sr := s.vm.rules[ri], &s.rules[ri]
	bd := &s.bodies[sr.body]
	s.push(regs, sm, bd, int32(pc), start, win)
	if s4SaveCheck {
		*sm.saved.push() = s4SaveAll(p, start)
	}
	sv, w := sr.save, win.w
	if sv&svRec != 0 {
		w[sr.slots[slotRec]] = len(p.Recovered)
	}
	if sv&svMissing != 0 {
		w[sr.slots[slotMissing]] = p.MissingLen
	}
	if sv&svTrail != 0 {
		w[sr.slots[slotTrail]] = len(p.Trail)
	}
	if sv&svCut != 0 {
		w[sr.slots[slotCut]] = b2i(p.Cut)
		p.Cut = false
	}
	if sr.ptrs {
		ps := sm.ptrs.push()
		*ps = s4ptrs{}
		if sv&svEnv != 0 {
			ps.env = p.Env
		}
		if sv&svFrameTop != 0 {
			ps.ftop = p.FrameTop()
		}
		if kf&kCaps != 0 {
			ps.prev = p.Frame
			ps.scope = p.ScopeFrame(r.Scope)
			p.Frame = ps.scope
		}
	}
	if sr.rec {
		p.Enter()
	}
	p.Stats.Evaluated++
	return bd
}

// leave ends the top frame, of a rule whose body returned v and ok, as InvokePlain ends its call:
// the states of its save set are restored, its value is finished while the frame is still on the
// stack, and only then are the capture frames given back and the environment restored. It pops the
// frame, returns the caller's windows in win and returns the call instruction and the call's result.
func (s *s4prog) leave(p *state.Parser, regs *regFiles, sm *s4Machine, v *valueimpl.Node, ok bool, win *s4win) (int, *valueimpl.Node, bool) {
	rec := sm.recs.top()
	call := int(rec.call)
	ri := s.code[call].x
	r, sr := s.vm.rules[ri], &s.rules[ri]
	sv, w := sr.save, win.w
	var ps *s4ptrs
	if sr.ptrs {
		ps = sm.ptrs.top()
	}
	if sr.rec && s.mut&s4MutantDepthLeave == 0 {
		p.Depth--
	}
	if ps != nil && ps.scope != nil {
		p.Frame = ps.prev
	}
	if sv&svCut != 0 {
		p.Cut = w[sr.slots[slotCut]] != 0
	}
	if sv&svTrail != 0 {
		p.Trail = p.Trail[:min(w[sr.slots[slotTrail]], len(p.Trail))]
	}
	if ok {
		if sr.novalue {
			v = nil
		} else {
			fv := state.EmptyFrame
			if ps != nil && ps.scope != nil {
				state.LiveFrame(ps.scope)
				fv = ps.scope
			}
			v = p.Finish(r, fv, v, rec.start)
		}
		if s.mut&s4MutantDropOkMissing != 0 && p.Missing != nil {
			p.ResetMissing(s4MissingAt(p, sr, w))
		}
	} else {
		if s.mut&s4MutantKeepPos == 0 {
			p.Pos = rec.start
		}
		if sv&svRec != 0 {
			p.Recovered = p.Recovered[:w[sr.slots[slotRec]]]
		}
		if sv&svMissing != 0 && p.Missing != nil {
			p.ResetMissing(w[sr.slots[slotMissing]])
		}
	}
	if sv&svFrameTop != 0 {
		p.RewindFrames(ps.ftop)
	}
	if sv&svEnv != 0 {
		p.Env = ps.env
	}
	if ps != nil {
		*ps = s4ptrs{}
		sm.ptrs.pop()
	}
	if s4SaveCheck {
		s4CheckSaved(p, r, sv, sm.saved.top(), ok)
		sm.saved.pop()
	}
	s.pop(regs, sm, &s.bodies[sr.body])
	s.windows(regs, sm, s.frameBody(sm.recs.top()), win)
	return call, v, ok
}

// s4MissingAt returns the missing-token mark that the frame of sr, whose word window is w, saved
// at its call, for the code mutant s4MutantDropOkMissing; 0 when its save set holds none.
func s4MissingAt(p *state.Parser, sr *srule, w []int) int {
	if sr.save&svMissing == 0 {
		return 0
	}
	return w[sr.slots[slotMissing]]
}
