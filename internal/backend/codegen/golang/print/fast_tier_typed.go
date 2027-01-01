package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The fast tier of ParseValue (design record 092, step 4).
//
// Its functions are printed by the printer of Recognize (fast_tier.go) from the flat functions of the typed
// table: fastTypedK(p, pos) calls rule K and returns its value, in the form that the exact tier's function of the
// rule returns it (a pointer to a struct, the offsets of a string node, the range of a scratch stack or a value of
// the library), before the end of its match and the outcome. p is the typed host that TStartFast started. A value
// is built by the operations that build it in the exact tier, in the same order, so the storage of the values, the
// scratch stacks and the units of the actions are those of the exact tier. Only the position and the diagnostics
// differ:
//
//   - A value ends at pos (primPrinter.at). An operation of the library that reads the position of the parser is
//     preceded by an assignment of hostPos, and one that moves it is followed by an assignment of pos
//     (fastTypedRewrite).
//   - The operations of expectations are left out (fastDropDiagnostics).
//
// A predicate is evaluated as the exact tier evaluates it, over the values of its captures. An action or a
// conversion that fails bails out (TParser.actionFailed), as a syntax error does, and the exact tier, which
// starts again with a storage of its own, reports it.

// hostPos is the register of the position of the host, which the fast tier assigns before an operation of the
// library that reads it.
const hostPos = "hostPos"

// fastTypedMoves are the operations of the typed fast tier that move the position of the host.
var fastTypedMoves = joinOps(fastHostMoves, opSet(prim.OpMatchClass, prim.OpSkipTerminal, prim.OpSkipClasses))

// fastTypedReads are the operations of the typed fast tier, other than those that move it, that read the
// position of the host. prim.OpShapeSingle is none: it ends a node at the position only for a recovered
// expression (recoveredTuple).
var fastTypedReads = withoutOps(joinOps(fastHostCalls, fastValueReads, opSet(prim.OpLiteralText, prim.OpEval)), fastTypedMoves, opSet(prim.OpShapeSingle))

// recoveredTuple reports whether the operation c makes the tuple of a value that is no tuple yet, whose shape is that
// of a sequence: the tuple of an expression with recovery, which is outside the subset.
func recoveredTuple(c *code.Call) bool {
	if c.Callee != prim.OpShapeSingle && c.Callee != prim.OpShapeCapture {
		return false
	}
	sh := c.Imm.(prim.Shape)
	return sh.Mode == prim.SingleTuple && !sh.Elems
}

// fastShapeSyncs names the lowering (fastTypedLowerings) that stores the position before each operation that makes
// the value of a shape, whose range ends there.
var fastShapeSyncs = map[string]string{
	prim.OpShapeCapture: "captureSync", prim.OpScopeValue: "scopeSync",
}

// fastTypedOps are the operations of the typed fast tier's subset; a function that calls another one is
// outside. Those of the recognizer's fast tier are fastOps, less the state of a mark, which a flat typed
// function holds as a position.
var fastTypedOps = map[string]bool{
	prim.OpShapeSingle: true, prim.OpKids: true, prim.OpKidsLen: true, prim.OpPushKid: true, prim.OpDropKids: true, prim.OpAppend: true,
	prim.OpNewVals: true, prim.OpText: true, prim.OpTextOf: true, prim.OpStr: true, prim.OpNewMatch: true,
	prim.OpNewNode: true, prim.OpFreshNode: true, prim.OpUnfresh: true, prim.OpAttachCaptures: true,
	prim.OpDeclareNames: true, prim.OpConvertResult: true, prim.OpUseCtx: true, prim.OpCtxFinish: true,
	prim.OpDropCreated: true, prim.OpSetWhere: true, prim.OpAtAnchor: true,
	tval.OpEval: true, tval.OpScratch: true, tval.OpMark: true, tval.OpPush: true, tval.OpRange: true,
	tval.OpEnd: true, tval.OpCut: true, tval.OpBox: true, tval.OpOffsets: true, tval.OpStr: true,
	tval.OpHold: true, tval.OpUp: true, tval.OpUnbox: true,
}

func init() {
	for op := range fastOps {
		if op != prim.OpMarkState && op != prim.OpMarkPos && !fastDiagnostics[op] {
			fastTypedOps[op] = true
		}
	}
	for _, ops := range []map[string]bool{fastTypedMoves, fastTypedReads} {
		for op := range ops {
			fastTypedOps[op] = true
		}
	}
}

