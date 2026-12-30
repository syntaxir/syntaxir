package libprint

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// engineFile is the file of the printed compositions of the engine, relative to the root of
// the module.
const engineFile = "internal/runtime/state/call_exec.go"

// engineOperatorsFile is the file of the printed Operators Rule compositions of the engine.
const engineOperatorsFile = "internal/runtime/state/operators_exec.go"

// engineStreamFile is the file of the printed stream compositions of the engine.
const engineStreamFile = "internal/runtime/state/stream_exec.go"

// engineDocumentFile is the file of the printed Document compositions of the engine.
const engineDocumentFile = "internal/runtime/state/document_exec.go"

// engineClosureActionFile is the file of the printed action expression compositions of the closure backend.
const engineClosureActionFile = "internal/backend/closure/action_exec.go"

// engineVMActionFile is the file of the printed action expression compositions of the bytecode VM.
const engineVMActionFile = "internal/runtime/vm/action_exec.go"

// engineOn are the features of the engine's specializations: it keeps the bookkeeping of the
// examined input in every parse, has the missing-token mode and counts logical compute units. Its
// observation (tracing) is a tracked path of its own.
var engineOn = []string{exec.Document, exec.Missing, exec.Units}

// engineSpecs are the functions of the engine that the compositions replace.
var engineSpecs = []goSpec{
	{fn: "engineCall", on: engineOn, name: "Call"},
	{fn: "engineThresholdCall", on: engineOn, name: "ThresholdCall"},
	{fn: "firstCall", name: "FirstCall"},
	{fn: "engineCallDoc", on: engineOn, name: "callDoc"},
	{fn: "callBegin", on: engineOn, name: "CallBegin"},
	{fn: "callEnd", on: engineOn, name: "CallEnd"},
	{fn: "thresholdBegin", on: engineOn, name: "ThresholdBegin"},
	{fn: "thresholdEnd", on: engineOn, name: "ThresholdEnd"},
	{fn: "grow", on: []string{exec.Missing, exec.Units}, name: "grow"},
	// The engine's backends record the examined input where they read it, so its expectations are
	// specialized without the Document's touch of the unit at the expectation.
	{fn: "expect", on: []string{exec.Units}, name: "Expect"},
	{fn: "mergeExpected", on: []string{exec.Units}, name: "MergeExpected"},
	{fn: "keep", on: []string{exec.Units}, name: "Keep"},
}

// engineOperatorSpecs are the functions of the Operators Rule loop of the engine: the recursive forms
// of the closure backend and the bytecode VM, and the split forms of the iterative VM.
var engineOperatorSpecs = func() []goSpec {
	on := []string{exec.Units, exec.Missing}
	specs := []goSpec{
		{fn: "operatorsParse", on: on, name: "OperatorsRuleParse"},
		{fn: "operatorsLevel", on: on, name: "operatorsRuleLevel"},
		{fn: "operatorsExpr", on: on, name: "operatorsRuleExpr"},
		{fn: "operatorsNud", on: on, name: "operatorsRuleNud"},
		{fn: "longest", on: on, name: "Longest"},
		{fn: "skipTrivia", on: []string{exec.Missing}, name: "skipTrivia"},
		{fn: "reset", on: []string{exec.Missing}, name: "Reset"},
	}
	for _, s := range engineOperatorSplit {
		specs = append(specs, goSpec{fn: s, on: on, name: strings.ToUpper(s[:1]) + s[1:]})
	}
	return specs
}()

// engineOperatorSplit are the split forms of the Operators Rule loop.
var engineOperatorSplit = []string{"triviaBegin", "triviaEnd", "longestBegin", "longestNext", "longestStep", "nudBegin", "nudPrefix",
	"nudRhs", "nudNext", "nudOperand", "exprBegin", "exprStart", "exprLoop", "exprLed", "exprRhs", "activationBegin", "activationEnd"}

// engineStreamSpecs are the functions of the stream mechanism of the engine. Every backend, the
// iterative VM among them, delivers and commits an element in straight-line code that runs no rule
// body, so the compositions need no split form.
var engineStreamSpecs = []goSpec{
	{fn: "streamEmit", on: []string{exec.Stream}, name: "EmitStream"},
	{fn: "streamCommit", on: []string{exec.Stream}, name: "Commit"},
	{fn: "streamsIn", on: []string{exec.Stream}, name: "StreamsIn"},
}

// engineDocumentSpecs are the functions of the edits of a Document in the engine: the form a parse
// runs, which charges the edits it applies, and the form an edit runs, which has no parse to charge.
var engineDocumentSpecs = []goSpec{
	{fn: "memoAdvance", on: []string{exec.Document, exec.Units}, name: "AdvanceEntry"},
	{fn: "memoAdvance", on: []string{exec.Document}, name: "AdvanceEntry", plain: true},
	{fn: "runStart", on: runOn, name: "RunStart"},
	{fn: "runMore", on: runOn, name: "RunMore"},
	{fn: "runReuse", on: runOn, name: "runReuse"},
	{fn: "runPrefix", on: runOn, name: "RunPrefix"},
	{fn: "runResync", on: runOn, name: "RunResync"},
	{fn: "runTail", on: runOn, name: "RunTail"},
	{fn: "runNext", on: runOn, name: "RunNext"},
	{fn: "runBegin", on: runOn, name: "RunBegin"},
	{fn: "runEnd", on: runOn, name: "RunEnd"},
	{fn: "runFinish", on: runOn, name: "RunFinish"},
}

// runOn are the features of the engine's forms of the repetition runs of a Document.
var runOn = []string{exec.Document, exec.Budget}

// printEngine returns the Go file of the printed compositions for package state of the engine.
func printEngine(u file) (string, error) {
	return printEngineSpecs(u, engineSpecs)
}

// printEngineOperators returns the Go file of the printed Operators Rule compositions for package state of
// the engine.
func printEngineOperators(u file) (string, error) {
	return printEngineSpecs(u, engineOperatorSpecs)
}

