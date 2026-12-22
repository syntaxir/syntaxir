package print

import (
	"fmt"
	"regexp"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// Flat and framed rules of the Node and recognizer tables, as the printer shapes them.
//
// A flat rule is printed from Exec IR as one function (recRuleFunc, typedRuleFunc): the declarations
// and statements of the one method that calls the rule's body, up to the rule's value, wrapped by
// flatMethod or leanRuleBody. A framed rule keeps a library frame: its body (nodeFrameBody) is
// printed from Exec IR into the matcher of the rule, but the library drives the frame, the growth of
// a left-recursion seed or the finalization of a cut or a recovery. The predicates flowlower.BodyOK
// and flowplan.RecEligible select which rules take which shape.
//
// The library runs a rule with a method per expression, captures in a frame with a trail that
// backtracking undoes, and an action evaluated in a context that reads the frame. A flat rule
// uses only the constructs that need none of that and is printed into the one method that calls it:
//
//   - The body is printed in place: an expression jumps to a label when it fails. Every variable is
//     declared at the top of the method, so each goto is legal.
//   - Captures are variables of the method; those of a repetition element with captures of its
//     own are cleared at the start of each iteration.
//   - A backtracking point (choice, optional, repetition element, !) saves the position, the
//     number of recovered errors, the variable environment if the expression binds variables,
//     and the captures the expression may set, and restores them when it fails.
//   - The action is a Go expression over the capture variables, evaluated in place.
//
// A flat rule never reads or sets p.cut (its flags are local and callees restore it), p.frame
// (callees set their own) or p.trail (callees truncate it to its length at the call), so it
// leaves them alone.
//
// Left-recursion leaders and rules that cut or recover are framed: they keep runtime growth and
// finalization, and only their expression bodies are printed in place.

// dvar is a variable that a printed function declares: its name and Go type.
type dvar struct{ Name, Typ string }

// markVar records, of the variable name of d.vars, that it is not declared (dead) or that it stays
// declared with nothing to read it (quiet).
func (d *flatRule) markVar(name string, dead bool) {
	m := &d.quiet
	if dead {
		m = &d.dead
	}
	if *m == nil {
		*m = map[string]bool{}
	}
	(*m)[name] = true
}

// varLinesExcept declares the variables vs, those of one type together (var x1, x2 int) in the order
// of the first of each type, without the variables in dead, which still give the declarations their
// order: the first variable of each type, dead or not, places the type. Separate statements need no
// alignment, unlike the lines of a var block. A declaration that declares
// a variable of quiet is followed by the statement that assigns the quiet variables of it to the blank
// identifier.
func varLinesExcept(vs []dvar, dead, quiet map[string]bool) string {
	ev := make([]Var, len(vs))
	for i, v := range vs {
		ev[i] = Var{Name: v.Name, Type: v.Typ}
	}
	return VarLines(ev, dead, quiet)
}

var chIdent = regexp.MustCompile(`\bch\b`)

// advance returns the statement that moves the position n offsets forward.
func advance(n int) string {
	if n == 1 {
		return "p.Pos++"
	}
	return fmt.Sprintf("p.Pos += %d", n)
}

// flatRule is a flat rule's printed body: the declarations and statements of the method that
// calls it, up to the rule's value in v (success falls through; failure jumps to fail).
type flatRule struct {
	vars       []dvar
	dead       map[string]bool // the variables of vars that are not declared (varLinesExcept)
	quiet      map[string]bool // the variables of vars that are declared, unread and silenced after their declaration
	body       string
	fail       bool // the body can fail (fail is jumped to)
	succeed    bool // the body can succeed
	binds      bool // the body binds variables (the environment is restored)
	start, ctx bool // the value uses start, the context c
	// static is the Go type of the rule's value if the rule returns it in its static type (design record
	// 102), and empty if it returns a value of the runtime. str is the string node type of a rule that
	// returns the offsets of its match.
	static, str string
}

// resultType returns the Go type of the value of the flat rule d, which may be nil.
func (g *Generator) resultType(d *flatRule) string {
	if d != nil && d.static != "" {
		return d.static
	}
	return g.valType()
}

// flatExit returns the statements between the value of the flat rule r and its return: they end the nesting level
// that the rule entered and, if its body binds variables (binds), restore the environment. Nothing else lies there:
// the memo, the capture frame of a caller, the observation and the position of a failed call belong to the callers of
// the method or to its failure.
func flatExit(r *common.Rule, binds bool) string {
	exit := leaveRec(r)
	if binds {
		exit += "\tp.Env = prevEnv\n"
	}
	return exit
}

// flatMethod writes the method name that calls the flat rule r: as invokePlain does if plain
// (restoring the position and the recovered errors when it fails), otherwise as invoke does. With
// call the method also counts the unit of the call (callUnit): a call site calls it directly, without
// the call protocol, and an observed parse reports the call and the evaluation there; a method without
// call is one that the method of the call runs, which reports them. With fold the method is that of
// the call of a direct threshold rule and keeps the threshold policy around the body (thresholdFolded),
// which reports the evaluation after a lookup found nothing. A text rule of the Node library, whose
// body makes no value, ends with its end (finishCall).
func (g *Generator) flatMethod(r *common.Rule, d *flatRule, name, comment string, plain, call bool, fold *thresholdFold) {
	observeBody := g.Observability && g.typed() && (!g.Plain(r) || g.directTypedDocument) && fold == nil
	if g.Observability && fold != nil {
		name = g.traceCallWrapper(r, name, g.resultType(d), false)
	} else if g.Observability && !observeBody && call {
		name = g.tracePlainWrapper(r, name, g.resultType(d))
	}
	m := &g.Methods
	fmt.Fprintf(m, "// %s, %s (body inlined)\nfunc %s(p *%s) (%s, bool) {\n", r.Name, comment, name, g.recv(), g.resultType(d))
	if fold != nil {
		m.WriteString(fold.head)
	}
	if call {
		m.WriteString(g.callUnit("\tp", r))
	}
	if observeBody {
		m.WriteString("p.Observation.Evaluated()\n")
	}
	if fold != nil {
		m.WriteString(fold.pre)
	}
	restore := plain && d.fail
	text := !g.typed() && !r.Novalue
	start, rec := d.start || restore || text && d.succeed, restore && g.recovers()
	var vs []dvar
	if start {
		vs = append(vs, dvar{"start", "int"})
	}
	if d.succeed {
		vs = append(vs, dvar{"v", g.resultType(d)})
	}
	if d.ctx {
		vs = append(vs, dvar{"c", "*TActCtx"})
	}
	if rec {
		vs = append(vs, dvar{"rec", "int"})
	}
	// A text rule restores what the call of a rule that builds its value restores (plainCall).
	missing := text && rec && g.inserts()
	if missing {
		vs = append(vs, dvar{"mm", "int"})
	}
	if d.binds {
		vs = append(vs, dvar{"prevEnv", "*Env"})
	}
	m.WriteString(varLinesExcept(append(vs, d.vars...), d.dead, d.quiet))
	switch {
	case missing:
		m.WriteString("\tstart, rec, mm = " + g.saveRecValues("") + "\n")
	case rec:
		m.WriteString("\tstart, rec = p.Pos, len(p.Recovered)\n")
	case start:
		m.WriteString("\tstart = p.Pos\n")
	}
	if d.binds {
		m.WriteString("\tprevEnv = p.Env\n")
	}
	top, rewind := g.frameMarks(r)
	if top != "" {
		m.WriteString("\tframes := p.FrameTop()\n")
	}
	m.WriteString(enterRec(r))
	m.WriteString(d.body)
	if d.succeed {
		if text {
			m.WriteString("\tv = " + g.finishCall(r, "nil") + "\n")
		}
		m.WriteString(flatExit(r, d.binds) + rewind)
		if fold != nil {
			m.WriteString(fold.post("true"))
		}
		m.WriteString("\treturn v, true\n")
	}
	if d.fail {
		m.WriteString("fail" + ":\n" + leaveRec(r))
		if missing {
			m.WriteString("\t" + g.restoreRec("start", "rec") + "\n")
		} else if rec {
			m.WriteString("\tp.Restore(start, rec)\n")
		} else if restore {
			m.WriteString("\tp.Pos = start\n")
		}
		if d.binds {
			m.WriteString("\tp.Env = prevEnv\n")
		}
		zero := "nil"
		if d.static == stackRange || d.str != "" {
			zero = d.static + "{}"
		}
		m.WriteString(rewind)
		if fold != nil {
			m.WriteString(fold.post("false"))
		}
		m.WriteString("\treturn " + zero + ", false\n")
	}
	m.WriteString("}\n\n")
}

// leanRuleBody provides the rule-table body for external entry and generic
// fallback calls. Its caller owns depth, failure rollback and the value of a text rule (Parser.Finish),
// so it adds none of them.
func (g *Generator) leanRuleBody(r *common.Rule, d *flatRule) string {
	return g.bodyMethod(r.Name+" (value-free body inlined)", g.leanRuleText(d))
}

// leanRuleText returns the text of the method body of the value-free flat rule d.
func (g *Generator) leanRuleText(d *flatRule) string {
	var b strings.Builder
	var vs []dvar
	if d.succeed {
		vs = append(vs, dvar{"v", "*StoredNode"})
	}
	b.WriteString(varLinesExcept(append(vs, d.vars...), d.dead, d.quiet))
	b.WriteString(d.body)
	if d.succeed {
		b.WriteString("return v, true\n")
	}
	if d.fail {
		b.WriteString("fail" + ":\nreturn nil, false\n")
	}
	return b.String()
}

// frameMarks returns how an invocation of the rule r that the printer writes marks the capture frames and
// gives them back, or nothing if its body opens none (execdata.OpensFrames): the first is the start of the
// declaration that saves the environment and the cut flag, which takes the mark too, and the second the
// statement that rewinds to it.
func (g *Generator) frameMarks(r *common.Rule) (top, rewind string) {
	if !execdata.OpensFrames(g.table, r.ID) {
		return "", ""
	}
	return "frames := p.FrameTop()\n\t", "\tp.RewindFrames(frames)\n"
}
