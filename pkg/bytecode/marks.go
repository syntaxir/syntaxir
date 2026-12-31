package bytecode

import (
	"errors"
	"fmt"
	"math/bits"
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
	// markAny is every mark: a node of which nothing is known, which nothing takes.
	markAny = markHeld | markOwn | markTuple | markMade
)

// maxMarkChanges is how often paths that jump back may change the state at the entry of an instruction
// before the check gives up on what it says of its registers (markCheck.widen). It bounds the work on a
// body whose loops move nodes between registers. No path that jumps back changes a state in a compiled
// body: the element of a repetition sets only registers that nothing reads before the next element sets
// them again, and reaches the later instructions through the list of the repetition.
const maxMarkChanges = 8

// markEnd is what takes the value that a Flow body returns.
type markEnd struct {
	// shape makes the value of the rule or line from the returned one, or nil if nothing shapes it.
	shape *FlowShapeOf
	// own reports that the end names the shaped value: a rule or an operand line without an action.
	own bool
	// attach reports that the shaped value takes captures: an operator line.
	attach bool
}

// ruleEnd returns the end of the bodies of the rule r.
func ruleEnd(r *RuleInfo) markEnd { return markEnd{shape: r.Value, own: r.Value != nil} }

// lineEnd returns the end of the body of the line l of an Operators Rule. An operator takes the captures
// of its line if it is the tuple of the line's elements.
func lineEnd(l *LineInfo, operand bool) markEnd {
	switch {
	case operand && l.Action < 0:
		return markEnd{shape: &l.Shape, own: true}
	case !operand && l.Shape.Mode == 2 && len(l.Scope) > 0:
		return markEnd{shape: &l.Shape, attach: true}
	}
	return markEnd{}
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

// markCheck is the analysis of checkMarks. It follows nodes, not registers, with two relations between
// the registers at the entry of an instruction. Registers of one group hold the same node on every path,
// so an instruction that clears the mark of the node through one of them clears it for the group.
// Registers of one class, which has one or more groups, hold the same node on some path, so an
// instruction that stores the node through one of them stores it for the class. Each group has a set of
// marks.
//
// The state holds only the registers that matter, and at an instruction only those that a later
// instruction reads. The check visits the instructions in reverse postorder, so an instruction outside a
// loop is visited once, after every instruction that leads to it, and one in a loop again only when a
// path that jumps back changes a state, which is bounded (maxMarkChanges). The work is then about the sum of the lengths of the live ranges of the
// registers that matter.
type markCheck struct {
	f   *Flow
	end markEnd
	// order lists the reachable instructions in reverse postorder, and rank is the position of each
	// instruction in it, or -1.
	order, rank []int
	// live is a set for each instruction, of words words: the registers that matter and that it or a later
	// instruction reads before they are written. in holds, for each instruction that a path has reached, a
	// node for each of its live registers in increasing order. It is nil before that, and again after the
	// visit of an instruction that is in no loop, which no path reaches any more.
	live  []uint64
	words int
	in    [][]liveNode
	// loop reports the positions of the order that are in a loop: between the target of a path that jumps
	// back and the instruction that it comes from.
	loop []bool
	// changes counts how often a path that jumps back has changed each state in in.
	changes []int
	// matters reports the registers that matter.
	matters []bool
	// The state while an instruction is visited: the group of each register that matters, and the marks
	// and the class of each group. A class is named by one of its groups.
	group []int
	marks []nodeMark
	class []int
	// regs is the scratch of liveAt, free holds states to use again, and first, firstOf, pairs and out are
	// the scratch of enter.
	regs           []int
	free           [][]liveNode
	first, firstOf []int32
	pairs          map[[2]int32]int32
	out            []liveNode
	// visits counts the visits of instructions, and nodes the registers in the states that they passed
	// on: the work of the analysis. widened counts the states that widen gave up on.
	visits, nodes, widened int
}

// liveNode is the node of one register at the entry of an instruction.
type liveNode struct {
	group int32    // the position in the live registers of the first one of the same group
	class int32    // the position of the first one of the same class
	marks nodeMark // the marks of the group
}

func newMarkCheck(f *Flow, end markEnd) *markCheck {
	n := len(f.Code)
	c := &markCheck{f: f, end: end, words: (f.Regs + 63) / 64, in: make([][]liveNode, n),
		changes: make([]int, n), pairs: map[[2]int32]int32{}}
	c.live = make([]uint64, n*c.words)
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
	c.loop = make([]bool, len(c.order))
	first := len(c.order) // the first target of the paths that jump back from i or after it
	for i := len(c.order) - 1; i >= 0; i-- {
		next, target := c.succ(c.order[i])
		for _, to := range [2]int{next, target} {
			if to >= 0 && c.rank[to] <= i {
				first = min(first, c.rank[to])
			}
		}
		c.loop[i] = first <= i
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
	case FlowNewSeq, FlowNewTerminal, FlowNewList, FlowNewErrorNode, FlowResumeList, FlowMatchClassNode, FlowMatchLitNode,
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
			if w := &c.live[pc*c.words+r/64]; *w&(1<<(r%64)) == 0 {
				*w |= 1 << (r % 64)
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

// liveAt returns the live registers of the instruction pc in increasing order, until the next call.
func (c *markCheck) liveAt(pc int) []int {
	c.regs = c.regs[:0]
	for i, w := range c.live[pc*c.words : (pc+1)*c.words] {
		for ; w != 0; w &= w - 1 {
			c.regs = append(c.regs, i*64+bits.TrailingZeros64(w))
		}
	}
	return c.regs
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
		c.marks, c.class = c.marks[:0], c.class[:0]
		live := c.liveAt(pc)
		for j, r := range live {
			v := c.in[pc][j]
			if int(v.group) != j {
				c.group[r] = c.group[live[v.group]]
				continue
			}
			g := c.add(v.marks)
			if int(v.class) != j {
				c.class[g] = c.class[c.group[live[v.class]]]
			}
			c.group[r] = g
		}
		if !c.loop[i] {
			c.free = append(c.free, c.in[pc][:0])
			c.in[pc] = nil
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
			if c.enter(target, c.rank[target] <= i) {
				queued[c.rank[target]] = true
				i = min(i, c.rank[target])
			}
		}
		if next >= 0 {
			c.write(ins, writes, len(ins.Dst), made)
			if c.enter(next, c.rank[next] <= i) {
				queued[c.rank[next]] = true
				i = min(i, c.rank[next])
			}
		}
	}
	return nil
}

// add adds a group with the marks v in a class of its own.
func (c *markCheck) add(v nodeMark) int {
	g := len(c.marks)
	c.marks, c.class = append(c.marks, v), append(c.class, g)
	return g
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
// changed. Two registers stay in one group only if they are in one group in both states, and are in one
// class if they are in one class in either. back reports that the path comes from an instruction that is
// not before to in the order. Only such a path can change a state again and again: every other one brings
// what its instructions have made of the states before it, as often as those change.
func (c *markCheck) enter(to int, back bool) bool {
	live := c.liveAt(to)
	c.nodes += len(live)
	c.first, c.firstOf = c.first[:0], c.firstOf[:0]
	for range c.marks {
		c.first, c.firstOf = append(c.first, -1), append(c.firstOf, -1)
	}
	c.out = c.out[:0]
	for i, r := range live {
		g := c.group[r]
		if c.first[g] < 0 {
			c.first[g] = int32(i)
		}
		k := c.class[g]
		if c.firstOf[k] < 0 {
			c.firstOf[k] = int32(i)
		}
		c.out = append(c.out, liveNode{group: c.first[g], class: c.firstOf[k], marks: c.marks[g]})
	}
	in, out := c.in[to], c.out
	if in == nil {
		state := []liveNode{}
		if n := len(c.free); n > 0 {
			state, c.free = c.free[n-1], c.free[:n-1]
		}
		c.in[to] = append(state, out...)
		return true
	}
	if slices.Equal(in, out) {
		return false
	}
	// The classes form a forest, in which each position leads to an earlier one of its class or to itself.
	find := func(i int32) int32 {
		for out[i].class != i {
			i = out[i].class
		}
		return i
	}
	for i := range in {
		a, b := find(int32(i)), find(in[i].class)
		out[max(a, b)].class = min(a, b)
	}
	clear(c.pairs)
	changed := false
	for i := range out {
		groups := [2]int32{in[i].group, out[i].group}
		group, ok := c.pairs[groups]
		if !ok {
			group = int32(i)
			c.pairs[groups] = group
		}
		out[i] = liveNode{group: group, class: find(int32(i)), marks: in[i].marks | out[i].marks}
		changed = changed || out[i] != in[i]
	}
	if !changed {
		return false
	}
	copy(in, out)
	if back {
		if c.changes[to]++; c.changes[to] == maxMarkChanges {
			c.widen(in)
		}
	}
	return true
}

// widen gives up on the state in: any two of its registers can hold the same node or different ones, and
// each node can be anything. Nothing takes such a node, and no join changes the state again.
func (c *markCheck) widen(in []liveNode) {
	c.widened++
	for i := range in {
		in[i] = liveNode{group: int32(i), class: 0, marks: markAny}
	}
}

// marksOf returns what the node in the register r can be.
func (c *markCheck) marksOf(r int) nodeMark {
	if !c.matters[r] {
		return markHeld
	}
	return c.marks[c.group[r]]
}

// store checks that the node in the register r can be stored. From then on no register that can hold it
// has a tuple that takes captures.
func (c *markCheck) store(r int) error {
	if !c.matters[r] {
		return nil
	}
	g := c.group[r]
	if c.marks[g]&markOwn != 0 {
		return errMarkStored
	}
	for i, v := range c.marks {
		if c.class[i] == c.class[g] && v&markTuple != 0 {
			c.marks[i] = v&^markTuple | markMade
		}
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
	case FlowNewTerminal, FlowNewList, FlowNewErrorNode, FlowResumeList:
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
			// Only the registers of the group hold this node on every path.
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