// fastTypedFunc returns the lowered function of the body of the typed rule r, whose flat form is d, copied and
// rewritten for the fast tier's printer (fastDropDiagnostics, fastTypedRewrite), or the reason why the rule is
// outside the fast tier's subset.
func (g *Generator) fastTypedFunc(r *common.Rule, d *flatRule) (*fastFn, string) {
	if _, ok := r.Def.Expr.(*ast.OperatorsRule); ok {
		return nil, "an Operators Rule"
	}
	if r.Leader {
		return nil, "left recursion"
	}
	if len(r.Vars) > 0 {
		return nil, "a variable"
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	if !ok || spec.Form != lowerdata.Flat || d == nil {
		why := "a body with a frame"
		core.Walk(g.Core().Rules[r.ID].Body, func(n core.Node) {
			if _, ok := n.(*core.Recover); ok { // also one that the lowering drops, as it holds the frame
				why = "a body with the frame of #recover"
			}
		})
		return nil, why
	}
	l := g.planned(spec.Key).Clone()
	if prim.AttrsOf(l.Func).Binds {
		return nil, "a binding"
	}
	if why := fastDropDiagnostics(l.Func); why != "" {
		return nil, why
	}
	why := ""
	code.Walk(l.Func.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok || why != "" {
			return
		}
		if !fastTypedOps[c.Callee] {
			why = outsideOp(c.Callee)
			return
		}
		if recoveredTuple(c) {
			why = "the tuple of a recovered expression"
		}
		if c.Callee == prim.OpCallRule {
			if x := c.Imm.(prim.RuleCall); x.Level != 0 || x.Left {
				why = "a call at a binding level or a left call"
			}
		}
	})
	if why != "" {
		return nil, why
	}
	fn := &fastFn{l: l, flat: d, failing: markFailing(l.Func.Body)}
	if why := fastTypedRewrite(l.Func, fn.failing); why != "" {
		return nil, why
	}
	return fn, ""
}

// fastDropDiagnostics leaves the operations of expectations out of the copy f of a lowered function. It returns
// the reason why f is outside the subset if another statement reads a result of one, or "".
func fastDropDiagnostics(f *code.Func) string {
	results := map[string]bool{}
	drops := func(x code.Expr, names ...string) bool {
		c, ok := x.(*code.Call)
		if !ok || !fastDiagnostics[c.Callee] {
			return false
		}
		for _, n := range names {
			results[n] = true
		}
		return true
	}
	var block func(b *code.Block)
	block = func(b *code.Block) {
		if b == nil {
			return
		}
		var out []code.Stmt
		for _, st := range b.Stmts {
			switch s := st.(type) {
			case *code.Block:
				block(s)
			case *code.Loop:
				block(s.Body)
			case *code.If:
				block(s.Then)
				block(s.Else)
			case *code.Do:
				if drops(s.Call) {
					continue
				}
			case *code.Let:
				if drops(s.Value, s.Names...) {
					continue
				}
			case *code.Set:
				var names []string
				for _, d := range s.Dst {
					if !d.Reg && d.Name != "" {
						names = append(names, d.Name)
					}
				}
				if len(s.Values) == 1 && drops(s.Values[0], names...) {
					continue
				}
			}
			out = append(out, st)
		}
		b.Stmts = out
	}
	block(f.Body)
	for name := range results {
		if readsLocal(f.Body, name) {
			return "a use of the expectations"
		}
	}
	return ""
}

// readsHost and movesHost report whether an operation in the expressions xs reads the position of the host, or
// moves it. An operation that moves it reads it too.
func readsHost(xs ...code.Expr) bool {
	return callIn(func(c *code.Call) bool {
		if c.Callee == prim.OpAtAnchor || c.Callee == prim.OpAtEnd {
			return lineAnchor(c)
		}
		if lowering := fastShapeSyncs[c.Callee]; lowering != "" && !fastTypedLowerings[lowering] {
			return false
		}
		return fastTypedReads[c.Callee] || fastTypedMoves[c.Callee]
	}, xs...)
}

func movesHost(xs ...code.Expr) bool {
	return callIn(func(c *code.Call) bool { return fastTypedMoves[c.Callee] }, xs...)
}

