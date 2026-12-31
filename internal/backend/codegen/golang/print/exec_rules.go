package print

import (
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/exec/stores"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	irc "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// Go rules printed from the Exec stage of Code IR.
//
// The rules of every table (the typed table, the Node table and the recognizer, and the stream
// body), in the ordinary form, with budget controls and with a Document, are written at the Flow
// stage and converted to the Exec stage by the lowering of each planned table in the compilation
// (internal/driver), and printed by the Go backend of the Exec stage (print.Body), which prints the
// compositions of the library too. The primitives of grammar code are printed in place by the flow
// printer (primPrinter.op).

// execBody prints the body of the lowered function l with the primitive printer p, for a function that is
// printed whatever its body: it checks the variables (execVars) and counts the function (execCount).
func (p *primPrinter) execBody(l *execdata.Lowered) BodyResult {
	res := p.execPrint(l)
	p.execVars(l, &res)
	p.execCount()
	return res
}

// execPrint prints the body of the lowered function l with the primitive printer p.
func (p *primPrinter) execPrint(l *execdata.Lowered) BodyResult {
	return Body(l.Module, l.Func, p.execTarget(), l.Vars)
}

// execVars checks the variables of the printed body res of the lowered function l: a variable that
// the body names but that is not declared is an internal error (Generator.PrintErr). Hooks.VarsMutant and Hooks.VarsMutantUses instead leave variables
// undeclared, without the check.
func (p *primPrinter) execVars(l *execdata.Lowered, res *BodyResult) {
	if p.g.hooks.VarsMutant {
		// The locals that the body names stay undeclared.
		for _, v := range l.Vars {
			res.Stores.Dead[v] = true
		}
		return
	}
	if p.g.hooks.VarsMutantUses {
		// The locals that only the values of assignments read stay undeclared.
		hard := otherReads(l.Func.Body)
		for _, v := range l.Vars {
			if !hard[v] {
				res.Stores.Dead[v] = true
			}
		}
		return
	}
	if p.g.PrintErr == nil {
		for _, id := range freeIdents(res.Text) {
			if res.Stores.Dead[id] {
				p.g.PrintErr = fmt.Errorf("internal error: the printed body names the variable %s, which is not declared", id)
				break
			}
		}
	}
}

// execCount counts a function printed from Exec IR that the generated code includes.
func (p *primPrinter) execCount() {
	p.g.ExecFuncs++
	if p.g.ExecTables == nil {
		p.g.ExecTables = map[string]int{}
	}
	p.g.ExecTables[p.g.Table]++
}

// otherReads returns the locals that the statements of b other than assignments read, whatever
// their reachability: the reads that Hooks.VarsMutantUses keeps.
func otherReads(b *code.Block) map[string]bool {
	out := map[string]bool{}
	read := func(x code.Expr) {
		if x == nil {
			return
		}
		code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
			if l, ok := e.(*code.Local); ok {
				out[l.Name] = true
			}
		})
	}
	header := func(s *code.Set) {
		if s != nil {
			for _, x := range s.Values {
				read(x)
			}
		}
	}
	var block func(*code.Block)
	block = func(b *code.Block) {
		if b == nil {
			return
		}
		for _, st := range b.Stmts {
			switch st := st.(type) {
			case *code.Block:
				block(st)
			case *code.Loop:
				header(st.Init)
				read(st.Cond)
				header(st.Post)
				block(st.Body)
			case *code.If:
				header(st.Init)
				read(st.Cond)
				block(st.Then)
				block(st.Else)
			case *code.Let:
				read(st.Value)
			case *code.Do:
				read(st.Call)
			case *code.Assert:
				read(st.Cond)
			case *code.Return:
				for _, x := range st.Values {
					read(x)
				}
			}
		}
	}
	block(b)
	return out
}

// execTarget returns the Go implementation of the primitive operations of grammar code at the Exec
// stage, which the primitive printer prints in place (primPrinter.op).
func (p *primPrinter) execTarget() *Target {
	t := p.target()
	if h := p.g.hooks.PrimTarget; h != nil {
		return h(t, p.g.Tables(), &p.pre)
	}
	return t
}