// printEngineStream returns the Go file of the printed stream compositions for package state of the engine.
func printEngineStream(u file) (string, error) {
	return printEngineSpecs(u, engineStreamSpecs)
}

// printEngineDocument returns the Go file of the printed Document compositions for package state of the
// engine.
func printEngineDocument(u file) (string, error) { return printEngineSpecs(u, engineDocumentSpecs) }

// printEngineClosureActions returns the Go file of the action expression compositions for the closure backend, which
// holds an action expression as a site of its matcher with the action expression's program (state.ActionProgram).
func printEngineClosureActions(u file) (string, error) {
	return engineActions(u, "closure", &print.Target{Params: "p *state.Parser"}, "*actionSite", func(t, ctx string) string { return t + ".prog.Eval(" + ctx + ")" })
}

// printEngineVMActions returns the Go file of the action expression compositions for the bytecode VM, which holds an action expression
// as its index in the module's action expressions, whose programs (state.ActionProgram) it loads with the module.
func printEngineVMActions(u file) (string, error) {
	return engineActions(u, "vm", &print.Target{Recv: "vm *Program", Params: "p *state.Parser"}, "int", func(t, ctx string) string { return "vm.actionExprs[" + t + "].Eval(" + ctx + ")" })
}

// engineBackendFuncs are the compositions that each backend of the engine prints into its own
// package, without features, by engineActions.
var engineBackendFuncs = []string{"predicate", "bind"}

// engineBackendSpecs are the specializations of engineBackendFuncs.
var engineBackendSpecs = func() []goSpec {
	var specs []goSpec
	for _, fn := range engineBackendFuncs {
		specs = append(specs, goSpec{fn: fn})
	}
	return specs
}()

// engineActions prints the action expression compositions into a backend's own package, over what the backend
// calls an action expression: a backend evaluates action expressions in its own form, so a printed function reaches the
// evaluation with a direct call, and the composition costs no indirection on the path of a matcher.
// apply returns the application of the action expression t, printed, to the context ctx, printed: the one entry
// into the backend's action programs.
func engineActions(u file, pkg string, t *print.Target, actionExpr string, apply func(t, ctx string) string) (string, error) {
	m := u.module()
	var b strings.Builder
	fmt.Fprintf(&b, "// Code generated by internal/backend/codegen/golang/libprint; DO NOT EDIT.\n\npackage %s\n\nimport \"syntaxir.dev/sxir/internal/runtime/state\"\n", pkg)
	t.Source = "internal/ir/code/exec/compose"
	t.Handle = func(name string) string { return map[string]string{action.Action: actionExpr, exec.Datum: "any"}[name] }
	t.Apply = func(fn string, args []string) string { return apply(fn, args[0]) }
	t.Op = func(c *code.Call, a []string) string {
		if s, ok := engineActionOp(c.Callee, a, "state."); ok {
			return s
		}
		switch c.Callee {
		case "val.kind":
			return "state.ValKind(" + a[0] + ")"
		case "val.toBool":
			return a[0] + ".(bool)"
		case "env.bind":
			return fmt.Sprintf("p.Bind(%s, %s)", a[0], a[1])
		}
		panic("core: no engine action expression implementation of " + c.Callee)
	}
	for _, s := range engineBackendSpecs {
		f, err := u.fn(s)
		if err != nil {
			return "", err
		}
		src, err := print.Func(m, f, t)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
	}
	return b.String(), nil
}

// engineActionOp returns the engine's Go form of action.ctx and of the marks and drops of the elements gathered
// and the values made, given its printed arguments, or reports false for another operation. The backends
// print them into their own packages and the conformance bindings into package state, so qual qualifies a
// name of package state: "state." outside it and "" in it.
func engineActionOp(callee string, a []string, qual string) (string, bool) {
	switch callee {
	case "action.ctx":
		return "p.UseCtx(" + qual + "EvalCtx{P: p, Frame: p.Frame, Start: p.Pos, End: p.Pos, Cbase: len(p.Created)})", true
	case "action.created":
		return "len(p.Created)", true
	case "action.dropCreated":
		// Most action expressions create nothing, and the call is on the path of every matcher of an action expression.
		return fmt.Sprintf("if len(p.Created) > %s {\np.DropCreated(%[1]s)\n}", a[0]), true
	case "action.kids":
		return "len(p.KidStack)", true
	case "action.dropKids":
		return "p.DropKids(" + a[0] + ")", true
	case "action.elemsAbove":
		return "p.ElemsAbove(" + a[0] + ")", true
	case "action.keep":
		return fmt.Sprintf("p.KidStack = append(p.KidStack, %s[%s])", a[0], a[1]), true
	}
	return "", false
}

// printEngineSpecs returns the Go file of the printed functions specs, importing the packages that
// they name.
func printEngineSpecs(u file, specs []goSpec) (string, error) {
	m := u.module()
	var b strings.Builder
	for _, s := range specs {
		f, err := u.fn(s)
		if err != nil {
			return "", err
		}
		t := engineTarget()
		if s.plain {
			t.Recv = ""
		}
		src, err := print.Func(m, f, t)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
	}
	return "// Code generated by internal/backend/codegen/golang/libprint; DO NOT EDIT.\n\npackage state\n" + engineImports(b.String(), nil) + b.String(), nil
}

