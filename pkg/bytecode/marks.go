package bytecode

import (
	"errors"
	"fmt"
	"slices"
)

// nodeMark is a set of what a node can be. The null value adds nothing to it.
type nodeMark uint8

const (
	// markHeld is a node that the body did not make, or whose mark it cleared: the value of a call, or a
	// node read back from a frame or a record.
	markHeld nodeMark = 1 << iota
	// markOwn is a node that the body made and marked (FlowImmOwn).
	markOwn
	// markTuple is a tuple that the body made without the mark and has not stored.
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
// body, for an end that names it: no instruction stores it in a list, a frame, a record or another node,
// or delivers it from a stream. The end finds no node that the body made without the mark. Captures are
// attached to a tuple that the body made, and has not stored. A mark that no path brings to a taker has
// no effect, and is not checked.
//
// The body must be valid as Types requires, and well typed.
func (f *Flow) checkMarks(end markEnd) error {
	c := newMarkCheck(f, end)
	return c.run()
}

// markCheck is the analysis of checkMarks. It follows nodes, not registers: at the entry of an
// instruction, the registers that can hold one node are a group with one set of marks, so an
// instruction that stores the node through one of its registers changes it for all of them.
//
// Its state holds only the registers that matter, and at an instruction only those that a later
// instruction reads. It visits the instructions in reverse postorder, so an instruction outside a loop
// is visited once, after every instruction that leads to it. The work is then about the sum of the
// lengths of the live ranges of the registers that matter.
type markCheck struct {
	f   *Flow
	end markEnd
	// order lists the reachable instructions in reverse postorder, and rank is the position of each
	// instruction in it, or -1.
	order, rank []int
	// live lists, for each reachable instruction, the registers that matter and that it or a later
	// instruction reads before they are written, in increasing order. in holds a node for each of them,
	// or is nil while no path has reached the instruction.
	live [][]int
	in   [][]liveNode
	// matters reports the registers that matter.
	matters []bool
	// The state while an instruction is visited: the group of each register that matters, and the marks
	// of each group.
	group []int
	marks []nodeMark
	// first and out are the scratch of enter.
	first []int
	out   []liveNode
	// visits counts the visits of instructions, and nodes the registers in the states that they passed
	// on: the work of the analysis.
	visits, nodes int
}

// liveNode is the node of one register at the entry of an instruction.
type liveNode struct {
	first int      // the position in the live registers of the first one that can hold the same node
	marks nodeMark // the marks of the node
}

func newMarkCheck(f *Flow, end markEnd) *markCheck {
	n := len(f.Code)
	c := &markCheck{f: f, end: end, live: make([][]int, n), in: make([][]liveNode, n)}
	c.sort()
	c.findMattering()
	c.findLive()
	return c
}

// succ returns the instructions that pc continues at: the next one and its target, or -1 for either.
func (c *markCheck) succ(pc int) (next, target int) {
	next, target = -1, -1
	in := &c.f.Code[pc]
	if !in.Op.Ends() && pc+1 < len(c.f.Code) {
		next = pc + 1
	}
	if s, _ := in.Op.Shape(); s.Target {
		target = in.Target
	}
	return next, target
}

// sort sets order and rank.
func (c *markCheck) sort() {
	n := len(c.f.Code)
	c.rank = make([]int, n)
	for pc := range c.rank {
		c.rank[pc] = -1
	}
	// A depth-first walk that keeps its own stack, so that a long body does not deepen the host stack.
	// An instruction is on the stack with the number of its successors that the walk has followed.
	type frame struct{ pc, followed int }
	stack := []frame{{pc: 0}}
	c.rank[0] = 0
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		next, target := c.succ(top.pc)
		to := next
		switch top.followed {
		case 1:
			to = target
		case 2:
			c.order = append(c.order, top.pc)
			stack = stack[:len(stack)-1]
			continue
		}
		top.followed++
		if to >= 0 && c.rank[to] < 0 {
			c.rank[to] = 0
			stack = append(stack, frame{pc: to})
		}
	}
	slices.Reverse(c.order)
	for i, pc := range c.order {
		c.rank[pc] = i
	}
}

