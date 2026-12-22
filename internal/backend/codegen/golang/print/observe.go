package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// tracePlainWrapper is traceCallWrapper for a plain call, whose wrapper reports the evaluation.
func (g *Generator) tracePlainWrapper(r *common.Rule, name, value string) string {
	return g.traceWrapper(r, name, value, true, g.deepHandover(r, value))
}

// traceCallWrapper writes the method name, which observes a direct call of the rule r whose value has the Go
// type value, and returns the name of the body it calls. Past the deep threshold the wrapper hands the call
// over to the library's call protocol (deepHandover) before it observes anything: the library observes the
// call itself, so the body that the wrapper calls carries no handover of its own.
func (g *Generator) traceCallWrapper(r *common.Rule, name, value string, evaluated bool) string {
	return g.traceWrapper(r, name, value, evaluated, g.deepHandover(r, value))
}

// traceWrapper is traceCallWrapper with the handover that begins the wrapper: empty for a method that
// the library invokes after its own call protocol, which hands over nothing.
func (g *Generator) traceWrapper(r *common.Rule, name, value string, evaluated bool, handover string) string {
	body := name + "ObservedBody"
	eval := ""
	if evaluated {
		eval = "p.Observation.Evaluated()\n"
	}
	fmt.Fprintf(&g.Methods, `// %[1]s observes one actual direct rule call.
func %[1]s(p *%[2]s) (%[3]s, bool) {
%[7]s if p.Observation == nil { return %[4]s(p) }
 p.Observation.Enter(%[5]q, p.Pos, 0)
 h := p.ExaminedBegin()
 %[6]sv, ok := %[4]s(p)
 x := p.ExaminedEnd(h)
 p.Observation.Exit(ok, p.Pos, x)
 return v, ok
}

`, name, g.recv(), value, body, r.Name, eval, handover)
	return body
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
