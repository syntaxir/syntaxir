package flowlower

import (
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
)

// Growth loops (design record 103).
//
// The growth-loop function of a left-recursion leader L (core.Policy.Loop) evaluates the growth of L
// at the position as one loop over L's body, from the failure r0: each iteration counts the step of
// the growth (flow.growStep), takes L's nesting level (flow.enterRule) and evaluates L's body flat,
// with the step rules that it calls inlined and the left calls of L answered by the loop's current
// result, then gives the level back and finishes L's value. The loop stops when the step fails or
// ends no further than the current result (G1 of spec/proofs/left-recursion.md), and the function
// returns the current result. An inlined step rule counts the units of its call (flow.callUnits), takes
// its nesting level if it is on a cycle, matches its body in a scope of its own and finishes its value,
// and on failure gives the level back and restores the position, as its call does. A left call counts
// the units of a call of L that the growth's result answers, and fails in the first step. Every other
// node is lowered as in a flat function, so each event of the growth's evaluation of the body is made
// in the same order, with the same checks.
//
// The function has two forms. In a local one (lowerdata.Loop) the captures of the rules are variables,
// cleared before each evaluation of the leader's body and of a step rule's, and each rule's value is
// made as a flat rule's end makes it. In a framed one (lowerdata.FramedLoop), for the table of the Node
// runtime, whose actions read their captures from a frame, each of these evaluations opens an
// activation of the rule (flow.openRule), whose frame holds the captures, and ends it with the rule's
// value (flow.finishRule) or without one (flow.dropRule), as an invocation of the rule does. The current result is in variables in both.

// growthLoop is the loop being lowered: its leader, the step rules that its alternatives call and
// the left calls, which the current result answers.
type growthLoop struct {
	leader *core.Rule
	steps  map[*core.Call]*core.Rule
	lefts  map[*core.Call]bool
	// cur, end and ok are the variables of the current result: its value, its end and whether there is
	// one.
	cur, end, ok string
}

// Loops returns the leaders of the module m whose growth-loop functions the lowering with the options
// opts lowers (loopOf), by rule ID. The attributes of m must be current (core.Analyze).
func Loops(m *core.Module, opts lowerdata.Options) map[int]bool {
	out := map[int]bool{}
	if !opts.Loops {
		return out
	}
	for id, shape := range m.GrowthShapes(true) {
		if _, ok := loopOf(m, shape, opts); ok {
			out[id] = true
		}
	}
	return out
}

// loopOf returns the growth loop of the leader with the growth shape in m, whose Core passes may have
// rewritten the body that the build marked, if the leader is marked (core.Policy.Loop) and the
// lowering with the options opts can lower the loop: neither the leader's body nor that of a step rule
// has a node that a local function does not lower (LocalRule) or binds the environment, which the
// function of a rule restores; no rule that the body reaches can recover errors, whose entries the
// growth takes as the list of each adopted step; the parse inserts no missing tokens and is not
// observed; and neither a step call nor a left call is a committed call of a reader parse.
func loopOf(m *core.Module, shape core.GrowthShape, opts lowerdata.Options) (*growthLoop, bool) {
	r := m.Rules[shape.Leader]
	if !r.Policy.Loop || opts.Inserts || opts.Observe || opts.Traced {
		return nil, false
	}
	if r.Body.Attrs().Eff.Set&(core.EffRecover|core.EffBind) != 0 || !localBody(r.Body) {
		return nil, false
	}
	g := &growthLoop{leader: r, steps: map[*core.Call]*core.Rule{}, lefts: map[*core.Call]bool{}}
	committed := func(c *core.Call) bool {
		if opts.Commits == nil {
			return false
		}
		_, ok := opts.Commits.Calls[c]
		return ok
	}
	for _, left := range shape.Left {
		if committed(left) {
			return nil, false
		}
		g.lefts[left] = true
	}
	// A step rule is called from its alternative only (core.GrowthShape), so a call of one that is a
	// whole alternative is its step call.
	for _, a := range r.Body.(*core.Choice).Alts {
		c, ok := core.Uncaptured(a.Body).(*core.Call)
		if !ok || !slices.Contains(shape.Steps, c.Rule) {
			continue
		}
		b := m.Rules[c.Rule]
		if committed(c) || !LocalRule(b) || b.Body.Attrs().Eff.Set&core.EffBind != 0 {
			return nil, false
		}
		g.steps[c] = b
	}
	return g, true
}

// localBody reports whether a local function lowers the node n: it has no #recover, inlined call or
// Operators Rule.
func localBody(n core.Node) bool {
	ok := true
	core.Walk(n, func(n core.Node) {
		switch n.(type) {
		case *core.Recover, *core.Nest, *core.OperatorsRule:
			ok = false
		}
	})
	return ok
}

