package execdata

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// OpensFrames reports whether the body of the rule of the table t may open capture frames besides that of
// its invocation: the lines of an Operators Rule do, and so does a body with a frame of a repetition or of
// attached captures, in the functions of the body or in one that it calls outlined. The rules that a body
// calls are not part of it: each invocation gives back the frames that its own body opens. Every printer
// decides by it which of the invocations that it prints mark the frames and give them back (frame.top,
// frame.rewind).
func OpensFrames(t *plandata.Table[code.Exec], rule int) bool {
	if _, ok := t.Index(plandata.Key{Use: plandata.OperatorsLine, Rule: rule}); ok {
		return true
	}
	seen := map[plandata.Key]bool{}
	var opens func(k plandata.Key) bool
	opens = func(k plandata.Key) bool {
		if seen[k] {
			return false
		}
		seen[k] = true
		l, ok := Func(t, k)
		if !ok {
			return true // no function to read
		}
		found := false
		code.Walk(l.Func.Body, nil, func(e code.Expr) {
			c, ok := e.(*code.Call)
			if !ok || found {
				return
			}
			switch c.Callee {
			case prim.OpNewFrame:
				found = true
			case prim.OpCallOutline:
				k, ok := t.Plan.Outlined(c.Imm.(prim.Outline).Call)
				found = !ok || opens(k)
			}
		})
		return found
	}
	if opens(plandata.Key{Use: plandata.RuleBody, Rule: rule}) {
		return true
	}
	// A streaming parser runs the stream form of the body of its start rule.
	k := plandata.Key{Use: plandata.StreamBody, Rule: rule}
	_, ok := Func(t, k)
	return ok && opens(k)
}
