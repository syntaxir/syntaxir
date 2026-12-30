package print

import (
	"fmt"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	rprogram "syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Typed Go rules printed from Exec IR.
//
// The typed rules are built as Core IR, planned (flowplan.PlanTyped, with the program) and lowered as one
// module with the rest of the table by the pipeline of the compilation, and printed from Exec IR here. The
// rules that flowlower.LocalRule accepts are flat functions, printed into the flat rule that typedCall
// and flatMethod wrap. The bodies of left-recursion leaders and of rules that recover, and the lines of
// Operators Rules, are framed functions, printed into the matcher methods that the library calls under
// the frames it owns (finishFrameBody). A rule that the plan leaves out is reported as an error
// (Unprintable): no table has another route.
//
// The printer follows reachability: a statement at an unreachable point is left out and its text is
// not formed, so it declares none of the package variables (literals, expectations, class tables,
// shapers, scopes) that it would name, and the names of the others do not depend on it. A variable that no printed statement
// reads is not declared and its assignments are left out (flowVars); one that must stay is assigned to the
// blank identifier on the first line.

// typedRuleFunc prints the rule r from Exec IR as a flat rule, the flat function of the typed table's
// plan (flowplan.PlanTyped), or returns nil if the plan has none for r.
func (g *Generator) typedRuleFunc(r *common.Rule) *flatRule {
	if !g.typed() {
		return nil
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	if !ok || spec.Form != lowerdata.Flat {
		return nil
	}
	l := g.planned(spec.Key)
	g.Cur = r
	// The body may return for the rule's call only if the call does nothing between the value and its return
	// (flatMethod), which includes giving back the frames that the body took and the end of the threshold policy
	// (thresholdFolded).
	_, rewind := g.frameMarks(r)
	returns := flatExit(r, prim.AttrsOf(l.Func).Binds) == "" && rewind == "" && !g.Core().Rules[r.ID].Policy.Threshold
	return g.execFlatRule(newPrimPrinter(g, false, l), l, returns)
}

// frameBody prints the body of the typed rule r from Exec IR as the matcher of its frame body, the
// framed function of the typed table's plan (flowplan.PlanTyped), or returns "" if the plan has none for
// r.
func (g *Generator) frameBody(r *common.Rule, scope *check.Scope) string {
	if !g.typed() {
		return ""
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	if !ok || spec.Form != lowerdata.Frame {
		return ""
	}
	l := g.planned(spec.Key)
	if prim.AttrsOf(l.Func).Node {
		panic("internal error: a typed rule is lowered with the options of the Node tables")
	}
	g.Cur = r
	return g.framedFunc(l, spec.Slots, scope, r.Name+" ("+typedFrameComment(r)+")", true)
}

// nodeFrameBody prints the body of the rule r of the Node or recognizer table from Exec IR as
// the matcher of its frame body, the framed function spec of the table's plan (flowplan.Plan): a rule
// whose Core body is a framed body and whose action reads only captures of the frame. The library
// owns depth, memo, frame, action and finish.
func (g *Generator) nodeFrameBody(r *common.Rule, spec *plandata.FuncSpec, scope *check.Scope) string {
	l := g.planned(spec.Key)
	if !prim.AttrsOf(l.Func).Node {
		panic("internal error: a Node rule is lowered with the options of the typed table")
	}
	g.Cur = r
	return g.framedFunc(l, spec.Slots, scope, r.Name+" (Node body inlined)", true)
}

// streamBodyFunc prints the body of the start rule r of ParseStream from Exec IR as the matcher of its
// frame body, the function of the plan of the Node table that delivers the elements of its #stream
// repetition (plandata.StreamBody), or returns "" if the plan has none. The capture layout of the printed
// body must be the batch body's, which the action addresses by slot.
func (g *Generator) streamBodyFunc(r *common.Rule, scope *check.Scope) string {
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.StreamBody, Rule: r.ID})
	if !ok {
		return ""
	}
	l := g.planned(spec.Key)
	g.Cur = r
	return g.framedFunc(l, spec.Slots, scope, r.Name+" (stream body)", true)
}

// operatorsRuleBody prints the line of the Operators Rule g.cur whose use in the table is k from
// Exec IR, the function that the table's plan holds for k (flowplan.Plan, flowplan.PlanTyped), or
// returns "" if the plan has none. Whether the line builds its value is the plan's, which reads it
// from the line's Core IR (core.OpLine.Want).
//
// In the typed table every line is printed from Exec IR, as in the Node and recognizer tables (a line with
// recovery builds its error node with NewErrorNode there). Nothing needs a check. The lines of an Operators
// Rule have no projected repetitions (ruleProjections gives none for one), so Core IR and the tables agree
// on the shape of every capture, and the checker lets an action name only captures of its line.
func (g *Generator) operatorsRuleBody(k plandata.Key, scope *check.Scope) string {
	spec, ok := g.plan.Func(k)
	if !ok {
		return ""
	}
	l := g.planned(k)
	comment := " (typed OperatorsRule body inlined)"
	if !g.typed() {
		comment = " (OperatorsRule body inlined)"
		if g.hooks.OperatorsRoute != nil && !g.Traced {
			g.hooks.OperatorsRoute(g.Table, g.Cur)
		}
	}
	return g.framedFunc(l, spec.Slots, scope, g.Cur.Name+comment, false)
}

// valueLine prints the operand line of the use k of an Operators Rule that the plan lowers as a flat
// function (plandata.Unit.OperandValues) and returns its name: a function that matches the line with
// its captures in locals, evaluates the line's action in place and returns the value of the line. It
// leaves the position, the recovered errors and the variable environment of a failed match to its
// caller, which returns to the backtracking point of the line, and keeps the bindings of a match, as
// a framed line does.
func (g *Generator) valueLine(k plandata.Key) string {
	l := g.planned(k)
	d := g.execFlatRule(newPrimPrinter(g, false, l), l, true)
	var b strings.Builder
	var vs []dvar
	if d.start {
		vs = append(vs, dvar{"start", "int"})
	}
	if d.succeed {
		vs = append(vs, dvar{"v", g.resultType(d)})
	}
	if d.ctx {
		vs = append(vs, dvar{"c", "*TActCtx"})
	}
	b.WriteString(varLinesExcept(append(vs, d.vars...), d.dead, d.quiet))
	if d.start {
		b.WriteString("\tstart = p.Pos\n")
	}
	b.WriteString(d.body)
	if d.succeed {
		b.WriteString("\treturn v, true\n")
	}
	if d.fail {
		zero := "nil"
		if d.static == stackRange || d.str != "" {
			zero = d.static + "{}"
		}
		b.WriteString("fail:\n\treturn " + zero + ", false\n")
	}
	if t := resultOf(l.Func); t.Kind == code.KStatic || t.Kind == code.KStr {
		g.lineTypes[k.Line] = t
	}
	name, shared := g.MethodName(g.recv()+"/"+g.resultType(d)+"/line", b.String())
	if !shared {
		fmt.Fprintf(&g.Methods, "// %s (operand line %d of the Operators Rule, body inlined)\nfunc %s(p *%s) (%s, bool) {\n%s}\n\n", g.Cur.Name, k.Line, name, g.recv(), g.resultType(d), b.String())
	}
	return name
}

// operatorsRuleOf returns the Core IR of the Operators Rule r, or nil if no table is being printed
// (common.Generator.Exec): every table prints the lines of an Operators Rule from its functions
// (operatorsRuleBody decides each line).
func (g *Generator) operatorsRuleOf(r *common.Rule) *core.OperatorsRule {
	if g.Exec == nil {
		return nil
	}
	o, _ := g.Core().Rules[r.ID].Body.(*core.OperatorsRule)
	return o
}

// framedFunc prints the framed function f, whose capture scope has the slots, as a matcher method
// with the comment, as finishFrameBody does, and sets scope to its capture scope. A rule body (ruleBody)
// has the signature of the Body field of the rule table (see bodyMethod).
func (g *Generator) framedFunc(l *execdata.Lowered, slots []core.Slot, scope *check.Scope, comment string, ruleBody bool) string {
	return g.execFramed(newPrimPrinter(g, true, l), l, slots, scope, comment, ruleBody)
}

// planned returns the function of the use k in the module of the table, which the compilation lowered: the
// plan holds it, since the printer asks only for the functions of the plan.
func (g *Generator) planned(k plandata.Key) *execdata.Lowered {
	l, ok := execdata.Func(g.table, k)
	if !ok {
		panic(fmt.Errorf("internal error: the plan of table %s has no function %+v", g.Table, k))
	}
	return l
}

func goType(t prim.Type) string {
	return [...]string{prim.TypeInt: "int", prim.TypeBool: "bool", prim.TypeRune: "rune", prim.TypeValue: "any",
		prim.TypeEnv: "*Env", prim.TypeExpMark: "ExpMark", prim.TypeExpIDs: "[]ExpID", prim.TypeVals: "[]any",
		prim.TypeCtx: "*TActCtx", prim.TypeMark: "Mark", prim.TypeFrame: "*TCaptureFrame", prim.TypeError: "*SyntaxError", prim.TypeRun: "*TRunState"}[t]
}

// goType returns the Go type of a variable of the function printed: the types of the Node library
// where the printer writes its code, otherwise those of the typed library.
func (p *primPrinter) goType(t prim.Type) string {
	if p.untyped() {
		switch t {
		case prim.TypeValue:
			return "*StoredNode"
		case prim.TypeVals:
			return "[]*StoredNode"
		case prim.TypeFrame:
			return "*CaptureFrame"
		case prim.TypeRun:
			return "*RunState"
		}
	}
	return goType(t)
}

// varType returns the Go type of a variable of the Code IR type t of a function of the module m.
func (p *primPrinter) varType(m *code.Module, t code.Type) string {
	switch {
	case t.Kind == code.KStatic:
		return p.g.staticType(m, t.Handle)
	case t.Kind == code.KMark:
		return "int"
	case t.Kind == code.KRange:
		return stackRange
	case t.Kind == code.KStr && m.Static(t.Handle).String:
		return strType
	case t.Kind == code.KStr:
		return p.g.typedGen.joinReg(m, t.Handle, p.g.staticType(m, t.Handle))
	case t == code.THandle(tval.TScratch):
		return "*tslabs"
	}
	return p.goType(prim.TypeOf(t))
}

// primPrinter prints the body of an Exec IR function as the statements of a flat rule or, if
// frame, of a matcher method.
type primPrinter struct {
	g     *Generator
	fn    *code.Func
	frame bool
	// document reports that the function is lowered for Documents (prim.Attrs.Document): its in-place reads
	// are guarded by p.Document == nil, so that a Document parse reads through the recording primitives.
	document bool
	b        strings.Builder
	// names holds the package variables of the capture names of scopes, declared on first use
	// unless a DeclareNames statement declares them.
	names map[*prim.Names]string
	// pre holds the statements the expression printed last needs before it: those of the action expression of an Eval.
	pre string
	// returned is the operation that makes the function's result of the offsets of a match in the last statement of
	// its body, if the function returns the result right after it, and nil otherwise (TypedGen.strReturn).
	returned *code.Call
	// sizedCells holds the calls of newMatch whose cells keep the width of their range, once traced is set (sized).
	sizedCells map[*code.Call]bool
	traced     bool
}

// newPrimPrinter returns a printer of the lowered function l, a matcher of a frame if frame, with the
// lowering options of l, which its attributes hold.
func newPrimPrinter(g *Generator, frame bool, l *execdata.Lowered) *primPrinter {
	a := prim.AttrsOf(l.Func)
	return &primPrinter{g: g, fn: l.Func, frame: frame, document: a.Document, names: map[*prim.Names]string{}}
}

// scopeNames returns the package variable of the capture names n, naming it on first use.
func (p *primPrinter) scopeNames(n *prim.Names) string {
	if name, ok := p.names[n]; ok {
		return name
	}
	name := p.g.Name("scope")
	p.names[n] = name
	if !n.Declared {
		p.declare(n)
	}
	return name
}

func (p *primPrinter) declare(n *prim.Names) {
	fmt.Fprintf(&p.g.Vars, "var %s = %s\n", p.names[n], goStrings(n.List))
}

// untyped reports whether the printer writes the Node library's code (the Node and recognizer tables).
func (p *primPrinter) untyped() bool { return !p.g.typed() }

// matcher returns the parser whose methods match literals: the embedded Node parser of a typed
// parser, or the Node parser itself.
func (p *primPrinter) matcher() string {
	if p.untyped() {
		return "p"
	}
	return "p.Parser"
}

// helper names the library method that the printed code calls on the parser the body runs on: the
// typed parser's embedded parser is not renamed.
func (p *primPrinter) helper(name string) string {
	if !p.untyped() {
		if p.g.Logical && logicalHelperName(name) {
			return name + "Logical"
		}
		return name
	}
	return p.g.helper(name)
}

// write writes s.
func (p *primPrinter) write(s string) { p.b.WriteString(s) }

// expectHelper names the library method that records an expectation.
func (p *primPrinter) expectHelper() string {
	return p.g.helper("Expect")
}

// peekText returns the read of the next character into the places ch, size and ok.
func (p *primPrinter) peekText(ch, size, ok string) string {
	if p.g.Traced {
		// A traced body runs only in an observed parse, which records every read.
		return fmt.Sprintf("%s, %s, %s = p.%s()\n", ch, size, ok, p.g.helper("Peek"))
	}
	if !p.g.directRead() {
		if p.g.Ordinary {
			return fmt.Sprintf("%s, %s, %s = p.PeekOrdinary()\n", ch, size, ok)
		}
		return fmt.Sprintf("%s, %s, %s = p.Peek()\n", ch, size, ok)
	}
	// The read of an ASCII character in place is printed here, with the library's read as its
	// fallback. A library method that holds both is past the compiler's inlining budget: the test of
	// the end of the input, the test for ASCII and the call of the fallback cost more than a
	// function that inlines may.
	guard, fallback := "p.Pos < len(p.Src) && p.Src[p.Pos] < 0x80", "Peek"
	switch {
	case p.g.Ordinary:
		// An ordinary parse records no examined range.
		fallback = "PeekOrdinary"
	case p.document:
		// The read in place leaves a Document's examined range to Peek.
		guard = "p.Document == nil && " + guard
	}
	return fmt.Sprintf("if %s {\n%s, %s, %s = rune(p.Src[p.Pos]), 1, true\n} else {\n%[2]s, %[3]s, %[4]s = p.%[5]s()\n}\n", guard, ch, size, ok, fallback)
}

// directRead reports whether the read that the printer prints next is read in place: DirectReads is
// on and the read, a site of its own, is decided so (Params.Decide).
func (g *Generator) directRead() bool {
	if !g.params.DirectReads {
		return false
	}
	g.reads++
	return g.Params.Decide(DirectReads, directRead(g.reads))
}

// fixedExpNames names the expectations of the library that every parser has, by ID.
var fixedExpNames = []string{"IdAny", "IdBeginInput", "IdEndInput", "IdBeginLine", "IdEndLine"}

// exp returns the Go expression of the expectation id: the name of a fixed one, otherwise its ID
// in the parser's table.
func (p *primPrinter) exp(id prim.ExpID) string {
	if int(id) < len(fixedExpNames) {
		return fixedExpNames[id]
	}
	return strconv.Itoa(int(p.desc(id)))
}

// desc returns the ID in the parser's table of the expectation id of the module.
func (p *primPrinter) desc(id prim.ExpID) rprogram.ExpID { return p.g.Desc(p.g.Tables().Exp(id)) }

// class returns the class id of the module.
func (p *primPrinter) class(id prim.ClassID) prim.Class { return p.g.Tables().Class(id) }

// grammarClass returns the character class expression of the class c.
func grammarClass(c prim.Class) *ast.CharClass {
	e := &ast.CharClass{Negated: c.Negated}
	for _, r := range c.Ranges {
		e.Ranges = append(e.Ranges, ast.CharRange{Lo: r.Lo, Hi: r.Hi})
	}
	return e
}

// reject returns the condition under which the code point in the variable ch is not in the class.
func (p *primPrinter) reject(c prim.Class, ch string) string {
	cond := classReject(grammarClass(c))
	if ch != "ch" {
		cond = chIdent.ReplaceAllString(cond, ch)
	}
	return cond
}

// shaper returns the package variable that holds the shaper of the shape.
func (p *primPrinter) shaper(sh prim.Shape) string {
	return p.g.shaperOf(fmt.Sprintf("Shaper{Elems: %v, K: %d, Mode: %d, Tuple: %v, Shared: %v}", sh.Elems, sh.K, sh.Mode, sh.Tuple, sh.Shared))
}

// staticValues returns how the functions of the Operators Rule r, whose Core IR is co, hold the values of the rule
// in registers of its static type, or nil if they hold the values of the runtime: every operand line returns its
// value in the type (valueLine), which for a held join is the offsets form. It prints the function that applies the
// operators and the one that reads where the range of a value starts: a field of a struct, selected over the
// members of a join; the start of the match cell, where a memo entry handed out the value that a register of a
// held join holds; or the position of the offsets that the register holds.
func (g *Generator) staticValues(r *common.Rule, co *core.OperatorsRule) *StaticValues {
	static, ok := g.lineTypes[0]
	if !ok {
		return nil
	}
	for i := range co.Operands {
		if g.lineTypes[i] != static {
			g.Unprintable("the Operators Rule " + g.Cur.Name + ", whose operand lines return values of different forms")
			return nil
		}
	}
	m := g.table.Module.Module()
	suffix := fmt.Sprintf("%s%d", exportName(g.IRTable()), r.ID)
	typ := g.staticType(m, static.Handle)
	if static.Kind == code.KStr {
		typ = g.typedGen.joinReg(m, static.Handle, typ)
	}
	v := &StaticValues{Type: typ, Apply: "operatorsApply" + suffix, Start: "operatorsStart" + suffix,
		static: static.Handle, held: static.Kind == code.KStr}
	var b strings.Builder
	fmt.Fprintf(&b, "// %s: the position at which the range of the value v starts.\nfunc %s(p *TParser, v %s) int {\n", g.Cur.Name, v.Start, v.Type)
	x := "v"
	if v.held {
		x = "v.v"
	}
	if members := m.Static(static.Handle).Members; members != nil {
		fmt.Fprintf(&b, "\tswitch x := %s.(type) {\n", x)
		for _, n := range members {
			fmt.Fprintf(&b, "\tcase %s:\n", g.staticType(m, n))
			if v.held && m.Static(n).String {
				// A nil pointer marks the offsets of a match of which no node is made (joinDecls). A memo hit
				// and a match in reader input give the cell alone, which holds the range in positions: the offsets are
				// not set there.
				b.WriteString("\t\tif x == nil {\n\t\t\tif v.c != nil {\n\t\t\t\tstart, _ := v.c.TSpan()\n\t\t\t\treturn start\n\t\t\t}\n\t\t\treturn int(p.At(int(v.start)))\n\t\t}\n")
			}
			b.WriteString("\t\treturn int(x.Span.Start)\n")
		}
		// A value that is no member of the join is one that recovery left in its place.
		fmt.Fprintf(&b, "\t}\n\tstart, _ := any(%s).(interface{ Range() (int, int) }).Range()\n\treturn start\n}\n\n", x)
	} else {
		b.WriteString("\treturn int(v.Span.Start)\n}\n\n")
	}
	g.Methods.WriteString(b.String())
	g.operatorsApply(r, co, v)
	return v
}

// resultOf returns the type of the local of the value that the function f of a rule or a line returns.
func resultOf(f *code.Func) code.Type {
	a := prim.AttrsOf(f)
	for _, p := range f.Locals {
		if a != nil && p.Name == a.Result {
			return p.Type
		}
	}
	return code.Type{}
}

// exportName returns name with its first letter in upper case.
func exportName(name string) string { return strings.ToUpper(name[:1]) + name[1:] }

// operatorsApply prints the function v.Apply of the Operators Rule r, whose Core IR is co: it applies the
// operator of the match a to the operands lhs and rhs, registers of the rule's static type, by evaluating the
// typed function of the action of the operator's line in place. The struct that the action makes has the range
// of the application, in positions: from lstart, where the left operand starts, or the operator of a prefix
// application, to the position, or to the end of a postfix operator. The operator's value is the node of its
// match, made only for an action that reads it, as the library's application makes it (OperatorsRuleBuild). The
// registers of a held join hold offsets, of which the action stores the nodes.
func (g *Generator) operatorsApply(r *common.Rule, co *core.OperatorsRule, v *StaticValues) {
	var b strings.Builder
	caps, start, at := g.caps, g.staticStart, g.staticAt
	for _, op := range co.Ops {
		fmt.Fprintf(&b, "\tcase %d:\n", op.ID)
		g.caps = map[string]string{"lhs": "lhs", "rhs": "rhs", "op": "op"}
		site := g.LineSite(op.Line)
		if v.held {
			// The action stores its operands: the node of the offsets of each that it reads is made once, here.
			_, f := g.TypedSiteFunc(site, false)
			reads := tval.Captures(f)
			for _, name := range []string{"lhs", "rhs"} {
				if _, ok := reads[name]; ok {
					fmt.Fprintf(&b, "\t\t%sv := %s(p, %[1]s)\n", name, joinHelper("Node", v.Type))
					g.caps[name] = name + "v"
				}
			}
		}
		_, typed := g.TypedSiteFunc(site, false)
		switch reads := tval.Captures(typed); {
		case op.Line.OpUnused:
		case reads["op"] == core.PlainString:
			// The action stores the operator in the plain string node type: its node is made of the offsets of the
			// match, without a match cell.
			fmt.Fprintf(&b, "\t\top := %s(p, %s{start: a.Start, end: a.End})\n", g.typedGen.strNode(core.PlainString), strType)
		default:
			b.WriteString("\t\tm := p.NewMatch(a.Start, a.End, p.Text(a.Start, a.End), true)\n\t\tm.TSetFresh(false)\n\t\top := any(m)\n")
		}
		g.staticAt = [2]string{"int32(lstart)", "p.At(p.Pos)"}
		if op.Kind == ast.Postfix {
			g.staticAt[1] = "p.At(a.End)"
		}
		stmts, res := g.typedActionStmts(site, "lstart", "")
		if v.held {
			res = v.Type + "{v: " + res + "}"
		}
		if _, f := g.TypedSiteFunc(site, false); tval.MakesResult(f) {
			b.WriteString(stmts + "\t\treturn " + res + ", lstart\n")
		} else {
			// The action may give one of its operands, which starts where it was made.
			fmt.Fprintf(&b, "%s\t\tres := %s\n\t\treturn res, %s(p, res)\n", stmts, res, v.Start)
		}
	}
	g.caps, g.staticStart, g.staticAt = caps, start, at
	fmt.Fprintf(&g.Methods, "// %s: the application of the operator of the match a to lhs and rhs, and where its range starts: at the position lstart if the action makes it.\nfunc %s(p *TParser, a *TOperatorsRuleAttempt, lhs %s, lstart int, rhs %[3]s) (%[3]s, int) {\n\tswitch a.Op.Id {\n%s\t}\n\tpanic(\"internal error: an operator of another Operators Rule\")\n}\n\n",
		g.Cur.Name, v.Apply, v.Type, b.String())
}

// operatorsDoor prints the call of the Operators Rule r that holds its values in registers of its static type
// (staticValues), whose function parse runs the rule: u<id>, which every call of the rule in the table names
// with its binding level, and which returns the register. It does what the library's call does for the rule
// (callBody): the unit of the call, the split memo door of a memoized rule (splitDoor), which only calls
// without a binding level reach (typed-rules selects no other memoized rule), and the invocation inv<id> as
// invokePlainBody runs it. The call of a threshold rule, which no binding level reaches either, keeps the
// threshold policy around the invocation (thresholdFolded). The value of the rule is that of its lines as it is.
func (g *Generator) operatorsDoor(r *common.Rule, parse string, v *StaticValues) {
	m := &g.Methods
	d := &flatRule{static: v.Type}
	if v.held {
		d.str = v.static
	}
	name, inv := g.ruleFunc("u", r.ID), g.ruleFunc(invokeFuncs, r.ID)
	fmt.Fprintf(m, "// rule %s\nfunc %s(p *TParser, min int) (%s, bool) {\n", r.Name, name, v.Type)
	memo := r.Memo && !r.Transient && !(g.inserts() && r.Missing)
	m.WriteString(g.callUnit("\tp", r))
	if memo && g.Logical && len(r.Vars) > 0 {
		fmt.Fprintf(m, "\tp.KeyUnits(%s[%d])\n", g.nodeRows(), r.ID)
	}
	if memo {
		g.splitDoor(r, d, inv+"Outer")
	}
	if g.Core().Rules[r.ID].Policy.Threshold {
		fold := g.thresholdFolded(r, d, false)
		fmt.Fprintf(m, "%s\tv, ok := %s(p, 0)\n%s\treturn v, ok\n}\n\n", fold.pre, inv, fold.post("ok"))
	} else {
		fmt.Fprintf(m, "\treturn %s(p, min)\n}\n\n", inv)
	}
	if memo {
		fmt.Fprintf(m, "// %s, called without a binding level\nfunc %sOuter(p *TParser) (%s, bool) { return %[2]s(p, 0) }\n\n", r.Name, inv, v.Type)
	}
	fmt.Fprintf(m, "// %s, called as by invokePlain\nfunc %s(p *TParser, min int) (%s, bool) {\n", r.Name, inv, v.Type)
	m.WriteString("\t" + g.saveRec(", trail") + " := " + g.saveRecValues(", len(p.Trail)") + "\n\tprevEnv, prevCut, frames := p.Env, p.Cut, p.FrameTop()\n\tp.Cut = false\n" + enterRec(r))
	fmt.Fprintf(m, "\tv, ok := %s(p, %s[%d], min)\n%s\tp.Cut = prevCut\n\tp.DropTrail(trail)\n\tif !ok {\n\t\t%s\n\t}\n\tp.Env = prevEnv\n\tp.RewindFrames(frames)\n\treturn v, ok\n}\n\n",
		parse, g.tableVar(), r.ID, leaveRec(r), g.restoreRec("start", "rec"))
}
