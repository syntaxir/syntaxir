package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// traceCallWrapper writes the method name, which reports a direct call of the rule r to the
// observation around the call of the method it returns, name+"ObservedBody", which the caller then
// writes. The call counts no evaluation: the body counts it once the rule has taken its nesting level
// (observeEvaluated), so that a call that the nesting limit stops evaluates nothing.
func (g *Generator) traceCallWrapper(r *common.Rule, name string) string {
	body := name + "ObservedBody"
	fmt.Fprintf(&g.Methods, `// %[1]s observes one actual direct rule call.
func %[1]s(p *%[2]s) (%[3]s, bool) {
 if p.Observation == nil { return %[4]s(p) }
 p.Observation.Enter(%[5]q, p.Pos, 0)
 h := p.ExaminedBegin()
 v, ok := %[4]s(p)
 x := p.ExaminedEnd(h)
 p.Observation.Exit(ok, p.Pos, x)
 return v, ok
}

`, name, g.recv(), g.valType(), body, r.Name)
	return body
}

// observeEvaluated returns the statement that counts an evaluation of the body of a rule in the
// observation, which an observed body writes after the rule took its nesting level (enterRec), or
// nothing outside the observed pass.
func (g *Generator) observeEvaluated() string {
	if !g.Observability {
		return ""
	}
	return "	p.Observation.Evaluated()\n"
}

// traceSkip returns the report that the guard of a choice skips the alternative that begins with the
// rule call x. A guard may suppress a whole sequence or a chain of rule references; the report names
// only its first rule call site, without inventing nested calls.
func (g *Generator) traceSkip(x prim.ObservedSkip) string {
	if !g.Observability {
		return ""
	}
	return fmt.Sprintf("p.Observation.Skipped(%q, p.Pos, %d)", x.Rule, x.Level)
}