// engineTarget returns the Go implementation of the operations in the engine. The printed call
// protocol names its rule r and its context state c, which the implementations of memo.store,
// ctx.keep and grow.end read: a leader's result is the entry that its growth made (Parser.grown),
// and an entry made in a context comes from the heap (Parser.entry).
func engineTarget() *print.Target {
	t := &print.Target{Recv: "p *Parser", Source: "internal/ir/code/exec/compose"}
	handles := map[string]string{
		exec.Rule: "*Rule", exec.Value: "*valueimpl.Node", exec.Entry: "*MemoEntry", exec.Values: "KeyVals", exec.Errs: "RecEntry",
		exec.Mark: "ExpMark", exec.Set: "[]ExpID", exec.Kept: "[]ExpID", exec.ExpID: "ExpID",
		exec.Ctx: "CtxState", exec.Res: "*MemoEntry", exec.Grow: "GrowState", exec.CallState: "*CallState",
		exec.Frame: "*Frame", exec.Backtrack: "Mark", exec.Scope: "*Env", exec.Operators: "[]*OperatorsRuleOp",
		exec.Operator: "*OperatorsRuleOp", exec.Line: "*OperatorsRuleLine", exec.Attempt: "OperatorsRuleAttempt", exec.Carry: "OperatorsRuleCarry",
		exec.Dispatch: "*OperatorsRuleTable", exec.Row: "uint64",
		action.Seq: "[]*valueimpl.Node", exec.Datum: "any", exec.LongestState: "*LongestState", exec.NudState: "*NudState", exec.ExprState: "*ExprState", exec.EditLog: "[]DocEdit", exec.Run: "*RunState",
		action.Obj: "*valueimpl.Node", action.Name: "string", action.Str: "string", action.Act: "*EvalCtx", action.Fail: "error", action.Elem: "*valueimpl.Node",
		action.NodeType: "*nodes.NodeTypeKinds", action.FType: "*program.FieldType",
	}
	names := map[string]string{"engineCall": "Call", "engineCallDoc": "callDoc", "firstCall": "FirstCall", "callBegin": "CallBegin", "callEnd": "CallEnd", "grow": "grow",
		"engineThresholdCall": "ThresholdCall", "thresholdBegin": "ThresholdBegin", "thresholdEnd": "ThresholdEnd",
		"expect": "Expect", "keep": "Keep",
		// A kept set is a slice like the set of an isolation, so MergeExpected merges both.
		"mergeKept": "MergeExpected", "mergeExpected": "MergeExpected"}
	for _, specs := range [][]goSpec{engineOperatorSpecs, engineStreamSpecs, engineDocumentSpecs} {
		for _, s := range specs {
			names[s.fn] = s.name
		}
	}
	goActionNames(names)
	t.Handle = func(name string) string { return handles[name] }
	t.FuncName = func(name string) string { return names[name] }
	t.Reg = func(name string) string {
		return map[string]string{exec.Pos: "p.Pos", exec.Silent: "p.Silent", exec.Cut: "p.Cut"}[name]
	}
	// key is the memo key of the first four arguments of a memo operation, and whether its rule only a Document memoizes.
	key := func(a []string, docOnly string) string {
		return fmt.Sprintf("MemoKey{Rule: %s, Pos: %s, Min: %s, Env: %s.Env, MissingSilent: %[4]s.Missing, DocOnly: %s}", a[0], a[1], a[2], a[3], docOnly)
	}
	t.Op = func(c *code.Call, a []string) string {
		if s, ok := engineValueOp(c.Callee, a); ok {
			return s
		}
		if s, ok := engineActionOp(c.Callee, a, ""); ok {
			return s
		}
		// The records of the split forms of the Operators Rule loop have a Go field for each field.
		if rec, field, ok := strings.Cut(c.Callee, "."); ok && (rec == "oprLongest" || rec == "oprNud" || rec == "oprExpr") {
			if name, ok := strings.CutPrefix(field, "set"); ok && len(a) == 2 {
				return a[0] + "." + name + " = " + a[1]
			}
			return a[0] + "." + strings.ToUpper(field[:1]) + field[1:]
		}
		if s, ok := engineRunOp(c.Callee, a); ok {
			return s
		}
		switch c.Callee {
		case "stream.emits":
			return "p.Emit != nil"
		case "stream.start":
			return "p.StreamID"
		case "stream.check":
			return "if BudgetControlsEnabled {\np.Control.Check()\n}"
		// The report and the delivery run for every element, so they stay in the printed function: a
		// call for each costs rows with small elements up to 3% (record 065).
		case "stream.report":
			return "if p.Diagnostic != nil || p.DiagnosticTail.Limit > 0 {\np.streamReport()\n}"
		case "stream.deliver":
			// EmitCall marks only the callback's execution, so that a later fault of the VM keeps its
			// attribution. The element is final when made: no element of a repetition is marked
			// (core.Attrs.Own).
			return fmt.Sprintf("p.EmitCall = true\nerr := p.Emit(%[1]s)\np.EmitCall = false\nif err != nil {\npanic(Fatal{Err: err})\n}", a[0])
		case "stream.discard":
			return "p.Discard(" + a[0] + ")"
		case "stream.cutText":
			return "p.TextFloor = " + a[0]
		case "stream.release":
			return "p.streamRelease()"
		case "stream.dropRecords":
			return "p.streamDropRecords(" + a[0] + ")"
		case "stream.tail":
			return "p.DiagnosticTail.Limit > 0"
		case "stream.settleErrors":
			return "p.streamSettleErrors()"
		case "memo.floor":
			return "p.Memo.Base"
		case "memo.prune":
			return "p.PruneStreamMemo(" + a[0] + ")"
		case "depth.current":
			return "p.Depth"
		case "depth.enter":
			return "p.Enter()"
		case "depth.exit":
			return "p.Depth--"
		case "frame.mark":
			return "p.Mark()"
		case "frame.markPos":
			return a[0] + ".Pos"
		case "frame.markRec":
			return a[0] + ".Recovered"
		case "frame.markEnv":
			return a[0] + ".Env"
		case "frame.markTrail":
			return a[0] + ".Trail"
		case "frame.markMissing":
			return a[0] + ".missing"
		case "frame.undo":
			return fmt.Sprintf("p.UndoCaptures(%s)\np.Trail = cutStack(&p.peaks.trail, p.Trail, %[1]s)", a[0])
		case "frame.current":
			return "p.Frame"
		case "frame.use":
			return "p.Frame = " + a[0]
		case "frame.set":
			return fmt.Sprintf("p.SetCapture(%s, %s)", a[0], a[1])
		case "frame.close":
			return ""
		case "frame.open":
			if k, ok := c.Args[1].(*code.Const); ok && k.Value == false {
				return "p.NewFrame(" + a[0] + ")"
			}
			return "p.OpenFrame(" + a[0] + ", " + a[1] + ")"
		case "frame.slots":
			return "len(" + a[0] + ".Vals)"
		case "frame.save":
			return fmt.Sprintf("p.Saved = append(cutStack(&p.peaks.saved, p.Saved, 0), %s.Vals...)", a[0])
		case "frame.restore":
			return fmt.Sprintf("copy(%s.Vals, p.Saved)", a[0])
		case "env.restore":
			return "p.Env = " + a[0]
		case "opr.led":
			return a[0] + ".OperatorsRule.Led"
		case "opr.prefix":
			return a[0] + ".OperatorsRule.Prefix"
		case "opr.ledTable":
			return a[0] + ".OperatorsRule.LedTable"
		case "opr.prefixTable":
			return a[0] + ".OperatorsRule.PrefixTable"
		case "opr.dispatches":
			return a[0] + " != nil"
		case "opr.row":
			return "p.OperatorsRuleRow(" + a[0] + ")"
		case "opr.runs":
			return rowBit(a[0], a[1])
		case "opr.firsts":
			return "len(" + a[0] + ".Skip)"
		case "opr.first":
			return a[0] + ".Skip[" + a[1] + "]"
		case "opr.count":
			return "len(" + a[0] + ")"
		case "opr.at":
			return a[0] + "[" + a[1] + "]"
		case "opr.operands":
			return "len(" + a[0] + ".OperatorsRule.Operands)"
		case "opr.operand":
			return a[0] + ".OperatorsRule.Operands[" + a[1] + "]"
		case "opr.line":
			return a[0] + ".Line"
		case "opr.level":
			return a[0] + ".Level"
		case "opr.infix":
			return a[0] + ".Kind == program.OpInfix"
		case "opr.postfix":
			return a[0] + ".Kind == program.OpPostfix"
		case "opr.right":
			return a[0] + ".Assoc == program.AssocRight"
		case "opr.nonAssoc":
			return a[0] + ".Assoc == program.AssocNone"
		case "opr.scope":
			return "len(" + a[0] + ".Scope.Names)"
		case "opr.freshFrame":
			return a[0] + ".Scope.Fresh"
		case "opr.hasSkip":
			return a[0] + ".OperatorsRule.Skip != nil"
		case "opr.match":
			return a[0] + ".M(p)"
		case "opr.lineValue":
			return fmt.Sprintf("p.LineResult(%s, %s, %s, %s, %s, nil)", a[0], a[1], a[2], a[3], a[4])
		case "opr.build":
			return fmt.Sprintf("p.OperatorsRuleBuild(%s, &%s, %s, %s)", a[0], a[1], a[2], a[3])
		case "opr.attempt":
			return fmt.Sprintf("OperatorsRuleAttempt{Op: %s, Frame: %s, V: %s, Start: %s, End: p.Pos, Env: p.Env, Cut: %s, Errs: %s}",
				a[0], a[1], a[2], a[3], a[4], a[5])
		case "opr.attemptMissing":
			return fmt.Sprintf("OperatorsRuleAttempt{Op: %s, Frame: %s, V: %s, Start: %s, End: p.Pos, Env: p.Env, Cut: %s, Errs: %s, missing: p.MissingEvents(%s)}",
				a[0], a[1], a[2], a[3], a[4], a[5], a[6])
		case "opr.replay":
			return fmt.Sprintf("if p.Missing != nil || !%s.Errs.None() {\np.ApplyRecovered(&%[1]s)\n}", a[0])
		case "opr.found":
			return a[0] + ".Op != nil"
		case "opr.op", "opr.end", "opr.cut", "opr.env", "opr.errs":
			name := strings.TrimPrefix(c.Callee, "opr.")
			return a[0] + "." + strings.ToUpper(name[:1]) + name[1:]
		case "opr.setCutFailed":
			return "p.cutFailed = " + a[0]
		case "opr.cutFailed":
			return "p.cutFailed"
		case "opr.setNudBound":
			return "p.nudBound = " + a[0]
		case "opr.nudBound":
			return "p.nudBound"
		case "opr.setAfterEmpty":
			return "p.afterEmpty = " + a[0]
		case "opr.afterEmpty":
			return "p.afterEmpty"
		case "opr.canTake":
			return "p.CanTakeCarry(" + a[0] + ")"
		case "opr.take":
			return "p.TakeCarry(" + a[0] + ")"
		case "opr.keep":
			return fmt.Sprintf("p.KeepCarry(%s, %s, %s)", a[0], a[1], a[2])
		case "opr.carry":
			return "p.carry"
		case "opr.setCarry":
			return "p.carry = " + a[0]
		case "opr.clearCarry":
			return "p.carry = OperatorsRuleCarry{}"
		case "opr.recordFailure":
			return fmt.Sprintf("p.RecordCarryFailure(%s, %s)", a[0], a[1])
		case "opr.failed":
			return fmt.Sprintf("p.CarryFailed(%s, %s)", a[0], a[1])
		case "opr.backtrack":
			return "p.BacktrackCarry(" + a[0] + ")"
		case "rec.none":
			return a[0] + ".None()"
		case "budget.charge":
			if k, ok := c.Args[0].(*code.Const); ok && k.Value == uint64(1) {
				return "p.Spend()"
			}
			return "p.SpendN(" + a[0] + ")"
		case "budget.chargeKey":
			return "p.ChargeKey(" + a[0] + ")"
		case "budget.poll":
			return "p.Poll()"
		case "units.count":
			// The engine checks each count as it makes it (BudgetControl.Charge), which a parse may: a
			// check after it (units.check) then has nothing left to compare.
			if k, ok := c.Args[0].(*code.Const); ok && k.Value == uint64(1) {
				return "p.Spend()"
			}
			return "p.SpendN(" + a[0] + ")"
		case "units.check":
			return "p.CheckUnits()"
		case "units.key":
			return "p.ChargeKey(" + a[0] + ")"
		case "rec.entries":
			return "len(p.Recovered) - " + a[0]
		case "rule.cyclic":
			// Every count of the engine is checked (units.count), so every call is treated as one that
			// checks.
			return "true"
		case "doc.active":
			return "p.MemoAll"
		case "budget.freeBegin":
			return "p.FreeBegin(" + a[0] + ")"
		case "budget.freeEnd":
			return "p.FreeEnd(" + a[0] + ")"
		case "rule.docOnlyMemo":
			return "p.docOnlyMemo(" + a[0] + ")"
		case "call.tracked":
			return "p.Tr != nil && p.tracing()"
		case "call.track":
			return fmt.Sprintf("p.tracedCall(%s, %s)", a[0], a[1])
		case "seen.defers":
			return "p.DeferMemo"
		case "seen.first":
			return "p.Memo.first(" + a[1] + ", " + a[0] + ")"
		case "call.state":
			return "&CallState{}"
		case "call.save":
			return fmt.Sprintf("%s.start, %[1]s.min, %[1]s.key, %[1]s.ctx, %[1]s.rec, %[1]s.exp = %s, %s, %s, %s, %s, %s", a[0], a[1], a[2], a[3], a[4], a[5], a[6])
		case "call.saveThreshold":
			return fmt.Sprintf("%s.start, %[1]s.min, %[1]s.rec, %[1]s.exp = %s, %s, %s, %s", a[0], a[1], a[2], a[3], a[4])
		case "call.saveExamined":
			return fmt.Sprintf("%s.examined, %[1]s.low = %s, %s", a[0], a[1], a[2])
		case "call.saveMissing":
			return a[0] + ".missing = " + a[1]
		case "call.start", "call.min", "call.key", "call.ctx", "call.rec", "call.examined", "call.low", "call.missing":
			return a[0] + "." + strings.TrimPrefix(c.Callee, "call.")
		case "call.mark":
			return a[0] + ".exp"
		case "rule.memo":
			return "p.memoized(" + a[0] + ")"
		case "rule.leader":
			return a[0] + ".Leader"
		case "rule.plain":
			return "len(" + a[0] + ".Scope.Names) == 0"
		case "rule.positional":
			return a[0] + ".Positional"
		case "rule.threshold":
			return "p.thresholdRule(" + a[0] + ")"
		case "thr.enter":
			return "p.thrEnter(" + a[0] + ", " + a[1] + ")"
		case "thr.reach":
			return "p.ThrReach(" + a[0] + ")"
		case "thr.long":
			return "p.thrLong"
		case "thr.marked":
			return "p.thrMarked(" + a[0] + ")"
		case "thr.mark":
			return "p.thrMark(" + a[0] + ")"
		case "rule.id":
			return a[0] + ".ID"
		case "rule.seen":
			return a[0] + ".Seen"
		case "rule.invoke":
			return fmt.Sprintf("p.invoke(%s, %s)", a[0], a[1])
		case "rule.invokePlain":
			return fmt.Sprintf("p.InvokePlain(%s, %s)", a[0], a[1])
		case "rec.mark":
			return "len(p.Recovered)"
		case "rec.truncate":
			return "p.Recovered = cutStack(&p.peaks.recovered, p.Recovered, " + a[0] + ")"
		case "rec.since":
			return "p.RecSince(" + a[0] + ")"
		case "rec.add":
			return "p.RecAdd(" + a[0] + ")"
		case "missing.active":
			return "p.Missing != nil"
		case "missing.recompute":
			return "p.Missing != nil && " + a[0] + ".Missing"
		case "missing.mark":
			return "p.missingMark()"
		case "missing.newest":
			return "p.NewestMissing()"
		case "missing.activation":
			return "p.MissingActivation()"
		case "missing.setActivation":
			return "p.SetMissingActivation(" + a[0] + ")"
		case "missing.reset":
			return fmt.Sprintf("if p.Missing != nil {\np.ResetMissing(%s)\n}", a[0])
		case "missing.replay", "missing.replayResult":
			// A memo entry and a context result are both entries in the engine.
			return fmt.Sprintf("p.ReplayMissing(p.MissingSeedEvents(%s), %[1]s.Recs())", a[0])
		case "exp.isolate":
			return "p.Isolate(" + a[0] + ")"
		case "exp.isolateFrom":
			return "p.IsolateFrom(" + a[0] + ")"
		case "exp.unisolateFrom":
			return "p.UnisolateFrom(" + a[0] + ")"
		case "exp.unisolate":
			return "p.Unisolate(" + a[0] + ")"
		case "exp.farthest":
			return "p.Farthest"
		case "exp.recording":
			return "p.Expectations"
		case "exp.reset":
			return fmt.Sprintf("p.Farthest = %s\np.Exp = cutStack(&p.peaks.exp, p.Exp, p.ExpBase)\np.ExpBits = 0", a[0])
		case "exp.advance":
			return "p.Farthest = " + a[0]
		case "exp.advances":
			return "ExpectAdvance && !p.Expectations && len(p.Exp) != p.ExpBase"
		case "exp.fresh":
			return "len(p.Exp) == p.ExpBase"
		case "exp.placeholder":
			return "p.Exp = append(p.Exp, ExpFar)"
		case "exp.maybe":
			return fmt.Sprintf("(!ExpectationFilter || p.ExpBits&expBit(%s) != 0)", a[0])
		case "exp.count":
			return "len(p.Exp) - p.ExpBase"
		case "exp.at":
			return "p.Exp[p.ExpBase+" + a[0] + "]"
		case "exp.add":
			return fmt.Sprintf("p.ExpBits |= expBit(%s)\np.Exp = append(p.Exp, %[1]s)", a[0])
		case "exp.setCount", "exp.keptCount":
			return "len(" + a[0] + ")"
		case "exp.setAt", "exp.keptAt":
			return a[0] + "[" + a[1] + "]"
		case "exp.empty":
			return "nil"
		case "exp.last":
			return "p.LastKept"
		case "memo.far":
			return "int(" + a[0] + ".Far)"
		case "memo.expected":
			return a[0] + ".Exps()"
		case "memo.ok":
			return a[0] + ".Ok"
		case "memo.end":
			return "int(" + a[0] + ".End)"
		case "memo.silent":
			return a[0] + ".silent"
		case "memo.errs":
			return a[0] + ".Recs()"
		case "memo.value":
			return a[0] + ".Node"
		case "memo.examined":
			return "int(" + a[0] + ".Examined)"
		case "memo.before":
			// The entry's position is the call's (reuse): a lookup applied the edits to the entry.
			return "int(" + a[0] + ".From) < start"
		case "memo.setPresent":
			return fmt.Sprintf("%[1]s.setPresent(p.Memo, %[1]s.Present()|uint32(%[2]s.present))", a[0], a[1])
		case "memo.setExpected":
			return fmt.Sprintf("%[1]s.Far = int32(%[2]s)\n%[1]s.SetExps(p.Memo, %[3]s)", a[0], a[1], a[2])
		case "memo.pin":
			return a[0] + ".Positional = true"
		case "memo.seed":
			return a[0] + ".Growing"
		case "memo.from":
			return "int(" + a[0] + ".From)"
		case "memo.pinned":
			return a[0] + ".Positional"
		case "memo.applied":
			return "int(" + a[0] + ".Vgen())"
		case "memo.advance":
			// The lookups and the splice of the table give the entry its record of edits from the
			// table before they apply edits (MemoEntry.withExt), so that the table counts it; an entry
			// that no table holds takes one from the heap.
			return fmt.Sprintf("%[1]s.End += int32(%[4]s)\n%[1]s.From, %[1]s.Examined = int32(%[2]s), uint32(%[3]s)\n%[1]s.Far += int32(%[4]s)\nx := %[1]s.ext(nil)\nx.shift += int32(%[6]s)\nx.vgen = uint32(%[5]s)",
				a[0], a[1], a[2], a[3], a[4], a[5])
		case "edit.count":
			return "len(" + a[0] + ")"
		case "edit.start":
			return a[0] + "[" + a[1] + "].Start"
		case "edit.end":
			return a[0] + "[" + a[1] + "].End"
		case "edit.delta", "edit.shift":
			// The engine's offsets are its positions, so an edit shifts both alike.
			return a[0] + "[" + a[1] + "].Delta"
		case "doc.touch":
			return "p.touch(" + a[0] + ")"
		case "doc.touchFrom":
			return "p.lw = Min2(p.lw, " + a[0] + ")"
		case "doc.low":
			return "p.lw"
		case "doc.examined":
			return "p.Hw"
		case "doc.reused":
			return "p.Stats.Reused++"
		case "doc.evaluated":
			return "p.Stats.Evaluated++"
		case "doc.leave":
			// The binding level of a call is named min: the low end is lowered without the builtin.
			return fmt.Sprintf("p.Hw = max(%s, p.Hw)\np.lw = Min2(%s, p.lw)", a[0], a[1])
		case "ctx.found":
			return a[0] + " != nil"
		case "ctx.ok":
			return a[0] + ".Ok"
		case "ctx.value":
			return a[0] + ".Node"
		case "ctx.end":
			return "int(" + a[0] + ".End)"
		case "ctx.errs":
			return a[0] + ".Recs()"
		case "ctx.far":
			return "int(" + a[0] + ".Far)"
		case "ctx.expected":
			return a[0] + ".Exps()"
		case "ctx.examined":
			return "int(" + a[0] + ".Examined)"
		case "ctx.before":
			return "int(" + a[0] + ".From) < " + a[1]
		case "ctx.allows":
			return fmt.Sprintf("(!%s.ctx || p.ctxAllows(&%[1]s, %s))", a[0], a[1])
		case "ctx.active":
			return a[0] + ".ctx"
		case "ctx.lookup":
			return fmt.Sprintf("p.ctxLookup(&%s, %s, %s, %s)", a[0], a[1], a[2], a[3])
		case "ctx.push":
			return fmt.Sprintf("if %s.framed {\np.pushFrame(p.Pos, %[1]s.gp)\n}", a[0])
		case "ctx.done":
			return fmt.Sprintf("if %s.framed {\np.mergeDeps(%[1]s.ds)\n}", a[0])
		case "ctx.readsBegin":
			return a[0] + ".outerReads, p.readSeed = p.readSeed, false"
		case "memo.keepRead":
			return a[0] + ".setReadSeed(p.readSeed)"
		case "ctx.readsEnd":
			return "p.readSeed = p.readSeed || " + a[0] + ".outerReads"
		case "ctx.replayRead":
			return "p.replayRead(" + a[0] + ")"
		case "ctx.storeMemo":
			return "storeMemo"
		case "ctx.storeCtx":
			return "storeCtx"
		case "grow.begin":
			return fmt.Sprintf("p.GrowBegin(p.GrowKey(%s, %s), %[1]s)", a[0], a[1])
		case "grow.ctx":
			return a[0] + ".ctx"
		case "grow.longer":
			return fmt.Sprintf("p.growLonger(&%s, %s)", a[0], a[1])
		case "grow.adopt":
			return fmt.Sprintf("p.growAdopt(&%s, %s, %s)", a[0], a[1], a[2])
		case "grow.memoStep":
			return "p.growMemoStep(&" + a[0] + ")"
		case "grow.isolate":
			return "p.growIsolate(&" + a[0] + ")"
		case "grow.keepStep":
			return fmt.Sprintf("p.growKeepStep(&%s, %s, %s, %s)", a[0], a[1], a[2], a[3])
		case "grow.grew":
			return fmt.Sprintf("p.growGrew(&%s, %s)", a[0], a[1])
		case "grow.adoptStep":
			return fmt.Sprintf("p.growAdoptStep(&%s, %s)", a[0], a[1])
		case "grow.end":
			return "p.growEnd(r, &" + a[0] + ")"
		}
		panic("core: no engine implementation of " + c.Callee)
	}
	t.Negate = func(c *code.Call, a []string) (string, bool) {
		switch c.Callee {
		case "opr.found":
			return a[0] + ".Op == nil", true
		case "opr.hasSkip":
			return a[0] + ".OperatorsRule.Skip == nil", true
		case "opr.infix":
			return a[0] + ".Kind != program.OpInfix", true
		case "rec.none":
			return "!" + a[0] + ".None()", true
		case "memo.pinned":
			return "!" + a[0] + ".Positional", true
		}
		return "", false
	}
	t.Stmt = func(c *code.Call, a []string, dst []string, define bool) (string, bool) {
		op := " = "
		if define {
			op = " := "
		}
		if c.Callee == "opr.skip" {
			return fmt.Sprintf("_, %s%s%s.OperatorsRule.Skip(p)", dst[0], op, a[0]), true
		}
		switch c.Callee {
		case "memo.lookup":
			e, found := dst[0], dst[1]
			if found == "_" {
				panic("core: the engine's memo.lookup needs its found result")
			}
			// A Document applies its edits to an entry when the entry is found (AdvanceEntry).
			return fmt.Sprintf("%s, %s%sp.MemoGet(%s)\nif %[2]s && %[1]s.Vgen() != p.Gen && !p.AdvanceEntry(%[1]s.withExt(p.Memo), p.Edits[:p.Gen]) {\n%[2]s = false\n}",
				e, found, op, key(a, a[4])), true
		case "ctx.enter":
			// The context of a call of a rule of no cycle, or outside every growth, is empty.
			cs, seed := dst[0], dst[1]
			s := ""
			if define {
				s = fmt.Sprintf("var %s CtxState\nvar %s *MemoEntry\n", cs, seed)
			}
			return s + fmt.Sprintf("if %[1]s.Cycle != 0 && len(p.gamma) != 0 {\n%[2]s = p.ctxEnter(&%[3]s, %[1]s, %[4]s)\n}", a[0], seed, cs, a[1]), true
		case "env.key":
			// The values of the variables are read only for a rule that reads some (Parser.keyVals).
			return fmt.Sprintf("%s%sKeyVals{Missing: p.Missing != nil && %s.Missing && p.Silent > 0}\nif len(%[3]s.Vars) > 0 {\n%[1]s.Env = p.memoEnv(%[3]s)\n}", dst[0], op, a[0]), true
		case "doc.enter":
			return fmt.Sprintf("%s, %s%sp.Hw, p.lw\np.Hw, p.lw = %s, %[4]s", dst[0], dst[1], op, a[0]), true
		case "doc.move":
			if len(dst) != 0 && dst[0] != "_" {
				panic("core: the engine moves every value; doc.move has no result to read")
			}
			return fmt.Sprintf("if %s.shift() != 0 {\np.shiftResult(%[1]s)\n}", a[0]), true
		case "ctx.pop":
			return fmt.Sprintf("%s%sstoreMemo\nif %s.ctx {\n%[1]s = p.ctxPop(&%[3]s)\n}", dst[0], op, a[0]), true
		case "memo.store":
			e := dst[0]
			decl := ""
			if define {
				decl = "var " + e + " *MemoEntry\n"
			}
			put := key(a, a[9])
			if exec.ThresholdEntry(c) {
				// Only the entry of a threshold rule leaves a table kept by entry; no Document compares its key by assignment.
				put = strings.Replace(put, "DocOnly: false", "Threshold: true", 1)
			}
			return fmt.Sprintf(`%[1]sif r.Leader {
%[2]s, p.grown = p.grown, nil
} else {
%[2]s = p.entry(c.ctx)
%[2]s.reset(MemoEntry{Node: %[3]s, Ok: %[4]s, End: int32(%[5]s), silent: %[6]s})
%[2]s.setVgen(p.Memo, p.Gen)
%[2]s.SetRecs(p.Memo, %[7]s)
}
%[2]s = p.MemoPut(%[8]s, %[2]s)`, decl, e, a[7], a[4], a[5], a[6], a[8], put), true
		case "exp.copy":
			// The kept sets fill append-only chunks of the arena.
			return fmt.Sprintf(`if cap(p.Arena)-len(p.Arena) < len(%[1]s) {
// A new chunk; the previous one lives while sets in it remain.
p.Arena = make([]ExpID, 0, p.chunkLen(len(%[1]s), 1024))
p.MemUsed += uint64(cap(p.Arena)) * expIDBytes
}
off := len(p.Arena)
p.Arena = appendSpend(p, p.Arena, %[1]s)
p.LastKept = p.Arena[off:len(p.Arena):len(p.Arena)]
%[2]s%[3]sp.LastKept`, a[0], dst[0], op), true
		case "memo.examine":
			// The engine records the start of the examined input, the low end that before compares
			// with the position: a call examines at most the unit before its position, so the start
			// is the position or the unit before it (TestDocumentEntriesExamineFromTheirPosition).
			return fmt.Sprintf("%[1]s.Examined, %[1]s.From, %[1]s.Positional = uint32(%s), int32(p.lw), false", a[0], a[2]), true
		case "ctx.keep":
			// c, r, pos, min, key, ok, end, silent, value, errs, far, kept
			return fmt.Sprintf(`var e *MemoEntry
if r.Leader {
e = p.leaderEntry()
} else {
e = new(MemoEntry)
*e = MemoEntry{Node: %s, Ok: %s, End: int32(%s), Examined: uint32(p.Hw), From: int32(p.lw), silent: %s, Positional: r.Positional}
e.setVgen(p.Memo, p.Gen)
e.SetRecs(p.Memo, %s)
}
e.Far = int32(%s)
e.SetExps(p.Memo, %s)
p.ctxKeep(&%s, %s, %s, %s, %s, e)`, a[8], a[5], a[6], a[7], a[9], a[10], a[11], a[0], a[1], a[2], a[3], a[4]), true
		}
		return "", false
	}
	return t
}