// LowerLoop lowers the growth-loop function name of the leader r of the module m, which Loops returns
// for the options opts. Analyze must have run on m.
func LowerLoop(m *core.Module, r *core.Rule, name string, opts lowerdata.Options) (*code.Module, error) {
	return verified(lowerFunc(m, core.ActionSitesOf(m), newTables(m), lowerdata.Func{Form: lowerdata.Loop, Rule: r, Name: name}, opts))
}

// lowerLoop lowers the growth-loop function name of the leader r of m, framed or local.
func lowerLoop(m *core.Module, sites *core.ActionSites, tb *tables, r *core.Rule, name string, framed bool, opts lowerdata.Options) (*code.Module, error) {
	shape, ok := tb.shapes[r.ID]
	if !ok || !opts.Loops {
		return nil, fmt.Errorf("rule %s is not lowered to a growth-loop function", r.Name)
	}
	g, ok := loopOf(m, shape, opts)
	if !ok {
		return nil, fmt.Errorf("rule %s is not lowered to a growth-loop function", r.Name)
	}
	if framed && !opts.Node {
		return nil, fmt.Errorf("rule %s: a framed growth-loop function builds the values of the Node runtime", r.Name)
	}
	at := &flow.Attrs{Rule: r.ID, Loop: true, Frame: framed,
		Node: opts.Node, Document: opts.Document, Traced: opts.Traced, Suspend: opts.Suspend}
	if !framed {
		at.Start, at.Result, at.Ctx = "start", "v", "c"
	}
	l := newLowerer(m, sites, tb, opts, name, at)
	l.growth, l.frame = g, framed
	if !framed {
		l.regions = corepass.TerminalRegions(r)
	}
	bodies := []core.Node{r.Body}
	for _, b := range g.steps {
		bodies = append(bodies, b.Body)
		if !framed {
			maps.Copy(l.regions, corepass.TerminalRegions(b))
		}
	}
	for _, n := range bodies {
		core.Walk(n, func(n core.Node) {
			if _, ok := n.(*core.Cut); ok {
				l.localCuts = true
			}
		})
	}
	start := l.at.Start
	if framed {
		start = l.decl("x", prim.TypeInt)
		l.set(start, pos())
	}
	l.act = start
	g.end, g.ok = l.decl("g", prim.TypeInt), l.decl("g", prim.TypeBool)
	if valued(r) {
		// A value-free leader keeps no value of its result, so that the tables that hold no values in
		// their flat functions keep the loop (flowplan.Refused).
		g.cur = l.decl("g", prim.TypeValue)
		l.set(g.cur, null())
	}
	// r0, the failure that the first step's left calls read, ends at the position.
	l.set(g.end, use(start))
	l.set(g.ok, code.BoolC(false))
	lp := &code.Loop{Label: l.loopLabel()}
	l.loop(lp)
	if opts.Logical {
		l.emit(do(flow.OpGrowStep, nil))
	}
	s := newScope(r.Scope)
	act := l.openRule(r, s)
	if r.Policy.Rec {
		l.emit(do(flow.OpEnterRule, prim.RuleOf(r.ID)))
	}
	stop, failed := l.label(), l.label()
	bs := l.open(stop)
	bf := l.open(failed)
	body := l.node(r.Body, s, r.Want, failed)
	if !l.dead {
		if r.Policy.Rec {
			l.emit(do(flow.OpLeaveRule, prim.RuleOf(r.ID)))
		}
		result := l.at.Result
		if framed {
			result = l.closeRule(r, act, body, start)
		} else {
			l.finish(r, s, body)
		}
		// The step stops the growth when it ends no further than the current result (G1).
		l.failIf(nil, code.And(use(g.ok), code.Bin("<=", pos(), use(g.end))), stop)
		if g.cur != "" {
			l.set(g.cur, use(result))
		}
		l.set(g.end, pos())
		l.set(g.ok, code.BoolC(true))
		l.setPos(use(start))
		l.cont(lp.Label)
	}
	l.close(bf)
	if !l.dead {
		if r.Policy.Rec {
			l.emit(do(flow.OpLeaveRule, prim.RuleOf(r.ID)))
		}
		l.dropRule(act)
	}
	l.close(bs)
	l.exit(lp.Label)
	l.endLoop()
	l.setPos(use(g.end))
	l.failIf(nil, code.Not(use(g.ok)), l.at.Fail)
	v := null()
	if g.cur != "" {
		v = use(g.cur)
	}
	if framed {
		return l.module(v)
	}
	l.set(l.at.Result, v)
	return l.module(nil)
}

// openRule begins an evaluation of the body of the rule r, whose captures are those of the scope s, with
// no capture set. In a framed growth-loop function it opens the activation that holds them and returns
// its variable. In a local function it clears their variables, which hold the captures of the step
// before: a capture that this evaluation skips would keep that value otherwise. It then returns "".
func (l *lowerer) openRule(r *core.Rule, s *scope) string {
	if !l.frame {
		l.clearScope(s, r.Body)
		return ""
	}
	act := l.decl("a", prim.TypeActivation)
	l.set(act, call(flow.OpOpenRule, prim.RuleOf(r.ID)))
	return act
}

