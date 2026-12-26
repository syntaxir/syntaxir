package print

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// Resumable forms of the generated functions (design record 094).
//
// The plan marks the functions of the rules on a cycle of calls that call a rule of their own cycle
// (flowplan.Resumable). The Node, typed and recognizer tables print, beside the plain form of each such
// function, its resumable form (ResumableFunc): a frame type whose Step runs the function and
// suspends at each call of a rule of its cycle, pushing the resumable form of that call on the
// parser's frame stack (DeepCall, DeepInvokePlain): the library's call protocol, of which the
// generated call wrappers are specializations. The table entry of the rule takes a frame of it
// (Rule.Deep, OperatorsRuleLine.MDeep, OperatorsRule.SkipDeep and their typed forms), which the
// library runs past the threshold of the nesting, and a wrapper that calls a body directly leaves the
// call to the library there (deepHandover); below it the plain forms run on the goroutine stack. The
// frames of each frame type come from a stack of the parser's own, by the index the generator gives
// the type (DeepTake, DeepGive) for the package, which a variable of its own names (DeepOwner): a pooled
// parser that parses for another package drops the stacks of the one before.

// deepOn reports whether the table being printed gives its resumable functions a resumable form: every
// table but the Node table of a typed-only build, whose methods the generator discards.
func (g *Generator) deepOn() bool { return !(g.Table == "rules" && g.typedOnly) }

// deepForm prints the resumable form of the lowered function l, whose plain form the printer p
// printed, if the plan marked it resumable (prim.Attrs.Resumable), and returns the name of the function
// that takes a frame of it, or "" if it has none. The take has the signature of Rule.Deep if ruleBody,
// otherwise that of OperatorsRuleLine.MDeep and OperatorsRule.SkipDeep. A plain form that the
// generator shares between rules (name, if not empty) shares its resumable form too.
func (g *Generator) deepForm(p *primPrinter, l *execdata.Lowered, name string, ruleBody bool) string {
	if !g.deepOn() || !prim.AttrsOf(l.Func).Resumable {
		return ""
	}
	if take, ok := g.deepTakes[name]; ok && name != "" {
		return take
	}
	fn := entryFunc(l.Func)
	idx := g.deepFrames
	g.deepFrames++
	if g.deepOwner == "" {
		// The names of the resumable forms are numbered apart from Generator.Name, so that printing
		// them leaves the names of the rest of the parser as they are.
		g.deepOwner = "deepOwner"
		fmt.Fprintf(&g.Methods, "// %s names the frame stacks of this package's resumable functions (DeepTake).\nvar %s DeepOwner\n\n", g.deepOwner, g.deepOwner)
	}
	frame, take := fmt.Sprintf("deepFrame%d", idx), fmt.Sprintf("deepTake%d", idx)
	g.deepFrameTypes = append(g.deepFrameTypes, frame)
	t := *p.execTarget()
	t.Params = "p *" + g.recv()
	t.Handle = func(n string) string { return p.goType(prim.TypeOf(code.THandle(n))) }
	// The locals of the frame have the types that the plain form gives them, static ones included.
	t.Type = func(x code.Type) string { return p.varType(l.Module, x) }
	// places returns the places that a return stores the results in, one per result type. A typed
	// result (a static or a range type) is held in DeepTV as any.
	places := func(ts []code.Type) []string {
		out := make([]string, len(ts))
		for i, x := range ts {
			switch {
			case typedResult(x):
				out[i] = "p.DeepTV"
			case prim.TypeOf(x) == prim.TypeValue:
				out[i] = g.pick("p.DeepV", "p.DeepTV")
			case prim.TypeOf(x) == prim.TypeBool:
				out[i] = "p.DeepOK"
			default:
				if g.PrintErr == nil {
					g.PrintErr = fmt.Errorf("internal error: the resumable form of %s has a result of type %s, which the parser has no place for", l.Func.Name, x)
				}
				out[i] = "_"
			}
		}
		return out
	}
	// reads returns the expressions that a resumed call reads its results from, given the types of the
	// places that take them: a typed result is asserted to its type.
	reads := func(ts []code.Type) []string {
		out := places(ts)
		for i, x := range ts {
			if typedResult(x) {
				out[i] = fmt.Sprintf("p.DeepTV.(%s)", p.varType(l.Module, x))
			}
		}
		return out
	}
	r := &Resumable{
		Frame: frame,
		Suspends: func(c *code.Call) bool {
			return c.Fn == nil && c.Callee == prim.OpCallRule && g.deepCall(c.Imm.(prim.RuleCall).Rule)
		},
		Push: func(c *code.Call, _ []string) string {
			x := c.Imm.(prim.RuleCall)
			return g.deepCallText(g.RuleOf(x.Rule), x.Level)
		},
		Results: func(c *code.Call, ts []code.Type) []string {
			// A place that is not a local of the frame (a discarded result or a register) has the zero
			// Type, and takes the type of the result from the signature of the callee.
			out := slices.Clone(ts)
			for i, x := range l.Module.Op(c.Callee).Results {
				if i < len(out) && out[i].Kind == code.KInvalid {
					out[i] = x
				}
			}
			return reads(out)
		},
		ReadIf: func(_ *code.Call, t code.Type) string {
			if typedResult(t) {
				return "p.DeepOK"
			}
			return ""
		},
		Return:  places(fn.Results),
		Release: fmt.Sprintf("DeepGive[%s](%s, %d)", frame, g.pick("p", "p.Parser"), idx),
	}
	src, err := ResumableFunc(l.Module, fn, &t, r)
	if err != nil {
		if g.PrintErr == nil {
			g.PrintErr = fmt.Errorf("internal error: the resumable form of %s: %v", l.Func.Name, err)
		}
		return ""
	}
	g.Methods.WriteString(src + "\n")
	params := "p *" + g.recv()
	if ruleBody {
		params += ", _ int"
	}
	fmt.Fprintf(&g.Methods, "// %s takes a frame of %s.\nfunc %s(%s) Frame[*%s] { return DeepTake[%s](%s, &%s, %d) }\n\n", take, frame, take, params, g.recv(), frame, g.pick("p", "p.Parser"), g.deepOwner, idx)
	if name != "" {
		if g.deepTakes == nil {
			g.deepTakes = map[string]string{}
		}
		g.deepTakes[name] = take
	}
	return take
}

