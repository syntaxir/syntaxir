package check

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Text captures.
//
// n:name {text($n) == "xml"} => T{Name: text($n)} reads the capture n only as its text. When the
// rule that the capture calls makes a string node of exactly its match, the text of the capture is the
// input of the match's range, and the value-free twin of that rule matches the same input with the
// same calls, units and expectations: every parse calls the twin and builds the capture's value from
// the match (spec/runtime/parsing.md, Evaluations of Rules).
// The facts below find those captures (Rule.TextCaptures) and make the twins of the rules they call;
// the build of the Core IR marks them (core.Capture.Text), and a backend's functions may hold the
// range of the match instead of the value where only the text is read (core.Slot.Text).

// markTextCaptures sets the text captures of each rule of the program (Rule.TextCaptures) and makes
// the twins of the rules they call. A program with a #stream repetition has none: a stream parse
// counts the text of a node where text takes it.
func (c *Compiler) markTextCaptures(control *cancel.Control) {
	prog := c.Model
	for _, r := range prog.RuleList {
		control.Poll()
		if hasStream(r.Def.Expr, control) {
			return
		}
	}
	for _, r := range prog.RuleList {
		control.Poll()
		caps := c.textCaptures(r, control)
		if len(caps) == 0 {
			continue
		}
		r.TextCaptures = map[*ast.Capture]bool{}
		// In the order of the body, so that the twins get the same numbers in every build.
		for _, tc := range caps {
			r.TextCaptures[tc.capture] = true
			c.twinOf(tc.callee)
		}
	}
}

// textCapture is a text capture and the rule it calls.
type textCapture struct {
	capture *ast.Capture
	callee  *Rule
}

// textCaptures returns the captures of the rule r that are text captures, each with the rule it calls,
// in the order of r's body:
//   - r has an action, is neither value-free, a left-recursion leader nor an Operators Rule, and has
//     no #recover, so that its captures can be variables of its function;
//   - the capture is made in r's own scope, outside repetitions, other captures, inline actions and
//     attributes other than @error, @diagnostic and #ignorecase, and its expression is a call of a
//     rule without a binding level;
//   - every read of its name in r's action and in the predicates of r's body is the argument of text,
//     and every capture of that name in r is a text capture;
//   - the called rule is textRule.
func (c *Compiler) textCaptures(r *Rule, control *cancel.Control) []textCapture {
	if r.Action == nil || r.Novalue || r.Leader {
		return nil
	}
	if _, ok := r.Def.Expr.(*ast.OperatorsRule); ok {
		return nil
	}
	recovers := false
	astinspect.WalkExprControlled(r.Def.Expr, func(x ast.Expr) {
		if _, ok := x.(*ast.Recovery); ok {
			recovers = true
		}
	}, control)
	if recovers {
		return nil
	}
	cands := map[*ast.Capture]*Rule{}
	var order []*ast.Capture
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		control.Poll()
		switch e := e.(type) {
		case *ast.Capture:
			if ref, ok := e.Expr.(*ast.Ref); ok && ref.Level == "" {
				if t := c.Model.ByName[ref.Name]; t != nil && c.textRule(t) {
					cands[e] = t
					order = append(order, e)
				}
			}
		case *ast.Seq:
			for _, it := range e.Items {
				walk(it)
			}
		case *ast.Choice:
			for _, a := range e.Alts {
				walk(a)
			}
		case *ast.Optional:
			walk(e.Expr)
		case *ast.Group:
			walk(e.Expr)
		case *ast.And:
			walk(e.Expr)
		case *ast.Attributed:
			for _, a := range e.Attrs {
				if !(a.Pragma && a.Name == "ignorecase") && !(!a.Pragma && (a.Name == "error" || a.Name == "diagnostic")) {
					return
				}
			}
			walk(e.Expr)
		}
	}
	walk(r.Def.Expr)
	if len(cands) == 0 {
		return nil
	}
	reads, texts := map[string]int{}, map[string]int{}
	count := func(t ast.ActionExpr) {
		astinspect.WalkAction(t, func(x ast.ActionExpr) {
			control.Poll()
			switch x := x.(type) {
			case *ast.CaptureRef:
				if !x.Param {
					reads[x.Name]++
				}
			case *ast.Call:
				if x.Func == "text" && len(x.Args) == 1 {
					if ref, ok := x.Args[0].(*ast.CaptureRef); ok && !ref.Param {
						texts[ref.Name]++
					}
				}
			}
		})
	}
	count(r.Action)
	walkOwnPredicates(r.Def.Expr, count, control)
	// A name is kept only if every capture of it in r is a candidate: its slot then holds a range
	// wherever it is set.
	other := map[string]bool{}
	astinspect.WalkExprControlled(r.Def.Expr, func(x ast.Expr) {
		if cp, ok := x.(*ast.Capture); ok && cands[cp] == nil {
			other[cp.Name] = true
		}
	}, control)
	var out []textCapture
	for _, cp := range order {
		if reads[cp.Name] == texts[cp.Name] && !other[cp.Name] {
			out = append(out, textCapture{cp, cands[cp]})
		}
	}
	return out
}