// findMattering sets matters: the registers that can hold a node that the body made, those whose node
// takes captures, and those that share a node with one of them. Any other register holds no node with a
// mark to check.
func (c *markCheck) findMattering() {
	// parent joins the registers that an instruction can give one node, as a forest.
	parent := make([]int, c.f.Regs)
	for r := range parent {
		parent[r] = r
	}
	find := func(r int) int {
		for parent[r] != r {
			parent[r] = parent[parent[r]]
			r = parent[r]
		}
		return r
	}
	var roots []int
	for _, pc := range c.order {
		in := &c.f.Code[pc]
		s, _ := in.Op.Shape()
		switch in.Op {
		case FlowMove, FlowShapeSingle, FlowShapeCapture, FlowScopeValue, FlowAttachFrame:
			if d := in.Dst[0]; d >= 0 {
				parent[find(d)] = find(in.Args[0])
			}
		}
		if in.makes() || in.Op == FlowAttachFrame {
			for i, d := range in.Dst {
				if d >= 0 && s.DstTypes[i] == FlowTNode {
					roots = append(roots, d)
				}
			}
		}
		if c.end.attach && (in.Op == FlowReturn || in.Op == FlowReturnOk) {
			roots = append(roots, in.Args[0])
		}
	}
	made := make([]bool, c.f.Regs)
	for _, r := range roots {
		made[find(r)] = true
	}
	c.matters, c.group = make([]bool, c.f.Regs), make([]int, c.f.Regs)
	for r := range c.matters {
		c.matters[r] = made[find(r)]
	}
}

// makes reports whether the instruction can make a node.
func (in *FlowInstr) makes() bool {
	switch in.Op {
	case FlowNewSeq, FlowNewTerminal, FlowNewList, FlowNewErrorNode, FlowMatchClassNode, FlowMatchLitNode,
		FlowNewMissingNode, FlowShapeSingle, FlowShapeCapture, FlowScopeValue:
		return true
	}
	return false
}

// findLive sets live. It walks back from each reader of a register to the instructions that write it.
func (c *markCheck) findLive() {
	readers := make([][]int, c.f.Regs)
	type edge struct {
		from   int
		target bool // from continues here as at its target
	}
	preds := make([][]edge, len(c.f.Code))
	for _, pc := range c.order {
		for _, a := range c.f.Code[pc].Args {
			readers[a] = append(readers[a], pc)
		}
		next, target := c.succ(pc)
		if next >= 0 {
			preds[next] = append(preds[next], edge{from: pc})
		}
		if target >= 0 {
			preds[target] = append(preds[target], edge{from: pc, target: true})
		}
	}
	var work []int
	for r := range c.matters {
		if !c.matters[r] {
			continue
		}
		enter := func(pc int) {
			if l := c.live[pc]; len(l) == 0 || l[len(l)-1] != r {
				c.live[pc] = append(l, r)
				work = append(work, pc)
			}
		}
		for _, pc := range readers[r] {
			enter(pc)
		}
		for len(work) > 0 {
			pc := work[len(work)-1]
			work = work[:len(work)-1]
			for _, e := range preds[pc] {
				in := &c.f.Code[e.from]
				dst := in.Dst
				if e.target {
					dst = dst[:min(in.Op.TargetWrites(), len(dst))]
				}
				if !slices.Contains(dst, r) {
					enter(e.from)
				}
			}
		}
	}
}