// engineImportPaths are the packages that the printed engine code may name, by package name.
var engineImportPaths = []struct{ name, path string }{
	{"program", "syntaxir.dev/sxir/internal/runtime/program"},
	{"nodes", "syntaxir.dev/sxir/internal/runtime/nodes"},
	{"valueimpl", "syntaxir.dev/sxir/pkg/runtime/value/impl"},
	{"sxirvalue", "syntaxir.dev/sxir/pkg/runtime/value"},
	{"sxirinput", "syntaxir.dev/sxir/pkg/runtime/input"},
	{"sxirruntime", "syntaxir.dev/sxir/pkg/runtime"},
	{"sxirinstrument", "syntaxir.dev/sxir/pkg/runtime/instrument"},
}

// libImportPaths are the packages that the printed code of the Go library may name, by package
// name.
var libImportPaths = []struct{ name, path string }{
	{"valueimpl", "syntaxir.dev/sxir/pkg/runtime/value/impl"},
	{"sxirvalue", "syntaxir.dev/sxir/pkg/runtime/value"},
	{"sxirinput", "syntaxir.dev/sxir/pkg/runtime/input"},
	{"sxirruntime", "syntaxir.dev/sxir/pkg/runtime"},
	{"sxirinstrument", "syntaxir.dev/sxir/pkg/runtime/instrument"},
}