// textRule reports whether the value of a call of the rule t is a string node of exactly its match
// whose text is the input of the match's range, and its value-free twin matches the same input with
// the same calls, units and expectations in every parse but a Document's: t has no action and may
// have a twin (TwinOK), is never memoized outside Documents (Transient), is not a leader, cannot
// insert a token (Missing), has no declared type or a named string node type, and its body is
// span-valued (SpanValued).
func (c *Compiler) textRule(t *Rule) bool {
	if !t.TwinOK || !t.Transient || t.Leader || t.Missing || t.Novalue {
		return false
	}
	if t.Def.Type != nil {
		n, ok := c.Model.Checker().RuleNodeType(t.Def)
		if !ok || n.Value != types.TyString || len(n.Caps) > 0 {
			return false
		}
	}
	return SpanValued(t.BodyExpr(), func(name string) bool {
		r := c.Model.ByName[name]
		return r == nil || r.Missing
	})
}

// SpanValued reports whether the value of the expression e is one string node of exactly its match,
// whose text is the input of the match's range, so that it is a function of the start and end of the
// match. That holds for a literal (also case-insensitive), a character class, ".", a choice of those,
// and an #atomic expression without a capture. An expression that can insert a token is not
// span-valued: it contains a #missing literal, or an #atomic of it calls a rule that can reach one
// (missing reports such a rule by name, and an unknown one), since the value of an inserted literal is
// not the input of its range. Such an expression matches the same input with the same events whether
// or not it builds its value: its only calls are inside #atomic, which evaluates them without values
// in either case.
func SpanValued(e ast.Expr, missing func(name string) bool) bool {
	switch e := e.(type) {
	case *ast.Literal, *ast.CharClass, *ast.Any:
		return true
	case *ast.Group:
		return SpanValued(e.Expr, missing)
	case *ast.Choice:
		for _, a := range e.Alts {
			if !SpanValued(a, missing) {
				return false
			}
		}
		return len(e.Alts) > 0
	case *ast.Attributed:
		// #ignorecase has set IgnoreCase on the literals of its expression and changes no value.
		for _, a := range e.Attrs {
			if !a.Pragma || a.Name != "ignorecase" {
				return false
			}
		}
		return SpanValued(e.Expr, missing)
	case *ast.Atomic:
		return !mayInsert(e.Expr, missing) && !HasCaptures(e.Expr)
	}
	return false
}

// mayInsert reports whether e contains a #missing literal or calls a rule that can reach one.
func mayInsert(e ast.Expr, missing func(name string) bool) bool {
	found := false
	astinspect.WalkExpr(e, func(x ast.Expr) {
		switch x := x.(type) {
		case *ast.Attributed:
			for _, a := range x.Attrs {
				if a.Name == "missing" {
					found = true
				}
			}
		case *ast.Ref:
			if missing(x.Name) {
				found = true
			}
		}
	})
	return found
}