// typedResult reports whether t is a typed result of a rule (design record 102): a static or a range type,
// which a resumable form holds in Parser.DeepTV as any and its caller reads back with its type.
func typedResult(t code.Type) bool { return t.Kind == code.KStatic || t.Kind == code.KRange }

// entryFunc returns the function f as one that returns its value and whether it matched, as a framed
// function does. A local function (one that is not framed) leaves the block of its body
// (prim.Attrs.Fail) on failure and runs to the end of the block on success, with its value in its entry
// variable Result; its plain form prints inside a method of the rule, which declares that variable,
// sets the entry variable Start to the position and returns. Its resumable form runs as the table
// entry of the rule, whose caller owns the nesting and the rollback of a failure as for the body of
// the rule (Rule.Body). So the function returned sets Start if it reads it, and returns Result and
// true at the end of the block, and the zero of its type and false after it.
func entryFunc(f *code.Func) *code.Func {
	a := prim.AttrsOf(f)
	if a.Frame {
		return f
	}
	c := code.CloneFunc(f)
	// The value has the type of the entry variable Result, as in the plain form (execFlatRule): a value,
	// or the static or range type that typed lowering gives a typed rule (design record 102).
	vt := code.THandle(prim.TValue)
	for _, v := range f.Locals {
		if a.Result != "" && v.Name == a.Result {
			vt = v.Type
		}
	}
	value, fail := code.Expr(code.Null(vt)), code.Expr(code.Null(vt))
	if vt.Kind != code.KHandle {
		// A static type has no constant (code.Const), so the failure returns a local that nothing
		// sets, which holds the zero of the type from the entry of the function.
		zero := zeroLocal(c, a.Result)
		c.Locals = append(c.Locals, code.Param{Name: zero, Type: vt})
		fail = code.L(zero)
	}
	if a.Result != "" {
		value = code.L(a.Result)
	}
	c.Results = []code.Type{vt, code.TBool}
	if a.Start != "" && reads(c.Body.Stmts, a.Start) {
		set := &code.Set{Dst: []code.Place{{Name: a.Start}}, Values: []code.Expr{code.R(prim.Pos)}}
		c.Body.Stmts = append([]code.Stmt{set}, c.Body.Stmts...)
	}
	c.Body.Stmts = append(c.Body.Stmts, &code.Return{Values: []code.Expr{value, code.BoolC(true)}})
	c.Body = &code.Block{Stmts: []code.Stmt{c.Body, &code.Return{Values: []code.Expr{fail, code.BoolC(false)}}}}
	return c
}

// zeroLocal returns a name for a new local of f, after base, that no local or parameter of f has.
func zeroLocal(f *code.Func, base string) string {
	taken := map[string]bool{}
	for _, v := range f.Params {
		taken[v.Name] = true
	}
	for _, v := range f.Locals {
		taken[v.Name] = true
	}
	name := base + "Zero"
	for i := 1; taken[name]; i++ {
		name = fmt.Sprintf("%sZero%d", base, i)
	}
	return name
}