// engineImports returns the import declaration of printed engine code: the standard packages std
// and the packages of engineImportPaths that body names.
func engineImports(body string, std []string) string {
	return printedImports(body, std, engineImportPaths)
}

// libImports returns the import declaration of printed code of the Go library: the standard
// packages std and the packages of libImportPaths that body names.
func libImports(body string, std []string) string {
	return printedImports(body, std, libImportPaths)
}

// printedImports returns the import declaration of printed code: the standard packages std and the
// packages of own that body names.
func printedImports(body string, std []string, ownPaths []struct{ name, path string }) string {
	var paths []string
	for _, p := range std {
		paths = append(paths, strconv.Quote(p))
	}
	var used []struct{ name, path string }
	for _, p := range ownPaths {
		if regexp.MustCompile(`\b` + p.name + `\.[A-Z]`).MatchString(body) {
			used = append(used, p)
		}
	}
	sort.Slice(used, func(i, j int) bool { return used[i].path < used[j].path })
	var own []string
	for _, p := range used {
		// a package whose name in printed code is not the last element of its path is named
		if p.name != p.path[strings.LastIndex(p.path, "/")+1:] {
			own = append(own, p.name+" "+strconv.Quote(p.path))
		} else {
			own = append(own, strconv.Quote(p.path))
		}
	}
	if len(paths) > 0 && len(own) > 0 {
		paths = append(paths, "")
	}
	paths = append(paths, own...)
	switch len(paths) {
	case 0:
		return ""
	case 1:
		return "\nimport " + paths[0] + "\n"
	}
	return "\nimport (\n\t" + strings.ReplaceAll(strings.Join(paths, "\n\t"), "\n\t\n", "\n\n") + "\n)\n"
}

