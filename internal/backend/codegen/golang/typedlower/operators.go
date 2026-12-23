package typedlower

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// The captures of the action of an operator line: the operands and the operator.
const (
	capLhs = "lhs"
	capRhs = "rhs"
	capOp  = "op"
)

// operators sets the typed operand lines (lines) of every Operators Rule that allow allows and whose functions
// can hold the values of the rule in registers of its static type S, in a parser whose values have ranges:
//
//   - the rule has a value, no action of its own and no named node type, and is no left-recursion leader; S is a
//     struct type or a join which some rule may return (unread), in the offsets form if it holds a string node
//     type: the first run asks for the form (hold);
//   - every call of the rule leaves its function where it fails or discards the value, and no call of a memoized
//     rule names a binding level, which the split memo door of the rule does not key;
//   - every operand line is planned as a flat function that returns its value, and has the end of a typed rule
//     (endOf) whose value S holds;
//   - every operator line has an action with a typed function of S that reads its operands in the type S, the
//     operator not at all or as the node of its match (core.OpLine.Span), in the plain string node type or as
//     a value of the runtime, and neither a capture of the line nor the context of the action.
//
// The functions of the rule (compose.StaticOperators) then run the operand lines for registers of S and apply the
// operators by the typed functions of their actions, and the rule is a typed rule without a function of its own
// (typedRule.f), whose calls return a register of S. Every other Operators Rule keeps its lines as they are.
func (l *lowering) operators(allow func(rule string) bool) {
	l.lines, l.hold = map[*code.Func]*typedRule{}, map[string]bool{}
	if l.spanless {
		// The functions of the rule carry where an application starts and make the node of an operator with its
		// range: a parser whose values have no ranges keeps the application of the library.
		return
	}
	sites := core.ActionSitesOf(l.t.IR.M)
	funcs := map[plandata.Key]int{}
	for i, s := range l.t.Plan.Funcs {
		funcs[s.Key] = i
	}
	// The rules that a function calls other than as a call that leaves where it fails, and those called from a
	// binding level of an Operators Rule.
	free, leveled := map[int]bool{}, map[int]bool{}
	for _, f := range l.m.Funcs {
		for _, id := range loose(f) {
			free[id] = true
		}
		code.Walk(f.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && c.Callee == prim.OpCallRule {
				if x := c.Imm.(prim.RuleCall); x.Level != 0 || x.Left {
					leveled[x.Rule] = true
				}
			}
		})
	}
	for _, r := range l.t.IR.M.Rules {
		o, ok := r.Body.(*core.OperatorsRule)
		static := l.m.Static(r.Static)
		if !ok || static == nil || static.String || static.IsList() || l.unread[static.Name] ||
			r.Policy.NoValue || r.Policy.Leader || r.Policy.Splice || r.Finish.Kind == core.FinishAction || r.Finish.NodeType != "" ||
			free[r.ID] || r.Policy.Memo && leveled[r.ID] {
			continue
		}
		var lines []*typedRule
		typed := true
		for i := range o.Operands {
			at, ok := funcs[plandata.Key{Use: plandata.OperatorsLine, Rule: r.ID, Line: i}]
			if !ok || l.t.Plan.Funcs[at].Form != lowerdata.Flat {
				typed = false
				break
			}
			f := l.m.Funcs[at]
			a := prim.AttrsOf(f)
			end, ok := endOf(f, a, l.variants)
			if !ok || end.action != nil && action.SiteOf(end.action).Static != static.Name || l.m.Offsets(static.Name) && !l.holdsOffsets(f) {
				typed = false
				break
			}
			t := &typedRule{f: f, static: static, end: end}
			if end.pass != "" {
				// A register of another static type passes on a value that S holds; the value of the runtime is one.
				if from := l.m.Static(l.locals(f, t)[end.pass]); from != nil && !static.Holds(from) {
					typed = false
					break
				}
			}
			lines = append(lines, t)
		}
		for _, op := range o.Ops {
			typed = typed && l.applies(sites, static.Name, op.Line)
		}
		if !typed || len(lines) == 0 || !allow(r.Name) {
			continue
		}
		if l.m.HoldsString(static) {
			// The functions of the rule hold the offsets of an operand across the other lines, none of which may
			// reach a commit point that drops their text (holdsOffsets).
			for i, s := range l.t.Plan.Funcs {
				typed = typed && (s.Key.Rule != r.ID || s.Key.Use == plandata.RuleBody || l.holdsOffsets(l.m.Funcs[i]))
			}
			if !typed {
				continue
			}
		}
		if l.m.HoldsString(static) && !l.m.Offsets(static.Name) {
			// The functions of the rule drop values where the parse goes on, as a failed attempt does: the rule
			// is typed once the registers of the join hold offsets (lower).
			l.hold[static.Name] = true
			continue
		}
		for _, t := range lines {
			l.lines[t.f] = t
		}
		l.typed[r.ID] = &typedRule{static: static}
	}
}

// applies reports whether the functions of an Operators Rule of the static type s can apply the operator of the
// line by the typed function of its action over registers of s (operators).
func (l *lowering) applies(sites *core.ActionSites, s string, line *core.OpLine) bool {
	if line.Action == nil || len(line.Scope) != 0 || !line.Span {
		return false
	}
	f := l.variants[sites.Of(line)]
	if f == nil || action.SiteOf(f).Static != s || tval.ReadsContext(f) || len(tval.Parts(f)) != 0 {
		return false
	}
	// The application makes the operator in one form: the node of the plain string node type or the value of
	// the runtime.
	ok, node, value := true, false, false
	code.Walk(f.Body, nil, func(e code.Expr) {
		c, isCall := e.(*code.Call)
		if !isCall {
			return
		}
		switch c.Callee {
		case tval.OpCapture:
			switch x := c.Imm.(tval.Capture); x.Name {
			case capLhs, capRhs:
				ok = ok && x.Type == s
			case capOp:
				// A node of the plain string node type, which the application makes of the offsets of the match.
				ok, node = ok && x.Type == core.PlainString && !line.OpUnused, true
			default:
				ok = false
			}
		case action.OpActionRead, action.OpActionReadText:
			x := c.Imm.(action.Read)
			ok, value = ok && x.Name == capOp && x.Kind != action.ReadVar && c.Callee == action.OpActionRead && !line.OpUnused, true
		}
	})
	return ok && !(node && value)
}

// operatorsRules returns the number of typed Operators Rules.
func (l *lowering) operatorsRules() int {
	n := 0
	for _, r := range l.typed {
		if r.f == nil {
			n++
		}
	}
	return n
}