// deepCall reports whether a call of the rule id in a resumable function of the rule being printed
// suspends: a call of a rule of its own cycle of calls whose table entry has a resumable form. A call
// of another rule adds a nesting bounded by the longest chain of the components of the call graph, and
// a rule of the cycle without a resumable form runs no call back into the cycle (flowplan.Resumable:
// its code follows no cycle, as after an alternative that cannot fail), so both stay on the goroutine
// stack.
func (g *Generator) deepCall(id int) bool {
	m := g.Core()
	return m.Rules[id].Policy.Rec && m.SCC[id] == m.SCC[g.Cur.ID] && g.deepRuleForm(g.RuleOf(id))
}

// deepCallText returns the statement that pushes the resumable form of the call of the rule r at
// Operators Rule level min, as ruleCall calls it: the unmemoized call of a plain rule
// (Parser.DeepInvokePlain), and the call protocol otherwise (Parser.DeepCall). The direct calls of a
// step rule and of the left call make the events of Call (StepCall, LeftAnswer), so the resumable form
// takes Call. A call through a wrapper runs the callee's table entry, which must then have a body or a
// resumable form.
func (g *Generator) deepCallText(r *common.Rule, min int) string {
	wrapper := g.callWrapper(g.Table, r)
	if wrapper && !g.slotReached(r) && !g.deepRuleForm(r) && g.PrintErr == nil {
		g.PrintErr = fmt.Errorf("internal error: a resumable call of %s, whose table entry has neither a body nor a resumable form", r.Name)
	}
	entry := fmt.Sprintf("%s[%d]", g.tableVar(), r.ID)
	if !g.documentTable() && g.Plain(r) {
		return fmt.Sprintf("p.DeepInvokePlain(%s, %d)", entry, min)
	}
	return fmt.Sprintf("p.DeepCall(%s, %d)", entry, min)
}

// deepRuleForm reports whether the table entry of the rule r has a resumable form (Rule.Deep): the
// resumable body of a rule, or the Operators Rule of a rule on a cycle of calls.
func (g *Generator) deepRuleForm(r *common.Rule) bool {
	if !g.deepOn() {
		return false
	}
	if g.operatorsRuleOf(r) != nil {
		return g.Core().Rules[r.ID].Policy.Rec
	}
	l, ok := execdata.Func(g.table, plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	return ok && prim.AttrsOf(l.Func).Resumable
}

// deepHandover returns the statement that begins a wrapper of the rule r that calls its body, or its
// flat function, directly and counts the unit of the call: past the threshold the wrapper leaves the
// call to the library's call protocol, which runs the resumable form on the frame stack and makes the
// events that the wrapper makes, as the resumable call of r does (deepCallText). It is empty for a
// rule without a resumable form. value is the Go type of the value that the wrapper returns.
func (g *Generator) deepHandover(r *common.Rule, value string) string {
	if !g.deepRuleForm(r) {
		return ""
	}
	call := "Call"
	if !g.documentTable() && g.Plain(r) {
		call = "InvokePlain"
	}
	if value == g.valType() {
		return fmt.Sprintf("\tif p.DeepPast() {\n\t\treturn p.%s(%s[%d], 0)\n\t}\n", call, g.tableVar(), r.ID)
	}
	// The library holds the value of a rule whose value has a static type (design record 102) as the
	// runtime does, and the value of a match has the static type.
	zero := "nil"
	if value == stackRange {
		zero = stackRange + "{}"
	}
	return fmt.Sprintf("\tif p.DeepPast() {\n\t\tv, ok := p.%s(%s[%d], 0)\n\t\tif !ok {\n\t\t\treturn %s, false\n\t\t}\n\t\treturn v.(%s), true\n\t}\n", call, g.tableVar(), r.ID, zero, value)
}

// deepEntry returns the statement of the init function that sets the resumable form of the rule r in
// its table entry, if it has one; take is the take of its resumable body.
func (g *Generator) deepEntry(r *common.Rule, take string) string {
	entry := fmt.Sprintf("%s[%d]", g.tableVar(), r.ID)
	if g.operatorsRuleOf(r) != nil {
		if !g.deepRuleForm(r) {
			return ""
		}
		return fmt.Sprintf("\t%s.Deep = func(p *%s, min int) Frame[*%s] { return p.DeepOperatorsRuleParse(%s, min) }\n", entry, g.recv(), g.recv(), entry)
	}
	if take == "" {
		return ""
	}
	return fmt.Sprintf("\t%s.Deep = %s\n", entry, take)
}