// closeRule ends the activation act of the rule r, whose body matched body from start, and returns the
// variable of the rule's value, or "" for a rule that makes none (valued), whose activation ends
// without one.
func (l *lowerer) closeRule(r *core.Rule, act string, body code.Expr, start string) string {
	if !valued(r) {
		l.dropRule(act)
		return ""
	}
	v := l.decl("v", prim.TypeValue)
	l.set(v, call(flow.OpFinishRule, prim.RuleOf(r.ID), use(act), body, use(start)))
	return v
}

// dropRule ends the activation act without a value; act is "" in a local function, which has none.
func (l *lowerer) dropRule(act string) {
	if act != "" {
		l.emit(do(flow.OpDropRule, nil, use(act)))
	}
}

// valued reports whether the evaluation of the rule r makes a value: its body's value is wanted or its
// end makes one.
func valued(r *core.Rule) bool {
	return r.Want || r.Finish.Kind != core.FinishNone || r.Finish.NodeType != ""
}

// growthCall lowers the call n in a growth-loop function, if it is a left call of the leader or the
// call of a step rule, and reports whether it was one.
func (l *lowerer) growthCall(n *core.Call, build bool, fail string) (code.Expr, bool) {
	g := l.growth
	if g.lefts[n] {
		return l.leftRead(build, fail), true
	}
	if b := g.steps[n]; b != nil {
		return l.inlineStep(b, build, fail), true
	}
	return nil, false
}

// leftRead lowers a left call of the leader, which the current result answers: the units of a call
// of the leader, then the failure of the first step or the current result, whose end the position
// moves to.
func (l *lowerer) leftRead(build bool, fail string) code.Expr {
	g := l.growth
	if l.opts.Logical {
		l.emit(do(flow.OpLeftRead, prim.RuleOf(g.leader.ID)))
	}
	l.failIf(nil, code.Not(use(g.ok)), fail)
	l.setPos(use(g.end))
	if !build || g.cur == "" {
		return null()
	}
	v := l.decl("v", prim.TypeValue)
	l.set(v, use(g.cur))
	return use(v)
}

// inlineStep lowers the call of the step rule b in place: the units of the call, b's nesting level if
// it is on a cycle, its body in a scope of its own, at whose top level a cut is discarded, and its
// value made as its rule's end makes it; on failure the level is given back and the position restored,
// as the call does.
func (l *lowerer) inlineStep(b *core.Rule, build bool, fail string) code.Expr {
	if l.opts.Logical {
		l.emit(do(flow.OpCallUnits, prim.RuleOf(b.ID)))
	}
	s := newScope(b.Scope)
	act := l.openRule(b, s)
	if b.Policy.Rec {
		l.emit(do(flow.OpEnterRule, prim.RuleOf(b.ID)))
	}
	at := l.at
	prevStart, prevResult, prevCtx, prevCut, prevAct := at.Start, at.Result, at.Ctx, l.cut, l.act
	start := l.decl("x", prim.TypeInt)
	l.set(start, pos())
	// The step's end makes its value in a variable of its own; a value-free step has none, so that the
	// tables that hold no values in their flat functions keep the loop. Its action runs in the
	// function's context variable, which the printers name the actions' context by: the context is
	// opened and finished within the step's end, before the leader's end opens it again.
	if !l.frame {
		at.Start, at.Result, at.Ctx = start, "", ""
	}
	if !l.frame && valued(b) {
		at.Result = l.decl("v", prim.TypeValue)
		if b.Finish.Kind == core.FinishAction {
			at.Ctx = prevCtx
		}
	}
	l.cut, l.act = "", start
	result := at.Result
	done, f := l.label(), l.label()
	bd := l.open(done)
	bf := l.open(f)
	body := l.node(b.Body, s, b.Want, f)
	if !l.dead {
		if b.Policy.Rec {
			l.emit(do(flow.OpLeaveRule, prim.RuleOf(b.ID)))
		}
		if l.frame {
			result = l.closeRule(b, act, body, start)
		} else if at.Result != "" {
			l.finish(b, s, body)
		}
		l.exit(done)
	}
	l.close(bf)
	if !l.dead {
		if b.Policy.Rec {
			l.emit(do(flow.OpLeaveRule, prim.RuleOf(b.ID)))
		}
		l.dropRule(act)
		l.setPos(use(start))
		l.exit(fail)
	}
	l.close(bd)
	at.Start, at.Result, at.Ctx = prevStart, prevResult, prevCtx
	l.cut, l.act = prevCut, prevAct
	if !build || result == "" {
		return null()
	}
	return use(result)
}