// run visits the instructions until no state changes.
func (c *markCheck) run() error {
	c.in[0] = []liveNode{} // no register is read before it is written, so none is live there
	queued := make([]bool, len(c.order))
	queued[0] = true
	// Every queued instruction is at i or after it in the order.
	for i := 0; i < len(c.order); {
		if !queued[i] {
			i++
			continue
		}
		queued[i] = false
		c.visits++
		pc := c.order[i]
		ins := &c.f.Code[pc]
		c.marks = c.marks[:0]
		for j, r := range c.live[pc] {
			if v := c.in[pc][j]; v.first == j {
				c.group[r] = c.add(v.marks)
			} else {
				c.group[r] = c.group[c.live[pc][v.first]]
			}
		}
		made, err := c.visit(ins)
		if err != nil {
			return fmt.Errorf("%v at %d: %w", ins.Op, pc, err)
		}
		next, target := c.succ(pc)
		writes := 0
		if target >= 0 {
			writes = min(ins.Op.TargetWrites(), len(ins.Dst))
			c.write(ins, 0, writes, made)
			if c.enter(target) {
				queued[c.rank[target]] = true
				i = min(i, c.rank[target])
			}
		}
		if next >= 0 {
			c.write(ins, writes, len(ins.Dst), made)
			if c.enter(next) {
				queued[c.rank[next]] = true
				i = min(i, c.rank[next])
			}
		}
	}
	return nil
}

// add adds a group with the marks v.
func (c *markCheck) add(v nodeMark) int {
	c.marks = append(c.marks, v)
	return len(c.marks) - 1
}

// write sets the groups of the destinations [from, to) of the instruction in: the node of an instruction
// is its one destination of the type node, or the value moved, and made is its group, or -1 for none.
func (c *markCheck) write(in *FlowInstr, from, to, made int) {
	s, _ := in.Op.Shape()
	for i := from; i < to; i++ {
		d := in.Dst[i]
		switch {
		case d < 0 || !c.matters[d]:
		case made >= 0 && (s.Poly || s.DstTypes[i] == FlowTNode):
			c.group[d] = made
		default:
			c.group[d] = c.add(0)
		}
	}
}

// enter joins the current state into the one at the entry of the instruction to, and reports whether that
// changed. Registers that can hold one node in either state can hold one node in both.
func (c *markCheck) enter(to int) bool {
	live := c.live[to]
	c.nodes += len(live)
	c.first = c.first[:0]
	for range c.marks {
		c.first = append(c.first, -1)
	}
	c.out = c.out[:0]
	for i, r := range live {
		g := c.group[r]
		if c.first[g] < 0 {
			c.first[g] = i
		}
		c.out = append(c.out, liveNode{first: c.first[g], marks: c.marks[g]})
	}
	in, out := c.in[to], c.out
	if in == nil {
		c.in[to] = append([]liveNode{}, out...)
		return true
	}
	if slices.Equal(in, out) {
		return false
	}
	// The positions form a forest, in which each leads to an earlier one of its group or to itself.
	find := func(i int) int {
		for out[i].first != i {
			i = out[i].first
		}
		return i
	}
	for i := range in {
		a, b := find(i), find(in[i].first)
		out[max(a, b)].first = min(a, b)
	}
	for i := range out {
		first := find(i)
		out[i].first = first
		out[first].marks |= out[i].marks | in[i].marks
	}
	changed := false
	for i := range out {
		out[i].marks = out[out[i].first].marks
		if out[i] != in[i] {
			in[i], changed = out[i], true
		}
	}
	return changed
}

// marksOf returns what the node in the register r can be.
func (c *markCheck) marksOf(r int) nodeMark {
	if !c.matters[r] {
		return markHeld
	}
	return c.marks[c.group[r]]
}

// store checks that the node in the register r can be stored. It takes no captures from then on.
func (c *markCheck) store(r int) error {
	if !c.matters[r] {
		return nil
	}
	v := &c.marks[c.group[r]]
	if *v&markOwn != 0 {
		return errMarkStored
	}
	if *v&markTuple != 0 {
		*v = *v&^markTuple | markMade
	}
	return nil
}

