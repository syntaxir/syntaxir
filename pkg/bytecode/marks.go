package bytecode

import (
	"errors"
	"fmt"
)

// nodeMark is a set of what the node in a register can be. The null value adds nothing to it.
type nodeMark uint8

const (
	// markHeld is a node that something else can hold: the value of a call, a node read back from a
	// frame or a record, or one that the body has stored.
	markHeld nodeMark = 1 << iota
	// markOwn is a node that the body made and marked (FlowImmOwn).
	markOwn
	// markTuple is a tuple that the body made without the mark.
	markTuple
	// markMade is any other node that the body made without the mark.
	markMade
)

// markEnd is what takes the value that a Flow body returns.
type markEnd struct {
	// shape makes the value of the rule or line from the returned one, or nil if nothing shapes it.
	shape *FlowShapeOf
	// own reports that the end names the shaped value: a rule or an operand line without an action.
	own bool
	// attach reports that the shaped value takes captures: an operator line.
	attach bool
}

var (
	errMarkStored   = errors.New("a node marked own is stored, and nothing clears its mark")
	errMarkMissing  = errors.New("a node that the end of the rule or line names is not marked own")
	errMarkCaptures = errors.New("captures are attached to a value that is not a tuple made for them")
)

// checkMarks checks the marks of the nodes that f makes against what takes them, on every path from the
// first instruction (Own Nodes of the specification). A node marked own only becomes the value of the
// body, for an end that names it: no instruction stores it in a list, a frame, a record or another node.
// The end finds no node that the body made without the mark. Captures are attached to a tuple that the
// body made, and has not stored. A mark that no path brings to a taker has no effect, and is not checked.
//
// The body must be valid as Types requires, and well typed.
func (f *Flow) checkMarks(end markEnd) error {
	n, nr := len(f.Code), f.Regs
	in := make([]nodeMark, n*nr) // what the registers hold at the entry of each reached instruction
	reached, queued := make([]bool, n), make([]bool, n)
	reached[0], queued[0] = true, true
	work := []int{0}
	out, at := make([]nodeMark, nr), make([]nodeMark, nr)
	flow := func(to int, out []nodeMark) {
		set := in[to*nr : (to+1)*nr]
		changed := !reached[to]
		reached[to] = true
		for i, v := range out {
			if set[i]|v != set[i] {
				set[i] |= v
				changed = true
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
		ins := &f.Code[pc]
		copy(out, in[pc*nr:(pc+1)*nr])
		made, err := ins.marks(out, end)
		if err != nil {
			return fmt.Errorf("%v at %d: %w", ins.Op, pc, err)
		}
		copy(at, out)
		s, _ := ins.Op.Shape()
		jumps := 0
		if s.Target {
			jumps = ins.Op.TargetWrites()
		}
		for i, d := range ins.Dst {
			if d < 0 {
				continue
			}
			// The node of an instruction is its one destination of the type node, or the value moved.
			v := nodeMark(0)
			if s.Poly || s.DstTypes[i] == FlowTNode {
				v = made
			}
			out[d] = v
			if i < jumps {
				at[d] = v
			}
		}
		if !ins.Op.Ends() && pc+1 < n {
			flow(pc+1, out)
		}
		if s.Target {
			flow(ins.Target, at)
		}
	}
	return nil
}

// marks returns what the node that the instruction in writes can be when its registers hold regs. A
// node that the instruction stores is held in regs from then on.
func (in *FlowInstr) marks(regs []nodeMark, end markEnd) (nodeMark, error) {
	made := func(own bool, plain nodeMark) nodeMark {
		if own {
			return markOwn
		}
		return plain
	}
	store := func(r int) error {
		if regs[r]&markOwn != 0 {
			return errMarkStored
		}
		if regs[r] != 0 {
			regs[r] = markHeld
		}
		return nil
	}
	switch in.Op {
	case FlowMove:
		return regs[in.Args[0]], nil
	case FlowNewSeq:
		return made(in.Imm.(bool), markTuple), nil
	case FlowNewTerminal, FlowNewList, FlowNewErrorNode:
		return made(in.Imm.(bool), markMade), nil
	case FlowMatchClassNode:
		return made(in.Imm.(FlowClassNodeOf).Own, markMade), nil
	case FlowMatchLitNode:
		return made(in.Imm.(FlowLitNodeOf).Own, markMade), nil
	case FlowNewMissingNode:
		return made(in.Imm.(FlowInsertionOf).Own, markMade), nil
	case FlowInsertMissing:
		if in.Imm.(FlowInsertionOf).Own {
			return 0, errors.New("the insertion makes no node to mark own")
		}
	case FlowShapeSingle, FlowShapeCapture:
		sh := in.Imm.(FlowShapeOf)
		if sh.Mode == 0 {
			if in.Op == FlowShapeCapture {
				return made(sh.Own, markTuple), nil // the unit node of the range
			}
			return 0, nil
		}
		return sh.marks(regs[in.Args[0]], sh.Mode == 2)
	case FlowScopeValue:
		sh := in.Imm.(FlowShapeOf)
		return sh.marks(regs[in.Args[0]], sh.Tuple)
	case FlowAttachFrame:
		if regs[in.Args[0]]&^markTuple != 0 {
			return 0, errMarkCaptures
		}
		return markTuple, nil
	case FlowUnfresh:
		if v := &regs[in.Args[0]]; *v&markOwn != 0 {
			*v = *v&^markOwn | markHeld
		}
	case FlowEmitStream:
		// The delivery clears the mark.
	case FlowReturn, FlowReturnOk:
		return 0, end.check(regs[in.Args[0]])
	case FlowEq, FlowNe:
		// A comparison stores nothing.
	default:
		if s, _ := in.Op.Shape(); !s.Poly {
			for i, t := range s.ArgTypes {
				if t == FlowTNode {
					if err := store(in.Args[i]); err != nil {
						return 0, err
					}
				}
			}
			return markHeld, nil
		}
	}
	return 0, nil
}

// marks returns what the value that sh makes of v can be: the tuple of v if tuple, and else its one
// element.
func (sh FlowShapeOf) marks(v nodeMark, tuple bool) (nodeMark, error) {
	switch {
	case tuple && sh.Elems && !sh.Shared, !tuple && !sh.Elems:
		return v, nil // v itself
	case v&markOwn != 0:
		return 0, errMarkStored
	case !tuple:
		return markHeld, nil
	case sh.Own:
		return markOwn, nil
	}
	return markTuple, nil
}

// check checks the value v that a body returns.
func (e markEnd) check(v nodeMark) error {
	if e.shape != nil {
		var err error
		if v, err = e.shape.marks(v, e.attach || e.shape.Tuple); err != nil {
			return err
		}
	}
	switch {
	case e.own && v&(markTuple|markMade) != 0:
		return errMarkMissing
	case !e.own && v&markOwn != 0:
		return errMarkStored
	case e.attach && v&^markTuple != 0:
		return errMarkCaptures
	}
	return nil
}
