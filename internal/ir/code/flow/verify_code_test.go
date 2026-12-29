package flow

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestVerifyModule checks that VerifyModule accepts a well-formed function and rejects, for each
// invariant it checks, a function that breaks it and only it.
func TestVerifyModule(t *testing.T) {
	i, b := code.TInt, code.TBool
	h := code.THandle
	type fn struct {
		attrs func(*Attrs)
		vars  []code.Param
		body  []code.Stmt
	}
	build := func(f fn) *code.Module {
		m := NewModule("t")
		m.Attrs = &prim.Tables{Exps: []string{`"a"`}, Classes: []prim.Class{{}}}
		a := &Attrs{Start: "start", Result: "v", Ctx: "c", Fail: "fail"}
		if f.attrs != nil {
			f.attrs(a)
		}
		g := &code.Func{Name: "f", Attrs: a, Body: &code.Block{Label: a.Fail, Stmts: f.body}}
		for _, e := range []code.Param{code.P(a.Start, i), code.P(a.Result, h(prim.TValue)), code.P(a.Ctx, h(prim.TCtx))} {
			if e.Name != "" {
				g.Locals = append(g.Locals, e)
			}
		}
		for _, v := range f.vars {
			g.Locals = append(g.Locals, v)
			a.Vars = append(a.Vars, v.Name)
		}
		m.Funcs = append(m.Funcs, g)
		return m
	}
	call := func(name string, imm any, args ...code.Expr) *code.Call {
		return &code.Call{Callee: name, Imm: imm, Args: args}
	}
	do := func(name string, imm any, args ...code.Expr) code.Stmt {
		return &code.Do{Call: call(name, imm, args...)}
	}
	lit := prim.Lit{Text: "a"}
	class := prim.ClassID(0)
	ok := code.P("ok", b)
	peek := []code.Param{code.P("ch", h(prim.TRune)), code.P("n", i), ok}
	peekSet := func(okName string) code.Stmt {
		return &code.Set{Dst: []code.Place{{Name: "ch"}, {Name: "n"}, {Name: okName}}, Values: []code.Expr{call(OpPeek, nil)}}
	}
	matchLit := func() code.Stmt {
		return &code.Set{Dst: []code.Place{{Name: "v"}, {Name: "ok"}}, Values: []code.Expr{call(OpMatchLit, lit)}}
	}
	exitIfNot := func(x code.Expr) code.Stmt {
		return &code.If{Cond: &code.Unary{Op: "!", X: x}, Then: &code.Block{Stmts: []code.Stmt{&code.Exit{Label: "fail"}}}}
	}
	loop := func(label string, cond code.Expr, body ...code.Stmt) *code.Loop {
		return &code.Loop{Label: label, Cond: cond, Body: &code.Block{Stmts: body}}
	}
	// guarded is a read of a literal in place, with the recording primitive as its alternative.
	guarded := func() []code.Stmt {
		return []code.Stmt{&code.If{Cond: call(OpHasLit, lit), Then: &code.Block{Stmts: []code.Stmt{do(OpAdvance, nil, code.Int(1))}},
			Else: &code.Block{Stmts: []code.Stmt{matchLit()}}}}
	}
	setNode := func(a *Attrs) { a.Node = true }
	document := func(a *Attrs) { a.Document = true }

	// growthFn makes a growth-loop function of rule 1, and growthBody its growth loop with the step at its
	// head and the statements in the body.
	growthFn := func(a *Attrs) { a.Loop, a.Rule = true, 1 }
	growthBody := func(stmts ...code.Stmt) []code.Stmt {
		body := append(append([]code.Stmt{do(OpGrowStep, nil)}, stmts...), &code.Break{Label: "L1"})
		return []code.Stmt{loop("L1", nil, body...)}
	}
	growthBody2 := func() []code.Stmt {
		return []code.Stmt{loop("L3", nil, do(OpGrowStep, nil), do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L3"})}
	}
	validGrowth := fn{attrs: growthFn, body: growthBody(do(OpEnterRule, prim.RuleOf(1)), do(OpCallUnits, prim.RuleOf(2)), do(OpLeftRead, prim.RuleOf(1)),
		&code.Block{Label: "B1", Stmts: []code.Stmt{do(OpLeftRead, prim.RuleOf(1))}}, do(OpLeaveRule, prim.RuleOf(1)))}
	if err := VerifyModule(build(validGrowth)); err != nil {
		t.Fatalf("valid growth-loop function: %v", err)
	}
	// framedGrowthFn makes a framed growth-loop function of rule 1 in the Node runtime, with the variables
	// activation of its bodies.
	framedGrowthFn := func(a *Attrs) {
		growthFn(a)
		a.Frame, a.Node, a.Start, a.Result, a.Ctx = true, true, "", "", ""
	}
	activation := code.P("a1", h(prim.TActivation))
	gvalue := code.P("x1", h(prim.TValue))
	open := code.Assign("a1", call(OpOpenRule, prim.RuleOf(1)))
	validFramedGrowth := fn{attrs: framedGrowthFn, vars: []code.Param{activation, gvalue}, body: growthBody(open, do(OpEnterRule, prim.RuleOf(1)),
		do(OpLeftRead, prim.RuleOf(1)), do(OpLeaveRule, prim.RuleOf(1)),
		code.Assign("x1", call(OpFinishRule, prim.RuleOf(1), code.L("a1"), code.L("x1"), code.R(prim.Pos))), do(OpDropRule, nil, code.L("a1")))}
	if err := VerifyModule(build(validFramedGrowth)); err != nil {
		t.Fatalf("valid framed growth-loop function: %v", err)
	}
	if err := VerifyModule(build(fn{attrs: growthFn, body: []code.Stmt{loop("L1", nil, do(OpEnterRule, prim.RuleOf(1)), &code.Break{Label: "L1"})}})); err != nil {
		t.Fatalf("growth-loop function without logical units: %v", err)
	}
	inPlace := []code.Stmt{do(OpCallUnits, prim.RuleOf(2)), do(OpEnterRule, prim.RuleOf(2)), do(OpLeaveRule, prim.RuleOf(2))}
	if err := VerifyModule(build(fn{attrs: func(a *Attrs) { a.Rule = 1 }, body: inPlace})); err != nil {
		t.Fatalf("local function that evaluates a rule in place: %v", err)
	}
	valid := fn{vars: []code.Param{ok}, body: []code.Stmt{
		do(OpStep, nil),
		matchLit(),
		exitIfNot(code.L("ok")),
		loop("L1", nil, do(OpStep, nil), &code.Set{Dst: []code.Place{{Name: "ok"}}, Values: []code.Expr{call(OpMatchClass, class)}},
			&code.If{Cond: code.L("ok"), Then: &code.Block{Stmts: []code.Stmt{&code.Continue{Label: "L1"}}}}, &code.Break{Label: "L1"}),
	}}
	if err := VerifyModule(build(valid)); err != nil {
		t.Fatalf("valid function: %v", err)
	}
	for _, c := range []struct {
		name string
		f    fn
		want string
	}{
		{"entry variable of a framed function", fn{attrs: func(a *Attrs) { a.Frame = true }}, "entry variable missing or in a framed function"},
		{"local function without an entry variable", fn{attrs: func(a *Attrs) { a.Ctx = "" }}, "entry variable missing"},
		{"cut flag of a local function", fn{attrs: func(a *Attrs) { a.Cut = "ok" }, vars: []code.Param{ok}}, "cut flag of a local function"},
		{"variable listed as an entry variable", fn{attrs: func(a *Attrs) { a.Vars = []string{"start"} }}, "listed twice or as an entry variable"},
		{"block without a label", fn{body: []code.Stmt{&code.Block{}}}, "block without a label"},
		{"unbounded loop", fn{body: []code.Stmt{loop("L1", nil, do(OpStep, nil))}}, "unbounded loop that never exits"},
		{"break of an outer loop", fn{body: []code.Stmt{loop("L2", nil, loop("L1", nil, &code.Break{Label: "L2"}, &code.Break{Label: "L1"}))}},
			"exit to a loop that is not the innermost one"},
		{"continue of an outer loop", fn{body: []code.Stmt{loop("L2", nil, loop("L1", nil, &code.Continue{Label: "L2"}, &code.Break{Label: "L1"}), &code.Break{Label: "L2"})}},
			"continue of a loop that is not the innermost one"},
		{"peek without the ok variable", fn{vars: peek, body: []code.Stmt{peekSet("")}}, "peek without a variable"},
		{"scan end without a site", fn{body: []code.Stmt{do(OpScanEnd, prim.Site(0), code.Int(0), code.Int(0))}}, "flow.scanEnd site 0"},
		{"skip-run begin without a site", fn{body: []code.Stmt{do(OpSkipBegin, prim.Site(0))}}, "flow.skipBegin site 0"},
		{"stream start in a typed function", fn{body: []code.Stmt{do(OpStreamStart, nil)}}, "flow.streamStart outside a framed Node function"},
		{"growth step outside a growth loop", fn{body: []code.Stmt{do(OpGrowStep, nil)}}, "flow.growStep outside a growth-loop function"},
		{"left read outside a growth loop", fn{body: []code.Stmt{do(OpLeftRead, prim.RuleOf(0))}}, "flow.leftRead outside a growth-loop function"},
		{"left read of another rule", fn{attrs: growthFn, body: growthBody(do(OpLeftRead, prim.RuleOf(2)))}, "flow.leftRead of rule 2 in the growth loop of rule 1"},
		{"left read before the growth loop", fn{attrs: growthFn, body: append([]code.Stmt{do(OpLeftRead, prim.RuleOf(1))}, growthBody(do(OpLeftRead, prim.RuleOf(1)))...)},
			"flow.leftRead outside the growth loop"},
		{"left read after the growth loop", fn{attrs: growthFn, body: append(growthBody(do(OpLeftRead, prim.RuleOf(1))), do(OpLeftRead, prim.RuleOf(1)))},
			"flow.leftRead outside the growth loop"},
		{"left read in another loop", fn{attrs: growthFn, body: append(growthBody(do(OpLeftRead, prim.RuleOf(1))),
			loop("L2", nil, do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L2"}))}, "flow.leftRead outside the growth loop"},
		{"call units of the leader", fn{attrs: growthFn, body: growthBody(do(OpLeftRead, prim.RuleOf(1)), do(OpCallUnits, prim.RuleOf(1)))},
			"flow.callUnits of the leader 1"},
		{"rule in place in a Node function", fn{attrs: func(a *Attrs) { a.Rule, a.Node = 1, true }, body: inPlace[:1]},
			"flow.callUnits outside a growth-loop function and a local function of an ordinary typed parse"},
		{"rule in place in a function for Documents", fn{attrs: func(a *Attrs) { a.Rule, a.Document = 1, true }, body: inPlace[1:2]},
			"flow.enterRule outside a growth-loop function and a local function of an ordinary typed parse"},
		{"rule in place in a traced function", fn{attrs: func(a *Attrs) { a.Rule, a.Traced = 1, true }, body: inPlace[2:]},
			"flow.leaveRule outside a growth-loop function and a local function of an ordinary typed parse"},
		{"the function's own rule in place", fn{attrs: func(a *Attrs) { a.Rule = 2 }, body: inPlace[:1]}, "flow.callUnits of the rule 2 of the function"},
		{"nesting level of the function's own rule", fn{attrs: func(a *Attrs) { a.Rule = 2 }, body: inPlace[1:2]}, "flow.enterRule of the rule 2 of the function"},
		{"left read without a growth step", fn{attrs: growthFn, body: []code.Stmt{loop("L1", nil, do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L1"})}},
			"flow.leftRead outside the growth loop"},
		{"growth step without a left read", fn{attrs: growthFn, body: growthBody()}, "1 growth steps and 0 left reads"},
		{"growth step after the head of the loop", fn{attrs: growthFn, body: []code.Stmt{loop("L1", nil, do(OpEnterRule, prim.RuleOf(1)), do(OpGrowStep, nil),
			do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L1"})}}, "flow.growStep not the first statement of the outermost loop"},
		{"growth step in an inner loop", fn{attrs: growthFn, body: []code.Stmt{loop("L1", nil, loop("L2", nil, do(OpGrowStep, nil), &code.Break{Label: "L2"}),
			do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L1"})}}, "flow.growStep not the first statement of the outermost loop"},
		{"growth step before the loop", fn{attrs: growthFn, body: []code.Stmt{do(OpGrowStep, nil), loop("L1", nil, do(OpLeftRead, prim.RuleOf(1)), &code.Break{Label: "L1"})}},
			"flow.growStep not the first statement of the outermost loop"},
		{"two growth steps", fn{attrs: growthFn, body: append(growthBody(do(OpLeftRead, prim.RuleOf(1))), growthBody2()...)}, "2 growth steps"},
		{"growth step in a framed function", fn{attrs: func(a *Attrs) { a.Frame, a.Node, a.Start, a.Result, a.Ctx = true, true, "", "", "" }, body: []code.Stmt{do(OpGrowStep, nil)}},
			"flow.growStep outside a growth-loop function"},
		{"framed growth loop of the typed runtime", fn{attrs: func(a *Attrs) { a.Loop, a.Frame, a.Start, a.Result, a.Ctx = true, true, "", "", "" }, body: []code.Stmt{do(OpGrowStep, nil)}},
			"framed growth-loop function of the typed runtime"},
		{"framed growth step after the activation", fn{attrs: framedGrowthFn, vars: []code.Param{activation}, body: []code.Stmt{loop("L1", nil, open, do(OpGrowStep, nil),
			do(OpLeftRead, prim.RuleOf(1)), do(OpDropRule, nil, code.L("a1")), &code.Break{Label: "L1"})}}, "flow.growStep not the first statement of the outermost loop"},
		{"activation in a local growth loop", fn{attrs: func(a *Attrs) { growthFn(a); a.Node = true }, vars: []code.Param{activation}, body: growthBody(open, do(OpLeftRead, prim.RuleOf(1)))},
			"flow.openRule outside a framed growth-loop function"},
		{"rule finished in a framed function", fn{attrs: func(a *Attrs) { a.Frame, a.Node, a.Start, a.Result, a.Ctx = true, true, "", "", "" }, vars: []code.Param{activation, gvalue},
			body: []code.Stmt{code.Assign("x1", call(OpFinishRule, prim.RuleOf(1), code.L("a1"), code.L("x1"), code.R(prim.Pos)))}}, "flow.finishRule outside a framed growth-loop function"},
		{"activation dropped in a framed function", fn{attrs: func(a *Attrs) { a.Frame, a.Node, a.Start, a.Result, a.Ctx = true, true, "", "", "" }, vars: []code.Param{activation},
			body: []code.Stmt{do(OpDropRule, nil, code.L("a1"))}}, "flow.dropRule outside a framed growth-loop function"},
		{"frame release in a Node function", fn{attrs: setNode, vars: []code.Param{code.P("fr", h(prim.TFrame))},
			body: []code.Stmt{do(OpFreeFrame, nil, code.L("fr"))}}, "flow.freeFrame in a Node function"},
		{"typed value in a Node function", fn{attrs: setNode, body: []code.Stmt{code.Assign("v", call(OpNewMatch, nil, code.L("start"), code.L("v")))}},
			"typed match in a Node function"},
		{"Node value in a typed function", fn{body: []code.Stmt{code.Assign("v", call(OpNewTerminalNode, nil, code.L("start"), code.L("v")))}},
			"Node terminal in a typed function"},
		{"in-place read in a traced function", fn{attrs: func(a *Attrs) { a.Traced = true }, vars: []code.Param{ok},
			body: []code.Stmt{code.Assign("ok", call(OpMatchClass, class))}}, "a class table read in a traced function"},
		{"in-place read in a larger condition", fn{attrs: document, vars: []code.Param{ok}, body: []code.Stmt{
			&code.If{Cond: &code.Binary{Op: "||", X: code.L("ok"), Y: call(OpHasLit, lit)}, Then: &code.Block{}, Else: &code.Block{Stmts: []code.Stmt{matchLit()}}}}},
			"part of a larger condition"},
		{"in-place read without the recording alternative", fn{attrs: document, body: []code.Stmt{
			&code.If{Cond: call(OpHasLit, lit), Then: &code.Block{}}}}, "without the recording primitive"},
		// The cases of the verifier of the Flow structs that preceded the Flow dialect: those of the
		// structure are the base's checks now (code.Verify), which VerifyModule runs first.
		{"exit to a block that does not enclose it", fn{body: []code.Stmt{&code.Block{Label: "L1"}, &code.Exit{Label: "L1"}}}, "names no enclosing block"},
		{"continue outside its loop", fn{body: []code.Stmt{&code.Block{Label: "L2", Stmts: []code.Stmt{&code.Continue{Label: "L2"}}}}}, "names no enclosing loop"},
		{"break and continue of an outer loop", fn{body: []code.Stmt{loop("L2", nil, loop("L1", nil,
			&code.Break{Label: "L2"}, &code.Continue{Label: "L2"}, &code.Break{Label: "L1"}))}}, "not the innermost"},
		{"undeclared variable", fn{body: []code.Stmt{&code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}}, Values: []code.Expr{code.L("x9")}}}}, "undeclared local x9"},
		{"assignment arity", fn{body: []code.Stmt{&code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}, {}}, Values: []code.Expr{code.Int(1)}}}}, "set of 2 places from one value"},
		{"label used twice", fn{body: []code.Stmt{&code.Block{Label: "L1"}, &code.Block{Label: "L1"}}}, "label L1 of more than one block or loop"},
		// A local function has no value of its own: its value is the Result variable.
		{"local function with a value", fn{body: []code.Stmt{&code.Return{Values: []code.Expr{code.Null(h(prim.TValue)), code.BoolC(true)}}}}, "return of 2 values, want 0"},
		{"typed node nested in a Node function", fn{attrs: setNode, vars: []code.Param{code.P("ks", h(prim.TVals))}, body: []code.Stmt{
			do(OpPushKid, nil, call(OpNewNode, prim.List(false), code.L("start"), code.L("ks")))}}, "typed node in a Node function"},
		{"Node branch nested in a typed function", fn{vars: []code.Param{code.P("ks", h(prim.TVals))}, body: []code.Stmt{
			code.Assign("v", call(OpScopeValue, prim.Shape{}, call(OpNewBranchNode, prim.List(false), code.L("start"), code.L("ks")), code.L("start")))}},
			"Node branch in a typed function"},
		{"local capture values in a Node function", fn{attrs: setNode, body: []code.Stmt{
			code.Assign("v", call(OpAttachCaptures, prim.Attach{Names: &prim.Names{}}, code.L("v"), code.L("start")))}},
			"typed capture values of local variables in a Node function"},
		{"frame trail drop in a Node function", fn{attrs: setNode, vars: []code.Param{code.P("x1", h(prim.TMark))},
			body: []code.Stmt{do(OpDropTrail, nil, code.L("x1"))}}, "flow.dropTrail in a Node function"},
		{"stream element in a local Node function", fn{attrs: setNode, body: []code.Stmt{do(OpEmitStream, nil, code.L("v"))}},
			"flow.emitStream outside a framed Node function"},
		// A traced function records every read, so even a guarded read in place, which a Document function
		// may have, is an error in it.
		{"guarded in-place literal read in a traced function", fn{attrs: func(a *Attrs) { a.Document, a.Traced = true, true }, vars: []code.Param{ok},
			body: guarded()}, "an in-place literal read in a traced function"},
		{"terminal program in a traced function", fn{attrs: func(a *Attrs) { a.Traced = true }, vars: []code.Param{ok},
			body: []code.Stmt{code.Assign("ok", &code.Unary{Op: "!", X: call(OpSkipTerminal, prim.TerminalProgram{})})}}, "a terminal program in a traced function"},
		{"class run in a traced function", fn{attrs: func(a *Attrs) { a.Traced = true }, vars: []code.Param{ok},
			body: []code.Stmt{code.Assign("ok", call(OpSkipClasses, prim.ClassRun{0}))}}, "a class run in a traced function"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := VerifyModule(build(c.f))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
	m := build(valid)
	AttrsOf(m.Funcs[0]).Vars = nil
	if err := VerifyModule(m); err == nil || !strings.Contains(err.Error(), "local ok is neither a variable nor an entry variable") {
		t.Fatalf("unlisted local: got %v", err)
	}
	m = build(fn{attrs: func(a *Attrs) { a.Frame, a.Start, a.Result, a.Ctx, a.Cut = true, "", "", "", "c" }})
	if err := VerifyModule(m); err == nil || !strings.Contains(err.Error(), "cut flag c is not a variable") {
		t.Fatalf("cut flag that is no variable: got %v", err)
	}
	// An exit may leave a loop for a block that encloses it, which the printers write as a goto.
	if err := VerifyModule(build(fn{vars: []code.Param{code.P("n", i)}, body: []code.Stmt{
		&code.Block{Label: "L1", Stmts: []code.Stmt{&code.Set{Dst: []code.Place{{Name: prim.Pos, Reg: true}}, Values: []code.Expr{code.Int(1)}}, &code.Exit{Label: "L1"}}},
		&code.Block{Label: "L3", Stmts: []code.Stmt{loop("L4", code.Lt(code.L("n"), code.Int(1)), &code.Exit{Label: "L3"})}},
		&code.Exit{Label: "fail"},
	}})); err != nil {
		t.Errorf("a valid function with an exit from a loop to an enclosing block: %v", err)
	}
	// The guarded read in place that a traced function may not have is valid in a Document function, and a
	// traced function that reads through the recording primitive only verifies.
	if err := VerifyModule(build(fn{attrs: document, vars: []code.Param{ok}, body: guarded()})); err != nil {
		t.Errorf("a guarded read in place in a Document function: %v", err)
	}
	if err := VerifyModule(build(fn{attrs: func(a *Attrs) { a.Document, a.Traced = true, true }, vars: []code.Param{ok},
		body: []code.Stmt{matchLit()}})); err != nil {
		t.Errorf("a traced function that reads through the recording primitive: %v", err)
	}
	m = build(valid)
	m.Funcs[0].Attrs = nil
	if err := VerifyModule(m); err == nil || !strings.Contains(err.Error(), "no Flow attributes") {
		t.Fatalf("function without attributes: got %v", err)
	}
}
