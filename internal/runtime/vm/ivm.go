package vm

import (
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// NewIterative prepares a module for execution with the iterative model, in the family f; action expressions
// are the programs of its action expressions (LoadActions).
func NewIterative(m *bytecode.Module, actionExprs []*state.ActionProgram, f state.Family) *Program {
	return buildVMProgram(m, actionExprs, f, iterateBody)
}

// iterateBody runs a rule body with the iterative model: calls push frames instead of recursing.
func iterateBody(vm *Program, r *state.Rule) func(p *state.Parser, min int) (*value.Node, bool) {
	return func(p *state.Parser, min int) (*value.Node, bool) {
		mc := ivmMachineOf(p)
		mc.flows, mc.streams = vm.flows, vm.streams
		res := mc.iterate(vm, mc.ruleBodyFrame(r, min))
		return res.v, res.ok
	}
}

// The iterative-model VM. It runs rule calls, left-recursion growth, Operators Rule expression loops, and
// longest matching as state machines pushed on the VM stack (a slice of iframe) instead of using
// host recursion. Each state machine calls the shared runtime used by the recursive model (the
// CallBegin family, OperatorsRuleBuild, and so on) in the same order, so the results match the recursive
// model. Action and predicate expressions are evaluated with host calls, because their depth is
// determined by the grammar (not by the input).

// ivmMachine is the state of the iterative-model VM for one parse: the VM state it runs Flow bodies
// with, the stack of the runs of its Flow bodies, the pool of its other frames and the result of the
// last longest match. It is the driver state
// of the VM (Machine.driver): the parser's backend state is the embedded Machine, whose
// driver points back here.
type ivmMachine struct {
	Machine
	pool    framePool                  // frames of the iterative-model VM
	runs    runStack                   // the runs of Flow bodies on the VM stack
	attempt state.OperatorsRuleAttempt // result of the longestFrame that just finished
	flows   []*xflow                   // the Flow bodies of the program (Program.flows)
	streams []*xflow                   // the stream bodies of the program (Program.streams)
}

// ivmMachineOf returns the iterative-model VM state of the parse that p runs, making it on first
// use.
func ivmMachineOf(p *state.Parser) *ivmMachine {
	if mc, ok := p.Backend.(*Machine); ok {
		if im, ok := mc.driver.(*ivmMachine); ok {
			return im
		}
	}
	return newIVMMachine(p)
}

// newIVMMachine makes the iterative-model VM state of the parse that p runs. It takes over the
// register files of the VM state that p has, which a Document may have kept. The first rule body of
// a parse makes it, before any body holds the VM state that it replaces.
func newIVMMachine(p *state.Parser) *ivmMachine {
	im := &ivmMachine{}
	if mc, ok := p.Backend.(*Machine); ok {
		im.Machine = *mc
	}
	im.p, im.driver = p, im
	p.Backend = &im.Machine
	return im
}

func (im *ivmMachine) reset() {
	im.pool, im.runs, im.attempt = framePool{}, runStack{}, state.OperatorsRuleAttempt{}
}

// clearInactive clears the runs above those in use, which may still refer to the registers of
// finished calls (Machine.ClearInactive).
func (im *ivmMachine) clearInactive() { im.runs.clearInactive() }

// iresult is the result of running a child.
type iresult struct {
	v  *value.Node
	ok bool
}

// iframe is an element of the VM stack. next receives the child's result res (empty on the first
// call) and either returns the next child to run, or sets done and returns its own result.
//
// The nil iframe stands for the run of a Flow body, the innermost of ivmMachine.runs: runs nest as
// the elements of the VM stack do, so the innermost nil element of the stack is the innermost run.
type iframe interface {
	next(mc *ivmMachine, vm *Program, res iresult) (child iframe, out iresult, done bool)
}

// iterate puts root at the bottom of the stack and runs until it finishes.
func (mc *ivmMachine) iterate(vm *Program, root iframe) iresult {
	stack := []iframe{root}
	var res iresult
	for {
		var child iframe
		var out iresult
		var done bool
		top := stack[len(stack)-1]
		if top == nil {
			child, out, done = mc.nextRun(vm, res)
		} else {
			child, out, done = top.next(mc, vm, res)
		}
		if !done {
			stack = append(stack, child)
			res = iresult{}
			continue
		}
		if top == nil {
			mc.popRun()
		} else {
			mc.releaseFrame(top)
		}
		stack = stack[:len(stack)-1]
		if len(stack) == 0 {
			return out
		}
		res = out
	}
}

// ruleCallFrame returns the frame that runs the call of the rule of ID rule at the binding level
// min that a CALL of a Flow body makes.
func (mc *ivmMachine) ruleCallFrame(vm *Program, rule, min int) iframe {
	p := mc.p
	r := vm.rules[rule]
	if vm.direct[rule] {
		p.Spend() // the unit of the call (CallPlain)
		return mc.plainCallFrame(r, min)
	}
	if vm.step[rule] && min == 0 && p.Missing == nil {
		// A step call (state.Parser.StepCall): the call of a rule that is neither memoized nor a
		// leader, without the tests of the call protocol.
		if len(r.Scope.Names) == 0 {
			p.CallCharge(r)
			return mc.plainCallFrame(r, min)
		}
		return mc.callFrame(r, min, false)
	}
	if p.Tr != nil {
		return &traceFrame{r: r, min: min}
	}
	// What callChild does, written out on this hot path
	if !p.MemoAll && (!p.Memoizes(r) || p.FirstCall(r)) || p.MemoAll && p.DirectCallDoc(r) {
		if len(r.Scope.Names) == 0 {
			p.CallCharge(r)
			return mc.plainCallFrame(r, min)
		}
		return mc.callFrame(r, min, false)
	}
	return mc.callFrame(r, min, true)
}

// callChild returns the frame that runs a call of r (the same steps as call).
func (mc *ivmMachine) callChild(r *state.Rule, min int) iframe {
	p := mc.p
	if !p.MemoAll && (!p.Memoizes(r) || p.FirstCall(r)) || p.MemoAll && p.DirectCallDoc(r) {
		if len(r.Scope.Names) == 0 {
			p.CallCharge(r)
			return mc.plainCallFrame(r, min)
		}
		return mc.callFrame(r, min, false)
	}
	return mc.callFrame(r, min, true)
}

// plainCallFrame starts an unmemoized call of a rule without captures (the start of InvokePlain)
// and returns the frame that runs its body: nil for the run of its Flow body, which it puts on the
// stack of runs.
func (mc *ivmMachine) plainCallFrame(r *state.Rule, min int) iframe {
	p := mc.p
	if f := mc.ruleFlow(r); f != nil {
		ff := mc.pushRun(r, f)
		ff.call = true
		ff.plain.begin(p, r)
		return nil
	}
	f := reuse(&p.MemKept, &mc.pool.operatorsRuleCalls)
	*f = operatorsRuleCallFrame{r: r, min: min}
	f.plain.begin(p, r)
	return f
}

// ruleBodyFrame returns the frame that runs the body of r: nil for the run of its Flow body, which
// it puts on the stack of runs, if it has one, otherwise the frame of the expression of its
// Operators Rule.
func (mc *ivmMachine) ruleBodyFrame(r *state.Rule, min int) iframe {
	if f := mc.ruleFlow(r); f != nil {
		mc.pushRun(r, f)
		return nil
	}
	return mc.operatorsRuleEntryFrame(r, min)
}

// operatorsRuleCallFrame runs a plain call of a rule whose body is the expression of its Operators
// Rule: the steps of the call (InvokePlain) around the frame of the expression.
type operatorsRuleCallFrame struct {
	r       *state.Rule
	min     int
	started bool
	plain   plainCall // the state saved by the call
}

func (f *operatorsRuleCallFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	if !f.started {
		f.started = true
		return mc.operatorsRuleEntryFrame(f.r, f.min), iresult{}, false
	}
	return nil, iresult{v: f.plain.end(mc.p, f.r, res.v, res.ok), ok: res.ok}, true
}

// ruleFlow returns the Flow body that a call of r runs, as Program.ruleFlow does.
func (mc *ivmMachine) ruleFlow(r *state.Rule) *xflow {
	if f := mc.streams[r.ID]; f != nil && mc.p.StreamsIn(r.ID, r.Rec) {
		return f
	}
	return mc.flows[r.ID]
}

// pushRun puts a run of the Flow body xf of r on the stack of runs and returns it; the caller puts
// its nil element on the VM stack. Its registers are pushed on the register files of the machine
// when it first runs (nextRun), as the recursive model pushes them, and released, on top of the
// banks, when it is popped (popRun): the runs nest as the calls of the recursive model do. The
// memory count holds the registers as it does for the recursive model.
func (mc *ivmMachine) pushRun(r *state.Rule, xf *xflow) *flowFrame {
	f := mc.runs.push(&mc.p.MemKept)
	f.r, f.run.xf, f.run.pc, f.started, f.call = r, xf, 0, false, false
	return f
}

// popRun pops the innermost run, which has finished, and releases its registers. The run keeps the
// rule, the body, its register files and the state saved by a plain call until a run reuses its
// slot or a stream clears it (runStack.clearInactive); the registers themselves, which may hold
// values of the parse, are in the banks, and the result is not kept.
func (mc *ivmMachine) popRun() {
	mc.regs.release(mc.runs.last().run.xf)
	mc.runs.pop()
}

// flowFrame is a run of the Flow body of a rule, or of a line or skip of an Operators Rule, on the
// stack of runs (ivmMachine.runs). A CALL of the body suspends it: the run returns the frame of the
// call, and resumes the body with the call's result.
type flowFrame struct {
	r       *state.Rule
	run     flowRun
	started bool      // the registers are pushed
	call    bool      // a plain call of r: run the end of InvokePlain (plain) when the body finishes
	plain   plainCall // call: the state saved by the call
}

// nextRun runs the innermost run of a Flow body (the nil iframe) as iframe.next runs a frame.
func (mc *ivmMachine) nextRun(vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	f := mc.runs.last()
	if f.started {
		f.run.resume(res.v, res.ok)
	} else {
		f.started = true
		mc.regs.push(&f.run, f.run.xf)
	}
	for vm.runFlow(p, &f.run) {
		x := f.run.call()
		if x.flag && vm.inlined {
			// The left call of a step rule, answered in place where the growth in progress allows
			// (state.Parser.LeftAnswerDirect).
			if v, ok, answered := p.LeftAnswerDirect(vm.rules[x.x[0]]); answered {
				f.run.resume(v, ok)
				continue
			}
		}
		return mc.ruleCallFrame(vm, int(x.x[0]), int(x.x[1])), iresult{}, false
	}
	v, ok := f.run.res, f.run.ok
	f.run.res = nil
	if f.call {
		v = f.plain.end(p, f.r, v, ok)
	}
	return nil, iresult{v: v, ok: ok}, true
}

// runStack is the stack of the runs of Flow bodies of the iterative model: a list of chunks that
// never move, so that a run stays where it is while the primitives that its body calls run nested
// iterations, which push runs of their own. The first chunk holds minRunChunk runs, and each next one
// twice the runs of the one below, up to maxRunChunk.
type runStack struct {
	chunks [][]flowFrame
	c      []flowFrame // the chunk in use, chunks[cur]
	cur    int         // the chunk in use
	top    int         // the first free run of the chunk in use
}

// The least and the most runs of a chunk of a runStack.
const (
	minRunChunk = 8
	maxRunChunk = 128
)

// push returns a free run above the runs in use, holding what the last run there held. A new chunk
// is counted in the memory counter mem, with two slots of the VM stack for each run, which bound the
// capacity of that stack as reuse bounds it for the other frames.
func (s *runStack) push(mem *uint64) *flowFrame {
	if s.top == len(s.c) {
		s.next(mem)
	}
	s.top++
	return &s.c[s.top-1]
}

// next moves to the chunk above the chunk in use, if there is one, making it if needed.
//
//go:noinline
func (s *runStack) next(mem *uint64) {
	if len(s.chunks) > 0 {
		s.cur++
	}
	if s.cur == len(s.chunks) {
		n := minRunChunk
		if s.cur > 0 {
			n = min(2*len(s.chunks[s.cur-1]), maxRunChunk)
		}
		s.chunks = append(s.chunks, make([]flowFrame, n))
		*mem += uint64(n) * (uint64(unsafe.Sizeof(flowFrame{})) + 2*uint64(unsafe.Sizeof(iframe(nil))))
	}
	s.c, s.top = s.chunks[s.cur], 0
}

// last returns the innermost run.
func (s *runStack) last() *flowFrame { return &s.c[s.top-1] }

// pop pops the innermost run.
func (s *runStack) pop() {
	if s.top--; s.top == 0 && s.cur > 0 {
		s.cur--
		s.c = s.chunks[s.cur]
		s.top = len(s.c)
	}
}

// clearInactive clears the runs above those in use. It keeps their chunks, which the memory count
// holds for the rest of the parse.
func (s *runStack) clearInactive() {
	if len(s.chunks) == 0 {
		return
	}
	clear(s.c[s.top:])
	for _, c := range s.chunks[s.cur+1:] {
		clear(c)
	}
}

// lineFrame puts the run of the line or skip of an Operators Rule whose Flow body is the entry i of
// Program.lines on the VM stack, and returns its nil element.
func (mc *ivmMachine) lineFrame(vm *Program, i int) iframe {
	mc.pushRun(nil, vm.lines[i])
	return nil
}

// Frames are reused after being popped, so pushing a frame does not allocate in steady state.
type framePool struct {
	calls              []*callFrame
	skips              []*skipFrame
	longests           []*longestFrame
	nuds               []*nudFrame
	operatorsRules     []*operatorsRuleFrame
	operatorsRuleCalls []*operatorsRuleCallFrame
}

// reuse pops a frame from a free list, or allocates one. A new frame is charged to the memory
// counter mem with two slots of the iterative stack, which bounds the stack's capacity: every
// frame on the stack is distinct, and appending at most doubles the capacity it needs.
func reuse[T any](mem *uint64, list *[]*T) *T {
	if n := len(*list); n > 0 {
		f := (*list)[n-1]
		*list = (*list)[:n-1]
		return f
	}
	*mem += uint64(unsafe.Sizeof(*new(T))) + 2*uint64(unsafe.Sizeof(iframe(nil)))
	return new(T)
}

func (mc *ivmMachine) skipFrame(pr *state.OperatorsRule) *skipFrame {
	f := reuse(&mc.p.MemKept, &mc.pool.skips)
	*f = skipFrame{pr: pr}
	return f
}

func (mc *ivmMachine) longestFrame(ops []*state.OperatorsRuleOp) *longestFrame {
	f := reuse(&mc.p.MemKept, &mc.pool.longests)
	*f = longestFrame{}
	mc.p.LongestBegin(&f.st, ops)
	return f
}

func (mc *ivmMachine) nudFrame(r *state.Rule) *nudFrame {
	f := reuse(&mc.p.MemKept, &mc.pool.nuds)
	*f = nudFrame{r: r}
	return f
}

// operatorsRuleFrame returns the frame of a level of the running activation of the Operators Rule of r
// (operatorsLevel): the right operand of an infix operator or the operand of a prefix operator.
func (mc *ivmMachine) operatorsRuleFrame(r *state.Rule, min int) *operatorsRuleFrame {
	p := mc.p
	p.Enter()
	f := reuse(&mc.p.MemKept, &mc.pool.operatorsRules)
	*f = operatorsRuleFrame{r: r, st: state.ExprState{Min: min}}
	return f
}

// operatorsRuleEntryFrame returns the frame of the expression of the body of r, an activation of its
// own (operatorsParse): it begins with an empty carry, and its release gives the carry of the caller back.
func (mc *ivmMachine) operatorsRuleEntryFrame(r *state.Rule, min int) *operatorsRuleFrame {
	outer := mc.p.ActivationBegin()
	f := mc.operatorsRuleFrame(r, min)
	f.entry, f.outer = true, outer
	return f
}

// callFrame returns the frame of a call of r, memoized or not (the caller has decided, calling
// firstCall once).
func (mc *ivmMachine) callFrame(r *state.Rule, min int, memoized bool) *callFrame {
	var f *callFrame
	if n := len(mc.pool.calls); n > 0 {
		f = mc.pool.calls[n-1]
		mc.pool.calls = mc.pool.calls[:n-1]
	} else {
		f = &callFrame{}
		mc.p.MemKept += uint64(unsafe.Sizeof(callFrame{})) + 2*uint64(unsafe.Sizeof(iframe(nil)))
	}
	*f = callFrame{r: r, min: min, memoized: memoized}
	return f
}

// releaseFrame makes a finished frame available for reuse.
func (mc *ivmMachine) releaseFrame(f iframe) {
	switch f := f.(type) {
	case *callFrame:
		f.g = state.GrowState{}
		mc.pool.calls = append(mc.pool.calls, f)
	case *skipFrame:
		mc.pool.skips = append(mc.pool.skips, f)
	case *longestFrame:
		mc.pool.longests = append(mc.pool.longests, f)
	case *nudFrame:
		mc.pool.nuds = append(mc.pool.nuds, f)
	case *operatorsRuleFrame:
		mc.p.Depth--
		if f.entry {
			mc.p.ActivationEnd(f.outer)
		}
		mc.pool.operatorsRules = append(mc.pool.operatorsRules, f)
	case *operatorsRuleCallFrame:
		mc.pool.operatorsRuleCalls = append(mc.pool.operatorsRuleCalls, f)
	}
}

// callFrame is a rule call (same steps as parser.call).
type callFrame struct {
	r     *state.Rule
	min   int
	state int
	// memoized is set for a memoized call (CallBegin and CallEnd); otherwise the call is not
	// memoized (unmemoized calls of rules without captures use plainCallFrame instead).
	memoized            bool
	st                  state.CallState
	g                   state.GrowState
	inv                 state.InvokeState
	start, rec, missing int // unmemoized calls: state to restore on failure
}

const (
	cBegin = iota
	cInvoked
)

func (f *callFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	r := f.r
	switch f.state {
	case cBegin:
		p.CallCharge(r) // the charge of Parser.Call
		if !f.memoized {
			f.start, f.rec, f.missing = p.Pos, len(p.Recovered), p.MissingLen
			return f.invoke(mc), iresult{}, false
		}
		var v *value.Node
		var ok, hit bool
		if p.MemoAll {
			v, ok, hit = p.CallBeginDoc(r, f.min, &f.st)
		} else {
			v, ok, hit = p.CallBegin(r, f.min, &f.st)
		}
		if hit {
			return nil, iresult{v: v, ok: ok}, true
		}
		if r.Leader {
			f.g = p.GrowBegin(p.GrowKey(r, f.min), r)
			if !p.GrowNextVM(&f.g) {
				v, ok = p.GrowEndVM(r, &f.g)
				if p.MemoAll {
					v, ok = p.CallEndDoc(r, &f.st, v, ok)
				} else {
					v, ok = p.CallEnd(r, &f.st, v, ok)
				}
				return nil, iresult{v: v, ok: ok}, true
			}
		}
		return f.invoke(mc), iresult{}, false
	default: // cInvoked
		v, ok := p.InvokeEnd(r, &f.inv, res.v, res.ok)
		if !f.memoized {
			if !ok {
				p.Pos = f.start
				p.Recovered = p.Recovered[:f.rec]
				p.ResetMissing(f.missing)
			}
			return nil, iresult{v: v, ok: ok}, true
		}
		if r.Leader {
			p.GrowStepVM(&f.g, v, ok)
			if p.GrowNextVM(&f.g) {
				return f.invoke(mc), iresult{}, false
			}
			v, ok = p.GrowEndVM(r, &f.g)
		}
		if p.MemoAll {
			v, ok = p.CallEndDoc(r, &f.st, v, ok)
		} else {
			v, ok = p.CallEnd(r, &f.st, v, ok)
		}
		return nil, iresult{v: v, ok: ok}, true
	}
}

// invoke starts evaluating the body (same steps as parser.invoke).
func (f *callFrame) invoke(mc *ivmMachine) iframe {
	p := mc.p
	f.state = cInvoked
	f.inv = p.InvokeBegin(f.r)
	return mc.ruleBodyFrame(f.r, f.min)
}

// skipFrame is the skip of an Operators Rule expression, between the split form's TriviaBegin and
// TriviaEnd.
type skipFrame struct {
	pr      *state.OperatorsRule
	m       state.Mark
	started bool
}

func (f *skipFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	if f.pr.SkipEntry < 0 {
		return nil, iresult{ok: true}, true
	}
	if !f.started {
		f.started = true
		f.m = p.TriviaBegin()
		return mc.lineFrame(vm, f.pr.SkipEntry), iresult{}, false
	}
	p.TriviaEnd(f.m, res.ok)
	return nil, iresult{ok: true}, true
}

// longestFrame is the longest match over operator parts: it runs the line of each operator between
// the steps of the split form.
type longestFrame struct {
	st      state.LongestState
	started bool
}

func (f *longestFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	var l *state.OperatorsRuleLine
	var more bool
	if f.started {
		l, more = p.LongestStep(&f.st, res.v, res.ok)
	} else {
		f.started = true
		l, more = p.LongestNext(&f.st)
	}
	if !more {
		mc.attempt = f.st.Best // passed through the parser to keep iresult small
		return nil, iresult{}, true
	}
	return mc.lineFrame(vm, l.Entry), iresult{}, false
}

// nudFrame is the beginning of an expression, between the steps of the split form.
type nudFrame struct {
	r     *state.Rule
	state int
	st    state.NudState
}

const (
	nBegin = iota
	nSkipped
	nPrefix
	nRHS
	nOperand
	nOperandDone
)

func (f *nudFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	pr := f.r.OperatorsRule
	for {
		switch f.state {
		case nBegin:
			f.state = nSkipped
			if pr.SkipEntry >= 0 {
				return mc.skipFrame(pr), iresult{}, false
			}
		case nSkipped:
			p.NudBegin(&f.st)
			f.state = nPrefix
			return mc.longestFrame(pr.Prefix), iresult{}, false
		case nPrefix:
			f.st.A = mc.attempt
			level, ok := p.NudPrefix(f.r, &f.st)
			if !ok {
				return nil, iresult{}, true
			}
			if f.st.A.Op == nil {
				f.state = nOperand
				continue
			}
			f.state = nRHS
			return mc.operatorsRuleFrame(f.r, level), iresult{}, false
		case nRHS:
			v, ok, done := p.NudRhs(f.r, &f.st, res.v, res.ok)
			if done {
				return nil, iresult{v: v, ok: ok}, true
			}
			f.state = nOperand
		case nOperand:
			l, more := p.NudNext(f.r, &f.st)
			if !more {
				return nil, iresult{}, true
			}
			f.state = nOperandDone
			return mc.lineFrame(vm, l.Entry), iresult{}, false
		case nOperandDone:
			v, ok, done := p.NudOperand(f.r, &f.st, res.v, res.ok)
			if done {
				return nil, iresult{v: v, ok: ok}, true
			}
			f.state = nOperand
		}
	}
}

// operatorsRuleFrame parses an expression, absorbing only operators that bind tighter than binding level
// min, between the steps of the split form.
type operatorsRuleFrame struct {
	r     *state.Rule
	state int
	st    state.ExprState
	// took reports that the iteration of the loop took its match from the carry (ExprLoop).
	took bool
	// entry reports that the frame is an activation of its own, which gives the carry outer of its
	// caller back when it is released.
	entry bool
	outer state.OperatorsRuleCarry
}

const (
	pBegin = iota
	pNud
	pLoop
	pSkipped
	pLed
	pRHS
)

func (f *operatorsRuleFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	pr := f.r.OperatorsRule
	for {
		switch f.state {
		case pBegin:
			p.ExprBegin(&f.st)
			f.state = pNud
			return mc.nudFrame(f.r), iresult{}, false
		case pNud:
			if done, ok := p.ExprStart(f.r, &f.st, res.v, res.ok); done {
				return nil, f.result(ok), true
			}
			f.state = pLoop
		case pLoop:
			f.took = p.ExprLoop(&f.st)
			if f.took {
				f.state = pLed
				continue
			}
			f.state = pSkipped
			if pr.SkipEntry >= 0 {
				return mc.skipFrame(pr), iresult{}, false
			}
		case pSkipped:
			f.state = pLed
			return mc.longestFrame(pr.Led), iresult{}, false
		case pLed:
			if !f.took {
				f.st.A = mc.attempt
			}
			done, ok, rmin := p.ExprLed(f.r, &f.st, f.took)
			if done {
				return nil, f.result(ok), true
			}
			if rmin < 0 {
				f.state = pLoop
				continue
			}
			f.state = pRHS
			return mc.operatorsRuleFrame(f.r, rmin), iresult{}, false
		case pRHS:
			done, ok := p.ExprRhs(f.r, &f.st, res.v, res.ok)
			if done {
				return nil, f.result(ok), true
			}
			f.state = pLoop
		}
	}
}

// result is the result of the expression when a step ended it with success ok.
func (f *operatorsRuleFrame) result(ok bool) iresult {
	if !ok {
		return iresult{}
	}
	return iresult{v: f.st.Lhs, ok: true}
}

// traceFrame is a traced rule call in the iterative-model VM: it reports the call, runs the frame
// that ruleCallFrame would have pushed for it, and reports the result.
type traceFrame struct {
	r       *state.Rule
	min     int
	started bool
}

func (f *traceFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	if !f.started {
		f.started = true
		p.TraceEnter(f.r, f.min)
		return mc.callChild(f.r, f.min), iresult{}, false
	}
	p.TraceExit(res.v, res.ok)
	return nil, res, true
}