// target returns the Go implementation of execTarget that Hooks.PrimTarget does not replace.
func (p *primPrinter) target() *Target {
	return &Target{
		Control: p.g.params.Control,
		// A logical parse charges and polls each character, so its scan loops keep their reads. The
		// stretch of a scan loop is a read in place, one site of DirectReads: off, the loop reads
		// each character with the library's read.
		Scan: func() bool {
			return p.g.Ordinary && !p.g.Traced && !p.g.Logical && p.g.directRead()
		},
		Reg: func(name string) string {
			return map[string]string{prim.Pos: "p.Pos", prim.Cut: "p.Cut"}[name]
		},
		Handle: func(name string) string { return name },
		Op:     p.op,
		Stmt: func(c *code.Call, args []string, dst []string, _ bool) (string, bool) {
			switch c.Callee {
			case prim.OpPeek:
				return strings.TrimSuffix(p.peekText(dst[0], dst[1], dst[2]), "\n"), true
			case prim.OpAppend:
				return p.appendText(c, args), true
			case tval.OpOffsets:
				if c == p.returned {
					return p.g.typedGen.strReturn(c.Imm.(tval.Offsets).Type, dst[0], args[0], args[1]), true
				}
			case prim.OpEval, tval.OpEval, tval.OpHold:
				v := p.op(c, args)
				pre := p.pre
				p.pre = ""
				assign := strings.Join(dst, ", ") + " = " + v
				if pre != "" {
					return "{ " + pre + assign + "\n}", true
				}
				return assign, true
			case prim.OpFinishMade, prim.OpFinishRead, prim.OpBox, prim.OpCtxFinish:
				// In a rule end, the operation takes the evaluation of the action, whose statements
				// come before it.
				if p.pre == "" {
					return "", false
				}
				pre := p.pre
				p.pre = ""
				return "{ " + pre + strings.Join(dst, ", ") + " = " + p.op(c, args) + "\n}", true
			}
			return "", false
		},
		Negate: func(c *code.Call, args []string) (string, bool) { return p.negate(c, args), true },
		Prec:   goPrec,
		Pure: func(c *code.Call) bool {
			switch c.Callee {
			case prim.OpStr, prim.OpMarkPos, prim.OpEnv, prim.OpFrame:
				return true
			}
			return false
		},
	}
}

// goPrec returns the precedence of the loosest binary operator of the Go expression text outside
// parentheses, or 6 for an operand.
func goPrec(text string) int {
	e, err := goparser.ParseExpr(text)
	if err != nil {
		return 0
	}
	if b, ok := e.(*goast.BinaryExpr); ok {
		return b.Op.Precedence()
	}
	return token.UnaryPrec
}

// execFlatRule prints the lowered local function l as a flat rule (typedRuleFunc). returns reports that the function
// returns its value right after its body, so that the body may return it itself (primPrinter.returned).
func (g *Generator) execFlatRule(p *primPrinter, l *execdata.Lowered, returns bool) *flatRule {
	fn := l.Func
	if returns {
		p.returned = endOffsets(fn)
	}
	res := p.execBody(l)
	st := res.Stores
	a := prim.AttrsOf(fn)
	read := func(v string) bool { return v != "" && st.Read[v] }
	out := &flatRule{fail: res.Exited, succeed: res.End, binds: a.Binds, start: read(a.Start), ctx: read(a.Ctx)}
	for _, v := range fn.Locals {
		if v.Name == a.Result && (v.Type.Kind == code.KStatic || v.Type.Kind == code.KRange || v.Type.Kind == code.KStr) {
			out.static = p.varType(l.Module, v.Type)
		}
		if v.Name == a.Result && v.Type.Kind == code.KStr {
			out.str = v.Type.Handle
		}
	}
	var unread []string
	for _, v := range prim.VarsOf(fn) {
		out.vars = append(out.vars, dvar{v.Name, p.varType(l.Module, v.Type)})
		switch {
		case st.Dead[v.Name]:
			out.markVar(v.Name, true)
		case !st.Named[v.Name]:
			unread = append(unread, v.Name)
		case !st.Read[v.Name]:
			out.markVar(v.Name, false)
		}
	}
	out.body = res.Text
	if len(unread) > 0 {
		out.body = "\t" + strings.Repeat("_, ", len(unread)-1) + "_ = " + strings.Join(unread, ", ") + "\n" + out.body
	}
	g.FlatRules++
	return out
}

// endOffsets returns the operation of the last statement of the flat function f if it makes the result of f of the
// offsets of a match (tval.offsets), or nil.
func endOffsets(f *code.Func) *code.Call {
	if len(f.Body.Stmts) == 0 {
		return nil
	}
	s, ok := f.Body.Stmts[len(f.Body.Stmts)-1].(*code.Set)
	if !ok || len(s.Dst) != 1 || s.Dst[0].Reg || s.Dst[0].Name != prim.AttrsOf(f).Result {
		return nil
	}
	if c, ok := s.Values[0].(*code.Call); ok && c.Callee == tval.OpOffsets && !c.Imm.(tval.Offsets).Literal {
		return c
	}
	return nil
}