// engineRunOp returns the engine's Go form of a host operation of the repetition runs of a Document
// (state/resume.go), given its printed arguments, or reports false for another operation.
func engineRunOp(callee string, a []string) (string, bool) {
	name, ok := strings.CutPrefix(callee, "run.")
	if !ok {
		if callee == "doc.log" {
			return "p.Edits[:p.Gen]", true
		}
		return "", false
	}
	for _, f := range exec.RunFields() {
		if name == f.Name {
			return a[0] + "." + strings.ToUpper(f.Name[:1]) + f.Name[1:], true
		}
		if name == "set"+strings.ToUpper(f.Name[:1])+f.Name[1:] {
			return a[0] + "." + strings.ToUpper(f.Name[:1]) + f.Name[1:] + " = " + a[1], true
		}
	}
	elem := map[string]string{"oldStart": "Start", "oldEnd": "end", "oldFrom": "From", "oldExamined": "examined", "oldFar": "far", "oldKept": "exp"}
	if f, ok := elem[name]; ok {
		return a[0] + ".Old[" + a[1] + "]." + f, true
	}
	switch name {
	case "init":
		return "p.RunInit(" + strings.Join(a, ", ") + ")", true
	case "takeHere":
		return "p.runTakeHere(" + a[0] + ")", true
	case "previous":
		return "p.LastRuns != nil && p.Gen > 0", true
	case "takeLast":
		return "p.runTakeLast(" + strings.Join(a, ", ") + ")", true
	case "oldCount":
		return "len(" + a[0] + ".Old)", true
	case "take":
		return "p.runTake(" + strings.Join(a, ", ") + ")", true
	case "resumed":
		return "p.Stats.Reused++\np.Resumed++", true
	case "add":
		return "p.runAdd(" + strings.Join(a, ", ") + ")", true
	case "clean":
		return "p.runClean(" + a[0] + ")", true
	case "readSeed":
		return "p.readSeedIn(" + a[0] + ")", true
	case "minimum":
		return "p.tune.minRecorded()", true
	case "record":
		return "p.runRecord(" + a[0] + ")", true
	}
	panic("core: no engine implementation of " + callee)
}
