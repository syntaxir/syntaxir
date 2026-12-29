package bytecode

import "slices"

// HeldSlots returns, in increasing order, the capture slots that f sets to a held list: the slots of
// the SETCAPTUREs that may read a register that a HOLDKIDS wrote. ok is false if another instruction
// may read such a register, or may take the list from the slot (frameLeak), which pc is one of. A held
// list is the parser's own and ends with the rule, so nothing but the action of the rule may read it,
// from the slot. A loaded module has no such instruction (ValidateModule).
//
// An instruction continues at the next one unless it is JUMP or RETURN, and at its target if its
// operation has one (FlowShape.Target). The operations, registers and targets must be in range.
func (f *Flow) HeldSlots() (slots []int, pc int, ok bool) {
	if !f.holds() {
		return nil, 0, true
	}
	frames := f.frames()
	if pc, leak := f.frameLeak(frames); leak {
		return nil, pc, false
	}
	for i := range f.Code {
		if f.Code[i].Op != FlowHoldKids || f.Code[i].Dst[0] < 0 {
			continue
		}
		reg := f.Code[i].Dst[0]
		reached := make([]bool, len(f.Code))
		// work holds the instructions that begin with the list in reg.
		var work []int
		flow := func(to int) {
			if to < len(f.Code) && !reached[to] {
				reached[to] = true
				work = append(work, to)
			}
		}
		flow(i + 1)
		for len(work) > 0 {
			at := work[len(work)-1]
			work = work[:len(work)-1]
			in := &f.Code[at]
			if slices.Contains(in.Args, reg) {
				if in.Op != FlowSetCapture || frames[at].cur&nestedFrame != 0 {
					return nil, at, false
				}
				slots = append(slots, in.Imm.(int))
			}
			s, _ := in.Op.Shape()
			written := slices.Index(in.Dst, reg)
			if s.Target && (written < 0 || written >= in.Op.TargetWrites()) {
				flow(in.Target)
			}
			if !in.Op.Ends() && written < 0 {
				flow(at + 1)
			}
		}
	}
	slices.Sort(slots)
	return slices.Compact(slots), 0, true
}

// HeldReads returns the action expressions of the predicates and bindings of f that may read the capture
// frame of the rule, where the slots of HeldSlots are.
func (f *Flow) HeldReads() []int {
	var reads []int
	frames := f.frames()
	for i := range f.Code {
		if in := &f.Code[i]; frames[i].cur&ruleFrame != 0 {
			if x, ok := in.Imm.(FlowBindOf); ok {
				reads = append(reads, x.Action)
			} else if in.Op == FlowPred {
				reads = append(reads, in.Imm.(int))
			}
		}
	}
	return reads
}

// frameLeak returns an instruction of f that may read the values of the capture frame of the rule, by
// which a held list would become part of a value.
func (f *Flow) frameLeak(frames []frameState) (pc int, ok bool) {
	for i := range f.Code {
		in, regs := &f.Code[i], frames[i].regs
		if in.Op == FlowFrameVal && regs[in.Args[0]]&ruleFrame != 0 || in.Op == FlowAttachFrame && regs[in.Args[2]]&ruleFrame != 0 {
			return i, true
		}
	}
	return 0, false
}

// The capture frames that a register or the current frame may be: that of the rule, or one that a
// NEWFRAME of the body made.
const (
	ruleFrame uint8 = 1 << iota
	nestedFrame
)

// frameState is what frames knows before an instruction: the frames that may be the current one and
// those that each register may hold. cur is 0 before an instruction that nothing reaches.
type frameState struct {
	cur  uint8
	regs []uint8
}

// frames returns the frameState before each instruction of f.
func (f *Flow) frames() []frameState {
	states := make([]frameState, len(f.Code))
	for i := range states {
		states[i].regs = make([]uint8, f.Regs)
	}
	work := []int{0}
	states[0].cur = ruleFrame
	// join adds s to the state before the instruction to, and visits it again if that adds a frame.
	join := func(to int, cur uint8, regs []uint8) {
		if to >= len(states) {
			return
		}
		t := &states[to]
		changed := cur&^t.cur != 0
		t.cur |= cur
		for r, k := range regs {
			changed = changed || k&^t.regs[r] != 0
			t.regs[r] |= k
		}
		if changed {
			work = append(work, to)
		}
	}
	for len(work) > 0 {
		at := work[len(work)-1]
		work = work[:len(work)-1]
		in := &f.Code[at]
		cur, regs := states[at].cur, slices.Clone(states[at].regs)
		var made uint8
		switch in.Op {
		case FlowFrame:
			made = cur
		case FlowNewFrame:
			made = nestedFrame
		case FlowMove:
			made = regs[in.Args[0]]
		case FlowSetFrame:
			cur = regs[in.Args[0]]
		}
		for _, d := range in.Dst {
			if d >= 0 {
				regs[d] = made
			}
		}
		if s, _ := in.Op.Shape(); s.Target {
			join(in.Target, cur, regs)
		}
		if !in.Op.Ends() {
			join(at+1, cur, regs)
		}
	}
	return states
}

// holds reports whether f has a HOLDKIDS.
func (f *Flow) holds() bool {
	return slices.ContainsFunc(f.Code, func(in FlowInstr) bool { return in.Op == FlowHoldKids })
}