// callIn reports whether the expressions xs, of which some may be nil, hold a call that is reports.
func callIn(is func(c *code.Call) bool, xs ...code.Expr) bool {
	found := false
	b := &code.Block{}
	for _, x := range xs {
		if x != nil {
			b.Stmts = append(b.Stmts, &code.Assert{Cond: x})
		}
	}
	code.Walk(b, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && is(c) {
			found = true
		}
	})
	return found
}

// lineAnchor reports whether the call c of prim.OpAtAnchor or prim.OpAtEnd tests an anchor of a line, which the
// library does at the position of the host.
func lineAnchor(c *code.Call) bool {
	k := c.Imm.(prim.Anchor)
	return k != prim.BeginInput && k != prim.EndInput
}

// fastTypedRewrite rewrites the copy f of a lowered flat function of the typed table for the fast tier's
// printer: the calls of rules and literals assign the position, and each statement with an operation of the
// library that reads the position of the host is preceded by its assignment, and followed by that of pos if
// the operation moves it. It returns the reason why f is outside the subset, or "".
func fastTypedRewrite(f *code.Func, failing map[*code.Call]bool) string {
	why := ""
	refuse := func(s string) {
		if why == "" {
			why = s
		}
	}
	move := func(dst, src string) code.Stmt {
		return &code.Set{Dst: []code.Place{{Name: dst, Reg: true}}, Values: []code.Expr{&code.Reg{Name: src}}}
	}
	// store and load return the statements that assign the position of the host and that read it back.
	store := func() []code.Stmt {
		if !fastLowerings["sync"] {
			return nil
		}
		return []code.Stmt{move(hostPos, prim.Pos)}
	}
	load := func() []code.Stmt {
		if !fastLowerings["readBack"] {
			return nil
		}
		return []code.Stmt{move(prim.Pos, hostPos)}
	}
	matches := func(x code.Expr) (*code.Call, bool) {
		c, ok := x.(*code.Call)
		return c, ok && (c.Callee == prim.OpCallRule || c.Callee == prim.OpMatchLit)
	}
	nested := func(xs ...code.Expr) {
		if callIn(func(c *code.Call) bool { _, ok := matches(c); return ok }, xs...) {
			refuse("a call inside an expression")
		}
	}
	set := func(s *code.Set) {
		if len(s.Values) == 1 {
			if c, ok := matches(s.Values[0]); ok {
				switch {
				case len(s.Dst) != 2:
					refuse("a call without its outcome")
				case c.Callee == prim.OpCallRule:
					// The fast tier's function returns the value, the end and the outcome.
					s.Dst = []code.Place{s.Dst[0], {Name: prim.Pos, Reg: true}, s.Dst[1]}
				case s.Dst[0].Name != "":
					refuse("a literal whose value is kept")
				default:
					posResult(s, failing)
				}
				return
			}
		}
		nested(s.Values...)
	}
	var block func(b *code.Block)
	block = func(b *code.Block) {
		if b == nil {
			return
		}
		var out []code.Stmt
		// around adds the statement st, which evaluates xs, between the assignments that it needs.
		around := func(st code.Stmt, xs ...code.Expr) {
			if readsHost(xs...) {
				out = append(out, store()...)
			}
			out = append(out, st)
			if movesHost(xs...) {
				out = append(out, load()...)
			}
		}
		for _, st := range b.Stmts {
			switch s := st.(type) {
			case *code.Block:
				block(s)
				out = append(out, s)
			case *code.Loop:
				header := []code.Expr{s.Cond}
				for _, h := range []*code.Set{s.Init, s.Post} {
					if h != nil {
						header = append(header, h.Values...)
					}
				}
				nested(header...)
				if readsHost(header...) {
					refuse("a host call in a loop header")
				}
				block(s.Body)
				out = append(out, s)
			case *code.If:
				block(s.Then)
				block(s.Else)
				xs := []code.Expr{s.Cond}
				nested(s.Cond)
				if s.Init != nil {
					set(s.Init)
					// The assignments go before the If, so its condition cannot need the position that its
					// first statement leaves.
					if readsHost(s.Cond) {
						refuse("a host call in a condition after a statement")
					}
					xs = append(xs, s.Init.Values...)
				}
				if readsHost(xs...) {
					out = append(out, store()...)
				}
				out = append(out, s)
				if !movesHost(xs...) {
					break
				}
				jumps := leaves(s.Then)
				s.Then.Stmts = append(load(), s.Then.Stmts...)
				switch {
				case s.Else != nil:
					s.Else.Stmts = append(load(), s.Else.Stmts...)
				case jumps:
					// Only a condition that fails reaches the next statement.
					out = append(out, load()...)
				default:
					refuse("a host call that moves the position in a condition without a jump")
				}
			case *code.Set:
				set(s)
				around(s, s.Values...)
			case *code.Let:
				nested(s.Value)
				around(s, s.Value)
			case *code.Do:
				nested(s.Call)
				around(s, s.Call)
			case *code.Exit, *code.Break, *code.Continue, *code.Comment:
				out = append(out, s)
			default:
				refuse(fmt.Sprintf("a statement %T", st))
			}
		}
		b.Stmts = out
	}
	block(f.Body)
	return why
}