// visit checks the instruction in and changes the marks of the nodes that it reads. It returns the group
// of the node that the instruction writes, or -1 if it writes none.
func (c *markCheck) visit(in *FlowInstr) (int, error) {
	made := func(own bool, plain nodeMark) (int, error) {
		if own {
			return c.add(markOwn), nil
		}
		return c.add(plain), nil
	}
	s, _ := in.Op.Shape()
	switch in.Op {
	case FlowMove:
		if !c.matters[in.Args[0]] {
			return -1, nil
		}
		return c.group[in.Args[0]], nil
	case FlowNewSeq:
		return made(in.Imm.(bool), markTuple)
	case FlowNewTerminal, FlowNewList, FlowNewErrorNode:
		return made(in.Imm.(bool), markMade)
	case FlowMatchClassNode:
		return made(in.Imm.(FlowClassNodeOf).Own, markMade)
	case FlowMatchLitNode:
		return made(in.Imm.(FlowLitNodeOf).Own, markMade)
	case FlowNewMissingNode:
		return made(in.Imm.(FlowInsertionOf).Own, markMade)
	case FlowInsertMissing:
		if in.Imm.(FlowInsertionOf).Own {
			return -1, errors.New("the insertion makes no node to mark own")
		}
		return -1, nil
	case FlowShapeSingle, FlowShapeCapture:
		sh := in.Imm.(FlowShapeOf)
		if sh.Mode == 0 {
			if in.Op == FlowShapeCapture {
				return made(sh.Own, markTuple) // the unit node of the range
			}
			return -1, nil
		}
		return c.shape(sh, in.Args[0], sh.Mode == 2)
	case FlowScopeValue:
		sh := in.Imm.(FlowShapeOf)
		return c.shape(sh, in.Args[0], sh.Tuple)
	case FlowAttachFrame:
		v := c.marksOf(in.Args[0])
		if v&^markTuple != 0 {
			return -1, errMarkCaptures
		}
		if v == 0 {
			return c.add(markTuple), nil // the captures of a null value are the fields of a new tuple
		}
		return c.group[in.Args[0]], nil
	case FlowUnfresh:
		if r := in.Args[0]; c.marksOf(r)&markOwn != 0 {
			v := &c.marks[c.group[r]]
			*v = *v&^markOwn | markHeld
		}
		return -1, nil
	case FlowReturn, FlowReturnOk:
		return -1, c.returns(in.Args[0])
	}
	if s.Poly {
		return -1, nil // a constant, or a comparison, which stores nothing
	}
	for i, t := range s.ArgTypes {
		if t == FlowTNode {
			if err := c.store(in.Args[i]); err != nil {
				return -1, err
			}
		}
	}
	return c.add(markHeld), nil
}

// shape returns the group of the value that sh makes of the value of the register r: its tuple if tuple,
// and else its one element.
func (c *markCheck) shape(sh FlowShapeOf, r int, tuple bool) (int, error) {
	if tuple && sh.Elems && !sh.Shared || !tuple && !sh.Elems {
		if !c.matters[r] {
			return c.add(markHeld), nil
		}
		return c.group[r], nil // the value itself
	}
	if err := c.store(r); err != nil {
		return -1, err
	}
	switch {
	case !tuple:
		return c.add(markHeld), nil
	case sh.Own:
		return c.add(markOwn), nil
	}
	return c.add(markTuple), nil
}

// returns checks the value of the register r, which the body returns, against its end.
func (c *markCheck) returns(r int) error {
	v := c.marksOf(r)
	if c.end.shape != nil {
		g, err := c.shape(*c.end.shape, r, c.end.attach || c.end.shape.Tuple)
		if err != nil {
			return err
		}
		v = c.marks[g]
	}
	switch {
	case c.end.own && v&(markTuple|markMade) != 0:
		return errMarkMissing
	case !c.end.own && v&markOwn != 0:
		return errMarkStored
	case c.end.attach && v&^markTuple != 0:
		return errMarkCaptures
	}
	return nil
}
