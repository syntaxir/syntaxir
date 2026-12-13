package vm

import (
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// NewIterative prepares a module for execution with the iterative model, in the family f; action expressions
// are the programs of its action expressions (LoadActions).
func NewIterative(m *bytecode.Module, actionExprs []*state.ActionProgram, f state.Family) *Program {
	return buildVMProgram(m, actionExprs, f, iterateBody)
}

// iterateBody runs a rule body with the iterative model: calls push frames instead of recursing.
func iterateBody(vm *Program, r *state.Rule) func(p *state.Parser, min int) (*valueimpl.Node, bool) {
	return func(p *state.Parser, min int) (*valueimpl.Node, bool) {
		mc := ivmMachineOf(p)
		mc.flows, mc.streams = vm.flows, vm.streams
		res := mc.iterate(vm, mc.ruleBodyFrame(r, min))
		return res.v, res.ok
	}
}

// iterateLevel runs a level of the running activation of the Operators Rule of r with the iterative
// model: the level frame takes the state of the activation (the carry, the missing-token activation,
// the after-empty flag and the nud bound) from the parser, as operatorsRuleLevel does, and counts the
// level against the nesting limit.
func iterateLevel(vm *Program, r *state.Rule) func(p *state.Parser, min int) (*valueimpl.Node, bool) {
	return func(p *state.Parser, min int) (*valueimpl.Node, bool) {
		mc := ivmMachineOf(p)
		mc.flows, mc.streams = vm.flows, vm.streams
		res := mc.iterate(vm, mc.operatorsRuleFrame(r, min))
		return res.v, res.ok
	}
}

// The iterative-model VM. It runs rule calls, left-recursion growth, Operators Rule expression loops, and
// longest matching as state machines pushed on the VM stack (a slice of iframe) instead of using
// host recursion. Each state machine calls the shared runtime used by the recursive model (the
// CallBegin family, OperatorsRuleBuild, and so on) in the same order, so the results match the recursive
// model. Action and predicate expressions are evaluated with host calls, because their depth is
// determined by the grammar (not by the input).

// ivmMachine is the state of the iterative-model VM: the VM state it runs Flow bodies with, by
// reference, the stack and the pool of its frames and the result of the last longest match. It
// lives as long as its Machine, which a Document keeps from parse to parse; reset drops what one
// parse left in it. It is the driver state of the VM (Machine.driver), which points back here. Every run of
// the iterative loop on a machine shares it, whichever driver starts the run, so that the VM has one
// stack of frames, one register file and one count of their memory (record 093).
type ivmMachine struct {
	*Machine
	// stack is the VM stack. A run of the iterative loop (iterate) starts at its top and ends when
	// its bottom frame returns, so the runs that a host call starts nest on it.
	stack   []iframe
	pool    framePool                  // frames of the iterative-model VM
	attempt state.OperatorsRuleAttempt // result of the longestFrame that just finished
	flows   []*xflow                   // the Flow bodies of the program (Program.flows)
	streams []*xflow                   // the stream bodies of the program (Program.streams)
}

// ivmMachineOf returns the iterative-model VM state of the parse that p runs, making it on first
// use.
func ivmMachineOf(p *state.Parser) *ivmMachine {
	return machineOf(p).runner()
}

// runner returns the iterative-model VM state over mc, making it on first use. A machine that is
// not the parser's backend state, such as the state of a handoff to the VM, has its own.
func (mc *Machine) runner() *ivmMachine {
	if im, ok := mc.driver.(*ivmMachine); ok {
		return im
	}
	im := &ivmMachine{Machine: mc}
	mc.driver = im
	return im
}

// reset drops the state of the last parse: the stack with its storage, the pool and the last
// longest match. A pop leaves the frame in the storage beyond the stack's length, and a parse that
// ended with a panic leaves frames on the stack, so the storage holds frames, their nodes and the
// memory of the deepest point of the parse. A Document keeps the machine between parses but counts
// none of that memory, so reset lets the storage go instead of keeping it: the next parse starts
// with no stack and grows its own.
func (im *ivmMachine) reset() {
	im.stack, im.pool, im.attempt = nil, framePool{}, state.OperatorsRuleAttempt{}
}

// iresult is the result of running a child.
type iresult struct {
	v  *valueimpl.Node
	ok bool
}

// iframe is an element of the VM stack. next receives the child's result res (empty on the first
// call) and either returns the next child to run, or sets done and returns its own result.
type iframe interface {
	next(mc *ivmMachine, vm *Program, res iresult) (child iframe, out iresult, done bool)
}

// iterate runs root on the top of the VM stack until it finishes: a run of the iterative loop. root
// may be any frame, such as the body of a rule or a level of an Operators Rule. A run starts at the
// stack's top (its base) and stops when the stack is back at its base. A frame may make a host call
// (an action, a predicate) whose rule body starts a nested run on top of this one; the nested run
// ends before the call returns, but it may have moved the stack, so the loop reads the machine's
// stack again after every step.
func (mc *ivmMachine) iterate(vm *Program, root iframe) iresult {
	base := len(mc.stack)
	mc.stack = append(mc.stack, root)
	var res iresult
	for {
		top := mc.stack[len(mc.stack)-1]
		child, out, done := top.next(mc, vm, res)
		if !done {
			mc.stack = append(mc.stack, child)
			res = iresult{}
			continue
		}
		mc.releaseFrame(top)
		mc.stack = mc.stack[:len(mc.stack)-1]
		if len(mc.stack) == base {
			return out
		}
		res = out
	}
}

// plainCall is the state of an unmemoized call of a rule without captures whose steps
// (InvokePlain) the frame that runs the rule's body does: begin before the body and end after it.
type plainCall struct {
	inv     state.InvokeState // the state saved by the call
	rec     int               // recovered errors before the call
	missing int               // insertions on the path before the call
}

// begin does the start of InvokePlain for a call of r.
func (c *plainCall) begin(p *state.Parser, r *state.Rule) {
	*c = plainCall{inv: state.InvokeState{PrevEnv: p.Env, PrevCut: p.Cut, Trail: len(p.Trail), Start: p.Pos, Frames: p.FrameTop()}, rec: len(p.Recovered), missing: p.MissingLen}
	p.Cut = false
	if r.Rec {
		p.Enter()
	}
	p.Stats.Evaluated++
}

// end does the end of InvokePlain for a call of r whose body returned v and ok, and returns the
// call's value.
func (c *plainCall) end(p *state.Parser, r *state.Rule, v *valueimpl.Node, ok bool) *valueimpl.Node {
	if r.Rec {
		p.Depth--
	}
	p.Cut = c.inv.PrevCut
	p.Trail = p.Trail[:state.Min2(c.inv.Trail, len(p.Trail))]
	if ok {
		v = p.Finish(r, state.EmptyFrame, v, c.inv.Start)
	} else {
		p.Pos = c.inv.Start
		p.Recovered = p.Recovered[:c.rec]
		p.ResetMissing(c.missing)
	}
	p.RewindFrames(c.inv.Frames)
	p.Env = c.inv.PrevEnv
	return v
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
// and returns the frame that runs its body.
func (mc *ivmMachine) plainCallFrame(r *state.Rule, min int) iframe {
	p := mc.p
	if f := mc.ruleFlow(r); f != nil {
		ff := mc.flowFrame(r, f)
		ff.call = true
		ff.plain.begin(p, r)
		return ff
	}
	f := reuse(&mc.pool.operatorsRuleCalls)
	*f = operatorsRuleCallFrame{r: r, min: min}
	f.plain.begin(p, r)
	return f
}

// ruleBodyFrame returns the frame that runs the body of r: its Flow body if it has one, otherwise
// the expression of its Operators Rule.
func (mc *ivmMachine) ruleBodyFrame(r *state.Rule, min int) iframe {
	if f := mc.ruleFlow(r); f != nil {
		return mc.flowFrame(r, f)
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

// flowFrame returns a frame that runs the Flow body f of r, with its registers pushed on the
// register files of the machine, as the recursive model pushes them. The frames of the VM stack nest
// as the calls of the recursive model do, so the frame returns the stack to its mark when it is
// popped (releaseFrame), and the memory count holds the registers as it does for the recursive model.
func (mc *ivmMachine) flowFrame(r *state.Rule, xf *xflow) *flowFrame {
	ff := reuse(&mc.pool.flows)
	if frameResetByUse {
		// A frame of the pool is zero (releaseFrame), so the run sets only what it starts with.
		ff.r, ff.run.xf, ff.run.committed = r, xf, mc.p.TakeCommitCall()
	} else {
		*ff = flowFrame{r: r, run: flowRun{xf: xf, committed: mc.p.TakeCommitCall()}}
	}
	mc.regs.take(&ff.run, xf, &ff.mark)
	return ff
}

// resetByUse clears the fields of the frame that a run of its body sets.
func (f *flowFrame) resetByUse() {
	xf := f.run.xf
	f.run.dropFiles(xf)
	if usedBankMarks {
		for _, u := range xf.uses {
			f.mark[u.bank] = bankTop{}
		}
	} else {
		f.mark = regMark{}
	}
	if f.call {
		f.plain = plainCall{}
	}
	f.r, f.started, f.call = nil, false, false
	f.run.xf, f.run.pc, f.run.res, f.run.ok, f.run.committed, f.run.anchors = nil, 0, nil, false, false, 0
}

// flowFrame runs the Flow body of a rule. A CALL of the body suspends it: the frame returns the
// frame of the call, and resumes the body with the call's result.
type flowFrame struct {
	r       *state.Rule
	run     flowRun
	mark    regMark // the tops of the banks of registers below the registers of run (regFiles.take)
	started bool
	call    bool      // a plain call of r: run the end of InvokePlain (plain) when the body finishes
	plain   plainCall // call: the state saved by the call
}

func (f *flowFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	p := mc.p
	if f.started {
		f.run.endCommitCall(p)
		f.run.resume(res.v, res.ok)
	}
	f.started = true
	for vm.runFlow(p, &f.run) {
		x := f.run.call(p)
		if x.flag && vm.inlined {
			// The left call of a step rule, answered in place where the growth in progress allows
			// (state.Parser.LeftAnswerDirect).
			if v, ok, answered := p.LeftAnswerDirect(vm.rules[x.x[0]]); answered {
				f.run.endCommitCall(p)
				f.run.resume(v, ok)
				continue
			}
		}
		return mc.ruleCallFrame(vm, int(x.x[0]), int(x.x[1])), iresult{}, false
	}
	v, ok := f.run.res, f.run.ok
	if f.call {
		v = f.plain.end(p, f.r, v, ok)
	}
	return nil, iresult{v: v, ok: ok}, true
}

// lineFrame returns the frame that runs the line or skip of an Operators Rule whose Flow body is the
// entry i of Program.lines.
func (mc *ivmMachine) lineFrame(vm *Program, i int) iframe {
	return mc.flowFrame(nil, vm.lines[i])
}

// Frames are reused after being popped, so pushing a frame does not allocate in steady state.
type framePool struct {
	calls              []*callFrame
	skips              []*skipFrame
	longests           []*longestFrame
	nuds               []*nudFrame
	operatorsRules     []*operatorsRuleFrame
	operatorsRuleCalls []*operatorsRuleCallFrame
	flows              []*flowFrame
}

// reuse pops a frame from a free list, or allocates one. The memory limit counts the frames and the
// stack by the levels of the nesting that they hold (state.Parser.Levels), as it counts the host
// stack of the recursive backends, so that a parse counts the same whatever runs its levels.
func reuse[T any](list *[]*T) *T {
	if n := len(*list); n > 0 {
		f := (*list)[n-1]
		*list = (*list)[:n-1]
		return f
	}
	return new(T)
}

// callLevelBytes is state.CallLevelBytes, from the sizes of the frames of a call: a call frame and
// the frame of the rule's body, with two slots each of the stack, which appending at most doubles.
// operatorsLevelBytes is state.OperatorsLevelBytes, from the sizes of the frames of the entry of an
// Operators Rule: the larger of the call frames of its rule (a call frame, or the frame of a plain
// call), the frame of the expression, the frame of the beginning of the expression, the larger of
// the frames of a longest match and of the skip, and the frame of the Flow body of a line, with two
// slots each. A level within the activation holds the frame of the expression and at most the frames
// that follow it. traceCallBytes is state.TraceCallBytes: the frame of a traced call and its two slots.
const (
	slotBytes           = unsafe.Sizeof(iframe(nil))
	callLevelBytes      = unsafe.Sizeof(callFrame{}) + unsafe.Sizeof(flowFrame{}) + 4*slotBytes
	operatorsLevelBytes = max(unsafe.Sizeof(callFrame{}), unsafe.Sizeof(operatorsRuleCallFrame{})) + unsafe.Sizeof(operatorsRuleFrame{}) +
		unsafe.Sizeof(nudFrame{}) + max(unsafe.Sizeof(longestFrame{}), unsafe.Sizeof(skipFrame{})) + unsafe.Sizeof(flowFrame{}) + 10*slotBytes
	traceCallBytes = unsafe.Sizeof(traceFrame{}) + 2*slotBytes
)

// The constants agree: either difference is negative otherwise, which no uintptr constant holds.
const (
	_ uintptr = state.CallLevelBytes - callLevelBytes
	_ uintptr = callLevelBytes - state.CallLevelBytes
	_ uintptr = state.OperatorsLevelBytes - operatorsLevelBytes
	_ uintptr = operatorsLevelBytes - state.OperatorsLevelBytes
	_ uintptr = state.TraceCallBytes - traceCallBytes
	_ uintptr = traceCallBytes - state.TraceCallBytes
)

func (mc *ivmMachine) skipFrame(pr *state.OperatorsRule) *skipFrame {
	f := reuse(&mc.pool.skips)
	*f = skipFrame{pr: pr}
	return f
}

func (mc *ivmMachine) longestFrame(ops []*state.OperatorsRuleOp) *longestFrame {
	f := reuse(&mc.pool.longests)
	*f = longestFrame{}
	mc.p.LongestBegin(&f.st, ops)
	return f
}

func (mc *ivmMachine) nudFrame(r *state.Rule) *nudFrame {
	f := reuse(&mc.pool.nuds)
	*f = nudFrame{r: r}
	return f
}

// operatorsRuleFrame returns the frame of a level of the running activation of the Operators Rule of r
// (operatorsLevel): the right operand of an infix operator or the operand of a prefix operator.
func (mc *ivmMachine) operatorsRuleFrame(r *state.Rule, min int) *operatorsRuleFrame {
	p := mc.p
	p.Enter()
	f := reuse(&mc.pool.operatorsRules)
	*f = operatorsRuleFrame{r: r, st: state.ExprState{Min: min}}
	return f
}

// operatorsRuleEntryFrame returns the frame of the expression of the body of r, an activation of its
// own (operatorsParse): it begins with an empty carry, and its release gives the carry of the caller back.
func (mc *ivmMachine) operatorsRuleEntryFrame(r *state.Rule, min int) *operatorsRuleFrame {
	outer, act := mc.p.ActivationBegin()
	f := mc.operatorsRuleFrame(r, min)
	f.entry, f.outer, f.outerAct = true, outer, act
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
	case *flowFrame:
		mc.regs.leave(f.run.xf, &f.mark)
		f.release()
		mc.pool.flows = append(mc.pool.flows, f)
	case *operatorsRuleFrame:
		mc.p.Depth--
		if f.entry {
			mc.p.ActivationEnd(f.outer, f.outerAct)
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
		var v *valueimpl.Node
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
	// entry reports that the frame is an activation of its own, which gives the carry outer and the
	// missing activation outerAct of its caller back when it is released.
	entry    bool
	outer    state.OperatorsRuleCarry
	outerAct int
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