// execRecRule prints the lowered local function l of a rule of the Node library as a flat rule. The
// plan has accepted the function as the lowering wrote it (flowplan.Unit); if the forms that the
// Go passes chose make stores.RefusesFlat reject it, the generation fails with an internal error
// (Generator.PrintErr) and execRecRule returns nil. It counts only a rule it prints.
func (g *Generator) execRecRule(p *primPrinter, l *execdata.Lowered) *flatRule {
	fn := l.Func
	res := p.execPrint(l)
	if a := prim.AttrsOf(fn); stores.RefusesFlat(fn, a.Start, a.Ctx, prim.VarsOf(fn)) {
		if g.PrintErr == nil {
			g.PrintErr = fmt.Errorf("internal error: the plan runs %s flat, but in the forms of the Go passes it reads its start or its context, or keeps a value", fn.Name)
		}
		return nil
	}
	st := res.Stores
	vars := prim.VarsOf(fn)
	p.execVars(l, &res)
	p.execCount()
	out := &flatRule{fail: res.Exited, succeed: res.End}
	var unread []string
	for _, v := range vars {
		t, ok := untypedGoType(prim.TypeOf(v.Type))
		if !ok {
			panic(fmt.Errorf("internal error: the flat rule %s has a variable %s of a type the Node library cannot name", fn.Name, v.Name)) // RefusesFlat holds
		}
		out.vars = append(out.vars, dvar{v.Name, t})
		switch {
		case st.Dead[v.Name]:
			out.markVar(v.Name, true)
		case !st.Named[v.Name]:
			unread = append(unread, v.Name)
		case !st.Read[v.Name]:
			out.markVar(v.Name, false)
		}
	}
	out.body = res.Text
	if len(unread) > 0 {
		out.body = "\t" + strings.Repeat("_, ", len(unread)-1) + "_ = " + strings.Join(unread, ", ") + "\n" + out.body
	}
	g.FlatRules++
	return out
}

// execFramed prints the lowered framed function l as framedFunc does.
func (g *Generator) execFramed(p *primPrinter, l *execdata.Lowered, slots []irc.Slot, scope *check.Scope, comment string, ruleBody bool) string {
	fn := l.Func
	res := p.execBody(l)
	st := res.Stores
	var vars []dvar
	dead, quiet := map[string]bool{}, map[string]bool{}
	var unread []string
	for _, v := range prim.VarsOf(fn) {
		vars = append(vars, dvar{v.Name, p.varType(l.Module, v.Type)})
		switch {
		case st.Dead[v.Name]:
			dead[v.Name] = true
		case !st.Named[v.Name]:
			unread = append(unread, v.Name)
		case !st.Read[v.Name]:
			quiet[v.Name] = true
		}
	}
	var b strings.Builder
	b.WriteString(varLinesExcept(vars, dead, quiet))
	if len(unread) > 0 {
		fmt.Fprintf(&b, "%s_ = %s\n", strings.Repeat("_, ", len(unread)-1), strings.Join(unread, ", "))
	}
	b.WriteString(res.Text)
	*scope = *check.NewScope()
	for _, sl := range slots {
		scope.Slot(sl.Name)
	}
	g.FramedRules++
	if ruleBody {
		return g.bodyMethod(comment, b.String())
	}
	return g.Method(comment, b.String())
}

// execEnd prints the lowered rule end l of the rule r as a function of the type of Rule.End and returns
// its name.
func (g *Generator) execEnd(r *common.Rule, l *execdata.Lowered) string {
	fn := l.Func
	a := prim.AttrsOf(fn)
	p := newPrimPrinter(g, true, l)
	g.inEnd = true
	res := p.execBody(l)
	g.inEnd = false
	st := res.Stores
	vars := []dvar{{a.Result, g.valType()}}
	dead, quiet := map[string]bool{}, map[string]bool{}
	if st.Read[a.Ctx] {
		vars = append(vars, dvar{a.Ctx, "*" + g.ctxType()})
	}
	var unread []string
	for _, v := range prim.VarsOf(fn) {
		vars = append(vars, dvar{v.Name, p.varType(l.Module, v.Type)})
		switch {
		case st.Dead[v.Name]:
			dead[v.Name] = true
		case !st.Named[v.Name]:
			unread = append(unread, v.Name)
		case !st.Read[v.Name]:
			quiet[v.Name] = true
		}
	}
	var b strings.Builder
	b.WriteString(varLinesExcept(vars, dead, quiet))
	if len(unread) > 0 {
		fmt.Fprintf(&b, "%s_ = %s\n", strings.Repeat("_, ", len(unread)-1), strings.Join(unread, ", "))
	}
	b.WriteString(res.Text)
	if st.Read[a.Ctx] {
		// The evaluation of an action reads its context, but the expression printed for a constant names
		// none, so this use stands for that read.
		fmt.Fprintf(&b, "_ = %s\n", a.Ctx)
	}
	fmt.Fprintf(&b, "return %s\n", a.Result)
	g.EndedRules++
	name, shared := g.MethodName(g.recv()+"/"+g.valType()+"/end", b.String())
	if !shared {
		fmt.Fprintf(&g.Methods, "// The end of %s.\nfunc %s(p *%s, r *%s, %s *CaptureFrame, %s %s, %s int) %s {\n%s}\n\n",
			r.Name, name, g.recv(), g.pick("Rule", "TRule"), a.Captures, a.Body, g.valType(), a.Start, g.valType(), b.String())
	}
	return name
}