// typedTarget returns the Go implementation of the operations of the typed fast tier: that of target for those
// on the position and the input, and that of the exact tier for those that build values and those of the host,
// around which fastTypedRewrite has placed the assignments of the position.
func (fp *fastPrinter) typedTarget() *Target {
	t, exact := fp.target(), fp.exact.target()
	reg, stmt, negate := t.Reg, t.Stmt, t.Negate
	t.Reg = func(name string) string {
		if name == hostPos {
			return "p.Pos"
		}
		return reg(name)
	}
	t.Stmt = func(c *code.Call, args []string, dst []string, define bool) (string, bool) {
		switch c.Callee {
		case prim.OpSkippedCalls:
			if !fp.skipsMemoized(c.Imm.(prim.SkippedCalls)) {
				return exact.Stmt(c, args, dst, define)
			}
			fallthrough
		case prim.OpPeek, prim.OpCallRule, prim.OpStep:
			return stmt(c, args, dst, define)
		}
		return exact.Stmt(c, args, dst, define)
	}
	t.Negate = func(c *code.Call, args []string) (string, bool) {
		switch c.Callee {
		case prim.OpPred, prim.OpMatchClass, prim.OpSkipTerminal, prim.OpSkipClasses:
			return exact.Negate(c, args)
		case prim.OpAtAnchor, prim.OpAtEnd:
			if lineAnchor(c) {
				return exact.Negate(c, args)
			}
		}
		return negate(c, args)
	}
	return t
}

// fastTypedStart returns the name of the function that TFinishFast runs for the start rule r, whose flat form
// is d: its call, or a function that returns the value of the call as the library holds it, which it prints.
func (g *Generator) fastTypedStart(r *common.Rule, d *flatRule) string {
	name := g.fastRuleFunc(r.ID)
	if d.static == "" {
		return name
	}
	boxed := g.boxedName(name)
	fmt.Fprintf(&g.Methods, "// %s, called in the typed fast tier, with its value as the library holds it.\nfunc %s(p *TParser, pos int) (any, int, bool) {\n\tv, end, ok := %s(p, pos)\n\tif !ok {\n\t\treturn nil, end, false\n\t}\n\treturn %s, end, true\n}\n\n", r.Name, boxed, name, g.boxOf(d))
	return boxed
}

// parseValueText returns the declaration of ParseValue without its first comment lines, for the start rule
// start, whose typed value of the Go type typ the expression result makes from the value v of the library, with
// the fast tier in front where the typed table has one (fastEntry).
func (g *Generator) parseValueText(start *common.Rule, typ, result string) string {
	conv := fmt.Sprintf("func(v any) %s { a.result = true; return %s }", typ, result)
	fast, note, exact, options := "", "", "TParse", "opts"
	if e := g.fastEntries["trules"]; e != nil && e.run != "" {
		// A parse that bails out leaves its values in its storage, so the exact tier takes another one.
		fast = fmt.Sprintf("\to, err := ResolveOptions(sxirGrammar, opts)\n\tif err != nil {\n\t\tvar zero %s\n\t\treturn zero, err\n\t}\n\tif p, ok := TStartFast(trules[%d], input, o); ok {\n\t\ta := &tslabs{}\n\t\tif v, err, done := TFinishFast(p, a, %s, %s); done {\n\t\t\treturn v, err\n\t\t}\n\t}\n", typ, start.ID, e.run, conv)
		exact, options = "TParseResolved", "o"
	} else {
		note = e.note("ParseValue")
	}
	return fmt.Sprintf(`// It builds the values directly, without the nodes Parse returns.
%sfunc ParseValue(input string, opts ...ParseOption) (%s, error) {
%s	a := &tslabs{}
		return %s(trules[%d], input, %s, a, %s)
}

`, note, typ, fast, exact, start.ID, options, conv)
}
