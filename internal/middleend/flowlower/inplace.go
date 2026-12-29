package flowlower

import (
	"maps"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
)

// Rules in place.
//
// A function evaluates a rule R in place of the call where it makes the events of the call itself, in
// their order: the units of the call (flow.callUnits), R's nesting level if R is on a cycle of calls
// (flow.enterRule), R's body in a capture scope of its own, at whose top level a cut is discarded, the
// level given back (flow.leaveRule) and R's value, made as the end of R's own function makes it; and on
// failure the level given back and the position restored. A growth-loop function evaluates the step
// rules of its leader so (loop.go). With lowerdata.Options.InPlace every local function does it for the
// rules that core.Policy.InPlace marks.
//
// Each body is lowered at most twice: once in the function of its rule, and once in place. A rule in
// place has one call, so the calls from it up lead by one path to a rule that is not in place, whose
// function holds the chain. The function of a rule that is itself in place therefore calls its rules
// (lowerer.places is nil in it): lowering them there again would make the code quadratic in the length of a chain
// of rules; so does a step rule that a growth loop evaluates in place without the mark. No chain is a cycle: a rule on such a cycle would be called from the cycle only, so no
// function outside it reaches it, and those on it call their rules.

// InPlace returns the rules of the module m that the functions lowered with the options opts evaluate
// in place of their call, by rule ID. The attributes of m must be current (core.Analyze).
//
// They are the marked rules (core.Policy.InPlace) that still have the shape after the Core passes
// (core.Module.InPlaceShapes), called from a body that a local function lowers: that of a rule of its
// own local function (LocalRule), or of a leader with a growth loop (Loops). A rule that can run in the committed
// frame of a parse from a reader is called: the commit points of its body belong to that frame, and
// would commit in the frame of the caller. The functions of Documents, of observed parses and of parses
// that insert missing tokens call every rule, since those parses record what a call examined, report it
// or number the insertions of its activation; so do those of the Node runtime, whose rules keep their
// captures in frames.
func InPlace(m *core.Module, opts lowerdata.Options) map[int]bool {
	if !opts.InPlace || opts.Node || opts.Document || opts.Traced || opts.Observe || opts.Inserts {
		return nil
	}
	var loops map[int]bool
	out := map[int]bool{}
	for id, caller := range m.InPlaceShapes() {
		if !m.Rules[id].Policy.InPlace || committedFrame(id, opts) {
			continue
		}
		if q := m.Rules[caller]; !LocalRule(q) {
			if loops == nil {
				loops = Loops(m, opts)
			}
			if !loops[caller] {
				continue
			}
		}
		out[id] = true
	}
	return out
}

// committedFrame reports whether the rule id can run in the committed frame of a reader parse.
func committedFrame(id int, opts lowerdata.Options) bool {
	return opts.Commits != nil && opts.Commits.Frames[id]
}

// ruleInPlace returns the rule that the call n evaluates in place in the function being lowered, or nil
// if the function calls it.
func (l *lowerer) ruleInPlace(n *core.Call) *core.Rule {
	if l.places[n.Rule] {
		return l.m.Rules[n.Rule]
	}
	return nil
}

// inPlace evaluates the rule b in place of its call: the units of the call, b's nesting level if it is
// on a cycle, its body in a scope of its own, at whose top level a cut is discarded, and its value made
// as its rule's end makes it; on failure the level is given back and the position restored, as the call
// does. In a framed growth-loop function the captures of the body are in an activation of b.
func (l *lowerer) inPlace(b *core.Rule, build bool, fail string) code.Expr {
	if l.opts.Logical {
		l.emit(do(flow.OpCallUnits, prim.RuleOf(b.ID)))
	}
	s := l.ruleScope(b)
	act := l.openRule(b, s)
	if b.Policy.Rec {
		l.emit(do(flow.OpEnterRule, prim.RuleOf(b.ID)))
	}
	at := l.at
	prevStart, prevResult, prevCtx, prevCut, prevCuts, prevAct := at.Start, at.Result, at.Ctx, l.cut, l.localCuts, l.act
	places := l.places
	if !places[b.ID] {
		// A step rule that is not itself marked: its own function holds the rules in place below it.
		l.places = nil
	}
	start := l.decl("x", prim.TypeInt)
	l.set(start, pos())
	// The end of b makes its value in a variable of its own; a value-free rule has none, so that the
	// tables that hold no values in their flat functions keep the function. Its action runs in the
	// function's context variable, which the printers name the actions' context by: the context is
	// opened and finished within the end of b, before the function's own end opens it again.
	if !l.frame {
		at.Start, at.Result, at.Ctx = start, "", ""
		if l.regions == nil {
			l.regions = map[core.Node]bool{}
		}
		maps.Copy(l.regions, corepass.TerminalRegions(b))
	}
	if !l.frame && valued(b) {
		at.Result = l.decl("v", prim.TypeValue)
		if b.Finish.Kind == core.FinishAction {
			at.Ctx = prevCtx
		}
	}
	l.cut, l.localCuts, l.act = "", cuts(b.Body), start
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
	l.cut, l.localCuts, l.act, l.places = prevCut, prevCuts, prevAct, places
	if !build || result == "" {
		return null()
	}
	return use(result)
}

// cuts reports whether the body n of a rule has a cut.
func cuts(n core.Node) bool {
	found := false
	core.Walk(n, func(n core.Node) {
		if _, ok := n.(*core.Cut); ok {
			found = true
		}
	})
	return found
}
