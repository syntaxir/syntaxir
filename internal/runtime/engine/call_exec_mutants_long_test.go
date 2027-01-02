//go:build sxir_long

package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestCallProtocolMutantsFail is the negative control of the tests of the engine's call protocol,
// which is printed from Exec IR (internal/runtime/state/call_exec.go): each mutant breaks one part of the protocol
// in a copy of the printed file, and the tests named for it must fail when they build with the
// copy in place of the file.
func TestCallProtocolMutantsFail(t *testing.T) {
	const reuse = "if found && (!c.ctx || p.ctxAllows(&c, e)) && (!e.silent() || p.Silent > 0) && "
	const examine = "draft.examine(p.lw < start, p.Hw)"
	const route = "\tif store == storeMemo {\n"
	runPrintedMutants(t, "internal/runtime/state/call_exec.go", []printedMutant{
		{"a failed call keeps its recovered errors",
			[]printedEdit{{"if !r.Leader && !ok {\n\t\tp.Recovered = cutStack(&p.peaks.recovered, p.Recovered, rec)\n", "if !r.Leader && !ok {\n"}},
			"^TestDocumentFailedEntriesHoldNoErrors$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"an entry examines no input beyond its position",
			[]printedEdit{{examine, "draft.examine(p.lw < start, start)"}},
			"^TestDocumentMatchesFreshParse$", []string{"."}},
		{"an entry examines nothing before its position",
			[]printedEdit{{examine, "draft.examine(false, p.Hw)"}},
			"^TestDocumentEntriesExamineFromTheirPosition$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"a call reuses a result evaluated in a lookahead",
			[]printedEdit{{reuse, "if found && (!c.ctx || p.ctxAllows(&c, e)) && true && "}},
			"^TestMemoLookaheadStateEvaluations$", []string{"."}},
		{"a call in a context ignores the growths present",
			[]printedEdit{{reuse, "if found && true && (!e.silent() || p.Silent > 0) && "}},
			"^TestLeftRecursionMemberMemoStale$", []string{"."}},
		{"a call leaves the examined end of its caller",
			[]printedEdit{{"p.Hw = max(oldExamined, p.Hw)", "p.Hw = oldExamined"}},
			"^TestDocumentMatchesFreshParse$", []string{"."}},
		{"a result that goes nowhere is stored in the memo",
			[]printedEdit{{route, "\tif store != storeCtx {\n"}},
			"^TestBudgetUnrecordedContextCalls$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"a result that read a growing seed is stored in the memo",
			[]printedEdit{{route, "\tif store != storeNowhere {\n"}},
			"^TestLeftRecursionMemberMemoStale$", []string{"."}},
		{"a call takes its recovered errors before it keeps its expectations",
			[]printedEdit{
				{"\tfar, inner := p.Unisolate(m)\n\tkept := p.Keep(inner)\n\tstore := storeMemo\n",
					"\terrs := p.RecSince(rec)\n\tfar, inner := p.Unisolate(m)\n\tkept := p.Keep(inner)\n\tstore := storeMemo\n"},
				{"recs: p.RecSince(rec)}", "recs: errs}"},
				{"Errs: p.RecSince(rec)}", "Errs: errs}"},
			},
			"^TestBudgetCallEndChargesErrorsAfterExpectations$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
}

// TestExpectationRecordMutantsFail is the negative control of the tests of the engine's expectation
// record, which is printed from Exec IR into the same file as the call protocol. The conformance cases
// bind the record's operations, not the compositions printed from them, so these mutants are what
// binds the printed code. Two edits are left out because they change nothing: without expectations a
// record holds at most the placeholder and its filter stays empty, so a merge past the farthest
// position that keeps the record or the filter leaves the state that resetting them gives. The filter
// only spares the scan of the record: an expectation that scans it whatever the filter says, or a
// filter kept past the farthest failure, records what the filter would, and since neither the scan, a
// merge nor the comparison with the set kept last is an event of the compute units
// (spec/runtime/parsing.md#compute-units), those edits change no result and no count either.
func TestExpectationRecordMutantsFail(t *testing.T) {
	const (
		dropped   = "if p.Silent > 0 || pos < p.Farthest {\n\t\treturn"
		reset     = "\n\t\tp.Exp = cutStack(&p.peaks.exp, p.Exp, p.ExpBase)\n\t\tp.ExpBits = 0\n"
		off       = "\tif !p.Expectations {\n\t\tif len(p.Exp) == p.ExpBase {\n\t\t\tp.Exp = append(p.Exp, ExpFar)\n\t\t}\n\t\treturn\n\t}\n"
		mergeOff  = "if !(p.Silent > 0 || far < p.Farthest) {"
		mergeFill = "\t\t\t\tif len(p.Exp) == p.ExpBase {\n\t\t\t\t\tp.Exp = append(p.Exp, ExpFar)\n\t\t\t\t}\n"
		last      = "\tp.LastKept = p.Arena[off:len(p.Arena):len(p.Arena)]\n"

		scan   = "^TestBudgetExpectationCollisionScanBudgetsAndShortCircuits$"
		filter = "^TestBudgetExpectationFilterFollowsTheRecord$"
		merge  = "^TestBudgetMergeExpectedForwardAliasAndBudgets$"
		noExp  = "^TestBudgetMergeExpectedWithoutExpectations$"
		unrec  = "^TestBudgetUnrecordedContextCalls$"
		kept   = "^TestBudgetExpectationKeepSnapshotsAndAtomicCopy$"
		chunks = "^TestBudgetExpectationKeepFillsChunks$"
	)
	here := []string{"syntaxir.dev/sxir/internal/runtime/state"}
	mutants := []printedMutant{
		{"an expectation in a lookahead is recorded",
			[]printedEdit{{dropped, "if pos < p.Farthest {\n\t\treturn"}}, scan, here},
		{"an expectation before the farthest failure is recorded",
			[]printedEdit{{dropped, "if p.Silent > 0 {\n\t\treturn"}}, scan, here},
		{"an expectation past the farthest failure leaves the position",
			[]printedEdit{{"\t\tp.Farthest = pos\n\t\tp.Exp = cutStack(&p.peaks.exp, p.Exp, p.ExpBase)\n", "\t\tp.Exp = cutStack(&p.peaks.exp, p.Exp, p.ExpBase)\n"}}, merge, here},
		{"an expectation past the farthest failure keeps the entries",
			[]printedEdit{{reset, "\n\t\tp.ExpBits = 0\n"}}, merge, here},
		{"a record without expectations has no placeholder",
			[]printedEdit{{off, "\tif !p.Expectations {\n\t\treturn\n\t}\n"}}, unrec, here},
		{"a record without expectations records them",
			[]printedEdit{{off, ""}}, unrec, here},
		{"a repeated expectation joins the record",
			[]printedEdit{{"\t\t\tif p.Exp[p.ExpBase+i] == id {\n\t\t\t\treturn\n\t\t\t}\n", "\t\t\t_ = i\n"}}, scan, here},
		{"the scan reads the enclosing record",
			[]printedEdit{{"for i = 0; i < (len(p.Exp) - p.ExpBase); i++ {\n\t\t\tif p.Exp[p.ExpBase+i] == id {",
				"for i = 0; i < len(p.Exp); i++ {\n\t\t\tif p.Exp[i] == id {"}}, filter, here},
		{"an added expectation stays out of the filter",
			[]printedEdit{{"\tp.ExpBits |= expBit(id)\n", ""}}, filter, here},
		{"a merge without expectations ignores a lookahead",
			[]printedEdit{{mergeOff, "if !(far < p.Farthest) {"}}, noExp, here},
		{"a merge without expectations ignores the farthest failure",
			[]printedEdit{{mergeOff, "if !(p.Silent > 0) {"}}, noExp, here},
		{"a merge without expectations leaves the position",
			[]printedEdit{{"\t\t\t\t\tp.Farthest = far\n", ""}}, noExp, here},
		{"a merge without expectations has no placeholder",
			[]printedEdit{{mergeFill, ""}}, noExp, here},
		{"a merge without expectations grows a placeholder for each",
			[]printedEdit{{mergeFill, "\t\t\t\tp.Exp = append(p.Exp, ExpFar)\n"}}, noExp, here},
		{"an empty set is kept like the last",
			[]printedEdit{{"\tif n == 0 {\n\t\treturn nil\n\t}\n\tlast := p.LastKept\n", "\tlast := p.LastKept\n"}}, kept, here},
		{"a prefix of the set kept last reuses it",
			[]printedEdit{{"\tif len(last) != n {\n", "\tif len(last) < n {\n"}}, chunks, here},
		{"a set of the same length reuses the last",
			[]printedEdit{{"\t\tif last[i] != s[i] {\n\t\t\tgoto copy\n\t\t}\n", "\t\t_ = last[i]\n"}}, kept, here},
		{"an equal set is copied",
			[]printedEdit{{"\treturn last\ncopy:\n", "\tgoto copy\ncopy:\n"}}, kept, here},
		{"a chunk charges no memory",
			[]printedEdit{{"\t\tp.MemUsed += uint64(cap(p.Arena)) * expIDBytes\n", ""}}, chunks, here},
		{"a chunk is smaller than a large set",
			[]printedEdit{{"p.chunkLen(len(s), 1024)", "1024"}}, chunks, here},
		{"a set overflows the room left in the chunk",
			[]printedEdit{{"if cap(p.Arena)-len(p.Arena) < len(s) {", "if cap(p.Arena) < len(s) {"}}, chunks, here},
		{"a copy does not become the set kept last",
			[]printedEdit{{last + "\tk := p.LastKept\n\treturn k\n", "\tk := p.Arena[off:len(p.Arena):len(p.Arena)]\n\treturn k\n"}}, kept, here},
		{"a kept set can grow into the next",
			[]printedEdit{{last, "\tp.LastKept = p.Arena[off:len(p.Arena)]\n"}}, kept, here},
	}
	if !state.ExpectationFilter {
		// The reference build (sxir_reference_expectation_filter) never consults the filter, so an
		// expectation left out of it changes nothing there and the mutant has nothing to kill. The
		// default build still runs it.
		const unread = "an added expectation stays out of the filter"
		t.Logf("skipping %q: the reference build never consults the filter", unread)
		mutants = slices.DeleteFunc(mutants, func(m printedMutant) bool { return m.name == unread })
	}
	runPrintedMutants(t, "internal/runtime/state/call_exec.go", mutants)
	// With the advance, a failure that records no expectations reaches the record path only when the
	// record is fresh, so the placeholder is always added once there and growing it for each failure
	// changes nothing. The reference build (sxir_reference_expect_advance) takes the record path for every
	// failure, so the mutant is judged in that build.
	runPrintedMutantsFlags(t, "internal/runtime/state/call_exec.go", nil, "-tags=sxir_reference_expect_advance", []printedMutant{
		{"a record without expectations grows a placeholder for each",
			[]printedEdit{{"\tif !p.Expectations {\n\t\tif len(p.Exp) == p.ExpBase {\n", "\tif !p.Expectations {\n\t\tif true {\n"}}, unrec, here},
	})
}

// TestOperatorsLoopMutantsFail is the negative control of the tests of the Operators Rule loop, whose
// recursive and split forms are printed into internal/runtime/state/operators_exec.go. Each row breaks one function of
// the file; most fail the direct tests of both forms, and the rest fail the test named for them. Four
// edits are left out because they change nothing. A prefix or a postfix match that consumes nothing
// is no candidate, so a postfix application always moves past where the iteration started, and the
// recursive and the split test for no progress after one cannot fire. LongestStep saves the frame
// and the cut flag of its caller after restoring them from the record, so not saving them again
// leaves the same values.
func TestOperatorsLoopMutantsFail(t *testing.T) {
	const path = "internal/runtime/state/operators_exec.go"
	_, src := mutanttest.Source(t, path)
	groups := []struct {
		tests, pkg string
		mutants    [][]funcEdit
	}{
		{"^TestOperators", "syntaxir.dev/sxir/internal/runtime/state", [][]funcEdit{
			{{"operatorsRuleLevel", "\tp.Depth--\n", ""}},
			{{"operatorsRuleExpr", "if !ok {\n\t\treturn nil, false\n\t}\n\tled :=", "if false && !ok {\n\t\treturn nil, false\n\t}\n\tled :="}},
			{{"operatorsRuleExpr", "if len(led) == 0 {", "if false {"}},
			{{"operatorsRuleExpr", "level <= min ||", "level < min ||"}},
			{{"operatorsRuleExpr", "(op.Assoc == program.AssocNone) && level == lastNone", "false && level == lastNone"}},
			{{"operatorsRuleExpr", "\t\tp.Pos = a.End\n", ""}},
			{{"operatorsRuleExpr", "\t\tp.Env = a.Env\n", ""}},
			{{"operatorsRuleExpr", "if p.Missing != nil || !a.Errs.None() {", "if !a.Errs.None() {"}},
			{{"operatorsRuleExpr", "lhs, nil)\n\t\t\tlastNone = -1\n", "lhs, nil)\n"}},
			{{"operatorsRuleExpr", "\t\t\tcontinue\n\t\t}\n\t\trmin", "\t\t}\n\t\trmin"}},
			{{"operatorsRuleExpr", "rmin := level\n\t\tif op.Assoc == program.AssocRight {", "rmin := level\n\t\tif true {"}},
			{{"operatorsRuleExpr", "\t\t\tp.Reset(m0)\n\t\t\tbreak\n\t\t}\n\t\tlhs = p", "\t\t\tbreak\n\t\t}\n\t\tlhs = p"}},
			{{"operatorsRuleExpr", "lhs, rhs)\n\t\tlastNone = -1\n", "lhs, rhs)\n"}},
			{{"operatorsRuleExpr", "\t\t\tlastNone = level\n", ""}},
			{{"operatorsRuleExpr", "\t\tif p.Pos == start {\n\t\t\tbreak\n\t\t}\n\t}\n\treturn lhs", "\t}\n\treturn lhs"}},
			{{"ExprStart", "if !ok {", "if false && !ok {"}},
			{{"ExprStart", "if len(r.OperatorsRule.Led) == 0 {", "if false {"}},
			{{"ExprLed", "level <= st.Min ||", "level < st.Min ||"}},
			{{"ExprLed", "(op.Assoc == program.AssocNone) && level == st.LastNone", "false"}},
			{{"ExprLed", "\tp.Pos = st.A.End\n", ""}},
			{{"ExprLed", "\tp.Env = st.A.Env\n", ""}},
			{{"ExprLed", "if p.Missing != nil || !st.A.Errs.None() {", "if !st.A.Errs.None() {"}},
			{{"ExprLed", "st.Lhs, nil)\n\t\tst.LastNone = -1\n", "st.Lhs, nil)\n"}},
			{{"ExprLed", "rmin := level\n\tif op.Assoc == program.AssocRight {", "rmin := level\n\tif true {"}},
			{{"ExprRhs", "\t\tp.Reset(st.M0)\n\t\treturn true, true\n", "\t\treturn true, true\n"}},
			{{"ExprRhs", "\t\tst.LastNone = level\n", ""}},
			{{"ExprRhs", "\tif p.Pos == st.M0.Pos {\n\t\treturn true, true\n\t}\n", ""}},
			// The bound of the loop: the tightest level that may follow the start or the last operator.
			{{"operatorsRuleExpr", "level > bound ||", "level > bound && false ||"}},
			{{"operatorsRuleExpr", "bound := p.nudBound", "bound := 1073741824"}},
			{{"operatorsRuleExpr", "\t\t\tbound = 1073741824\n", ""}},
			{{"operatorsRuleExpr", "\t\tbound = rbound\n", ""}},
			{{"operatorsRuleExpr", "rbound := level\n\t\tif op.Assoc == program.AssocRight {", "rbound := level\n\t\tif false {"}},
			{{"ExprLed", "level <= st.Min || level > st.Bound ||", "level <= st.Min ||"}},
			{{"ExprStart", "\tst.Bound = p.nudBound\n", "\tst.Bound = 1073741824\n"}},
			{{"ExprLed", "\t\tst.Bound = 1073741824\n", ""}},
			{{"ExprRhs", "\tst.Bound = rbound\n", ""}},
			{{"ExprRhs", "rbound := level\n\tif op.Assoc == program.AssocRight {", "rbound := level\n\tif false {"}},
			{{"operatorsRuleNud", "\t\t\tp.nudBound = a.Op.Level\n", "\t\t\tp.nudBound = 1073741824\n"}},
			{{"operatorsRuleNud", "\t\t\tp.nudBound = 1073741824\n", "\t\t\tp.nudBound = 0\n"}},
			{{"NudRhs", "\t\tp.nudBound = st.A.Op.Level\n", "\t\tp.nudBound = 1073741824\n"}},
			{{"NudOperand", "\t\tp.nudBound = 1073741824\n", "\t\tp.nudBound = 0\n"}},
			{{"operatorsRuleNud", "\tp.skipTrivia(r)\n", ""}},
			{{"operatorsRuleNud", "\t\tp.Pos = a.End\n", ""}},
			{{"operatorsRuleNud", "\t\tp.Env = a.Env\n", ""}},
			{{"operatorsRuleNud", "if p.Missing != nil || !a.Errs.None() {", "if !a.Errs.None() {"}},
			{{"operatorsRuleNud", "\t\tp.Cut = false\n", ""}},
			{{"operatorsRuleNud", "\t\tp.Cut = prevCut\n", "\t\t_ = prevCut\n"}},
			{{"operatorsRuleNud", "\t\tp.Reset(m0)\n\t\tif cut {", "\t\tif cut {"}},
			{{"operatorsRuleNud", "\t\tif cut {", "\t\tif cut && false {"}},
			{{"NudPrefix", "\t\tp.Pos = st.A.End\n", ""}},
			{{"NudPrefix", "\t\tp.Env = st.A.Env\n", ""}},
			{{"NudPrefix", "if p.Missing != nil || !st.A.Errs.None() {", "if !st.A.Errs.None() {"}},
			{{"NudNext", "\tp.Cut = false\n", ""}},
			{{"NudNext", "\tst.PrevCut = prevCut\n", "\t_ = prevCut\n"}},
			{{"NudOperand", "\tp.Cut = st.PrevCut\n", ""}},
			{{"NudOperand", "\tp.Reset(st.M0)\n\tif cut {", "\tif cut {"}},
			{{"NudOperand", "\tif cut {", "\tif cut && false {"}},
			{{"Longest", "\t\tp.Cut = false\n", ""}},
			{{"Longest", "\t\tp.Cut = prevCut\n", "\t\t_ = prevCut\n"}},
			{{"Longest", "\t\tp.Frame = prevFrame\n", "\t\t_ = prevFrame\n"}},
			{{"Longest", "\t\tp.Frame = f\n", ""}},
			{{"Longest", "(op.Kind != program.OpInfix)", "true"}},
			{{"Longest", "matched := ok && !(p.Pos == start && (op.Kind != program.OpInfix))", "matched := ok"}},
			{{"Longest", "if !matched && cut {", "if cut {"}},
			{{"Longest", "if !matched && cut {", "if false && cut {"}},
			{{"Longest", "Errs: p.RecSince(m0.Recovered)", "Errs: RecEntry{}"}},
			{{"Longest", "missing: p.MissingEvents(m0.missing)", "missing: nil"}},
			{{"Longest", "Env: p.Env,", "Env: m0.Env,"}},
			{{"Longest", "Cut: cut,", "Cut: false,"}},
			{{"Longest", "\t\t\tp.Reset(m0)\n\t\t} else {", "\t\t} else {"}},
			{{"Longest", "\tp.cutFailed = cutFailed\n", "\t_ = cutFailed\n"}},
			{{"LongestNext", "\t\tp.cutFailed = st.CutFailed\n", ""}},
			{{"LongestNext", "\tp.Cut = false\n", ""}},
			{{"LongestNext", "\tst.PrevCut = prevCut\n", "\t_ = prevCut\n"}},
			{{"LongestNext", "\tst.PrevFrame = prevFrame\n", "\t_ = prevFrame\n"}},
			{{"LongestNext", "\tp.Frame = f\n", ""}},
			{{"LongestStep", "\tp.Cut = st.PrevCut\n", ""}},
			{{"LongestStep", "\tp.Frame = st.PrevFrame\n", ""}},
			{{"LongestStep", "(op.Kind != program.OpInfix)", "true"}},
			{{"LongestStep", "matched := ok && !(p.Pos == st.M0.Pos && (op.Kind != program.OpInfix))", "matched := ok"}},
			{{"LongestStep", "if !matched && cut {", "if cut {"}},
			{{"LongestStep", "if !matched && cut {", "if false && cut {"}},
			{{"LongestStep", "Errs: p.RecSince(st.M0.Recovered)", "Errs: RecEntry{}"}},
			{{"LongestStep", "missing: p.MissingEvents(st.M0.missing)", "missing: nil"}},
			{{"LongestStep", "Env: p.Env,", "Env: st.M0.Env,"}},
			{{"LongestStep", "Cut: cut,", "Cut: false,"}},
			{{"LongestStep", "\t\tp.Reset(st.M0)\n\t} else {", "\t} else {"}},
			{{"skipTrivia", "\tp.Silent = p.Silent + 1\n", ""}, {"skipTrivia", "\tp.Silent = p.Silent - 1\n", ""}},
			{{"skipTrivia", "\t\tp.Reset(m)\n", ""}},
			{{"skipTrivia", "\t\tif p.Missing != nil {\n\t\t\tp.ResetMissing(m.missing)\n\t\t}\n", ""}},
			{{"skipTrivia", "\t\tp.Recovered = cutStack(&p.peaks.recovered, p.Recovered, m.Recovered)\n", ""}},
			{{"TriviaBegin", "\tp.Silent = p.Silent + 1\n", ""}, {"TriviaEnd", "\tp.Silent = p.Silent - 1\n", ""}},
			{{"TriviaEnd", "\t\tp.Reset(m)\n", ""}},
			{{"TriviaEnd", "\t\tif p.Missing != nil {\n\t\t\tp.ResetMissing(m.missing)\n\t\t}\n", ""}},
			{{"TriviaEnd", "\t\tp.Recovered = cutStack(&p.peaks.recovered, p.Recovered, m.Recovered)\n", ""}},
			{{"Reset", "\tp.Pos = m.Pos\n", ""}},
			{{"Reset", "\tp.Env = m.Env\n", ""}},
			{{"Reset", "\tif p.Missing != nil {\n\t\tp.ResetMissing(m.missing)\n\t}\n", ""}},
			{{"Reset", "\tp.Recovered = cutStack(&p.peaks.recovered, p.Recovered, m.Recovered)\n", ""}},
			{{"ExprRhs", "st.Lhs, rhs)\n\tst.LastNone = -1\n", "st.Lhs, rhs)\n"}},
			{{"LongestStep", "\t\tp.cutFailed = st.CutFailed\n", ""}},
			{{"LongestStep", "\tp.Cut = false\n", ""}},
			{{"LongestStep", "\tp.Frame = f\n", ""}},
			{{"LongestStep", "\tst.I = st.I + 1\n\tfor {\n", "\tst.I = st.I + 2\n\tfor {\n"}},
		}},
		// The carry (spec/runtime/parsing.md, Expressions That Repeat Cost), in the recursive and the
		// split forms: an activation clears it and gives the caller's back, a failed right operand
		// restores it and records the failure, a backtrack before it clears it, and an iteration takes
		// it, keeps it and takes the recorded failure. Each mutant changes the results or the units
		// that the test pins.
		{"^TestOperatorsCarryUnits$", ".", [][]funcEdit{
			{{"OperatorsRuleParse", "\tp.carry = OperatorsRuleCarry{}\n", ""}},
			{{"OperatorsRuleParse", "\tp.carry = outer\n", "\t_ = outer\n"}},
			{{"ActivationBegin", "\tp.carry = OperatorsRuleCarry{}\n", ""}},
			{{"ActivationEnd", "\tp.carry = outer\n", "\t_ = outer\n"}},
			{{"operatorsRuleExpr", "\t\t\tp.carry = saved\n", "\t\t\t_ = saved\n"}},
			{{"ExprLed", "\tst.Saved = p.carry\n", ""}},
			{{"ExprRhs", "\t\tp.carry = st.Saved\n", ""}},
			{{"operatorsRuleExpr", "\t\t\tp.RecordCarryFailure(op, rmin)\n", ""}},
			{{"ExprRhs", "\t\tp.RecordCarryFailure(op, rmin)\n", ""}},
			{{"operatorsRuleNud", "\t\tp.BacktrackCarry(m0.Pos)\n", ""}},
			{{"NudRhs", "\tp.BacktrackCarry(st.M0.Pos)\n", ""}},
			{{"operatorsRuleExpr", "a, took := p.TakeCarry(newest)", "a, took := p.TakeCarry(newest)\n\t\ttook = false"}},
			{{"ExprLoop", "\treturn p.CanTakeCarry(newest)\n", "\treturn false && p.CanTakeCarry(newest)\n"}},
			{{"ExprLed", "\t\tst.A = a\n", "\t\t_ = a\n"}},
			{{"operatorsRuleExpr", "\t\t\tp.KeepCarry(m0, a, newest)\n", "\t\t\t_ = newest\n"}},
			{{"ExprLed", "\t\tp.KeepCarry(st.M0, st.A, newest)\n", "\t\t_ = newest\n"}},
			{{"operatorsRuleExpr", "if p.CarryFailed(op, rmin) {", "if false {"}},
			{{"ExprLed", "if p.CarryFailed(op, rmin) {", "if false {"}},
		}},
		// The right operand of an infix operator applied without consuming input.
		{"^TestOperatorsEmptyInfixTerminates$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "if start == guard && a.End == start {", "if start == guard && false {"}},
			{{"operatorsRuleExpr", "p.afterEmpty = p.Pos == start", "p.afterEmpty = false"}},
			{{"operatorsRuleExpr", "\tp.afterEmpty = false\n", ""}},
			{{"ExprLed", "if st.M0.Pos == st.Guard && st.A.End == st.M0.Pos {", "if false {"}},
			{{"ExprLed", "p.afterEmpty = p.Pos == st.M0.Pos", "p.afterEmpty = false"}},
			{{"ExprBegin", "\tp.afterEmpty = false\n", ""}},
			// An application that consumed no input ends the loop, which these tests reach.
			{{"ExprRhs", "\tif p.Pos == st.M0.Pos {\n\t\treturn true, true\n\t}\n", ""}},
		}},
		// The record of an operator that consumed no input is made only where its right operand follows.
		{"^TestOperatorsEmptyRecordEnds$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "if p.CarryFailed(op, rmin) {", "p.afterEmpty = p.Pos == start\n\t\tif p.CarryFailed(op, rmin) {"}},
			{{"ExprLed", "if p.CarryFailed(op, rmin) {", "p.afterEmpty = p.Pos == st.M0.Pos\n\tif p.CarryFailed(op, rmin) {"}},
		}},
		// The cost contract of the bound and the carry: the levels that end at one position do not parse
		// the right operand of a part that one of them refused again. The carry keeps the refusal too, so
		// the probe is quadratic only without both.
		{"^TestOperatorsRefusedPartLinear$", "syntaxir.dev/sxir/internal/testing/complexitytest", [][]funcEdit{
			{
				{"operatorsRuleExpr", "level > bound ||", "level > bound && false ||"},
				{"operatorsRuleExpr", "a, took := p.TakeCarry(newest)", "a, took := p.TakeCarry(newest)\n\t\ttook = false"},
				{"operatorsRuleExpr", "if p.CarryFailed(op, rmin) {", "if false {"},
			},
			{
				{"ExprLed", "level <= st.Min || level > st.Bound ||", "level <= st.Min ||"},
				{"ExprLoop", "\treturn p.CanTakeCarry(newest)\n", "\treturn false && p.CanTakeCarry(newest)\n"},
				{"ExprLed", "if p.CarryFailed(op, rmin) {", "if false {"},
			},
		}},
		{"^TestBackendsMatchOnCorpus$", ".", [][]funcEdit{
			{{"Longest", "p.Pos > best.End", "p.Pos >= best.End"}},
			{{"LongestStep", "p.Pos > st.Best.End", "p.Pos >= st.Best.End"}},
		}},
		// The iterations of the loop and the lines of a level count nothing (spec/runtime/parsing.md#compute-units);
		// what an operator line counts is the entries of the errors it recovered, which the best line takes.
		{"^TestBudgetDiagnosticRecoveredLists$", "syntaxir.dev/sxir/internal/runtime/vm", [][]funcEdit{
			{{"Longest", "\t\t\t\tp.SpendN(uint64(len(p.Recovered) - m0.Recovered))\n", ""}},
			{{"LongestStep", "\t\t\tp.SpendN(uint64(len(p.Recovered) - st.M0.Recovered))\n", ""}},
		}},
		{"^TestBudgetResetRestoresRepeatedCaptureWritesInReverse$", "syntaxir.dev/sxir/internal/runtime/state", [][]funcEdit{
			{{"Reset", "\tp.Trail = cutStack(&p.peaks.trail, p.Trail, m.Trail)\n", ""}},
		}},
		{"^TestBudgetStateOperatorsRuleFrameSnapshotAndRestoration$", "syntaxir.dev/sxir/internal/runtime/vm", [][]funcEdit{
			{{"Longest", "\t\t\tp.Saved = append(cutStack(&p.peaks.saved, p.Saved, 0), f.Vals...)\n\t\t\tp.Reset(m0)\n\t\t\tcopy(f.Vals, p.Saved)\n", "\t\t\tp.Reset(m0)\n"}},
			{{"Longest", "\t\t\tp.Reset(m0)\n\t\t\tcopy(f.Vals", "\t\t\tcopy(f.Vals"}},
			{{"LongestStep", "\t\tp.Saved = append(cutStack(&p.peaks.saved, p.Saved, 0), st.F.Vals...)\n\t\tp.Reset(st.M0)\n\t\tcopy(st.F.Vals, p.Saved)\n", "\t\tp.Reset(st.M0)\n"}},
			{{"LongestStep", "\t\tp.Reset(st.M0)\n\t\tcopy(st.F.Vals", "\t\tcopy(st.F.Vals"}},
			// The snapshot and the restoration charge nothing: one that charges a unit for each slot it
			// copies, as they did before, fails the test.
			{{"Longest", "\t\t\tcopy(f.Vals, p.Saved)\n", "\t\t\tcopy(f.Vals, p.Saved)\n\t\t\tp.SpendN(uint64(len(f.Vals)))\n"}},
			{{"LongestStep", "\t\tcopy(st.F.Vals, p.Saved)\n", "\t\tcopy(st.F.Vals, p.Saved)\n\t\tp.SpendN(uint64(len(st.F.Vals)))\n"}},
			{{"Reset", "\tp.UndoCaptures(m.Trail)\n", ""}},
		}},
		{"^TestCompiledRecognitionRoundTrip$", ".", [][]funcEdit{
			{{"ExprLed", "if p.Missing != nil || !st.A.Errs.None() {", "if p.Missing != nil {"}},
			{{"operatorsRuleNud", "if p.Missing != nil || !a.Errs.None() {", "if p.Missing != nil {"}},
			{{"operatorsRuleNud", "p.operatorsRuleLevel(r, a.Op.Level)", "p.operatorsRuleLevel(r, a.Op.Level-1)"}},
			{{"NudRhs", "\tif st.A.Cut {\n\t\treturn nil, false, true\n\t}\n", ""}},
			{{"NudRhs", "\tp.Reset(st.M0)\n", ""}},
			{{"LongestStep", "((st.Best.Op == nil) || p.Pos > st.Best.End)", "true"}},
		}},
		{"^TestDefaultValueOperatorsRule$", ".", [][]funcEdit{
			{{"operatorsRuleNud", "LineResult(r, o, f, v, start, nil)", "LineResult(r, o, f, v, p.Pos+0*start, nil)"}},
		}},
		{"^TestDocumentAbortedParse$", "syntaxir.dev/sxir/internal/runtime/document", [][]funcEdit{
			{{"operatorsRuleLevel", "\tp.Enter()\n", ""}, {"operatorsRuleLevel", "\tp.Depth--\n", ""}},
		}},
		{"^TestDocumentEditKeepsMemo$", "syntaxir.dev/sxir/internal/runtime/document", [][]funcEdit{
			{{"operatorsRuleNud", "\t\tp.Frame = f\n", ""}},
		}},
		{"^TestDocumentMatchesFreshParse$", ".", [][]funcEdit{
			{{"operatorsRuleNud", "\t\tp.Frame = prevFrame\n", "\t\t_ = prevFrame\n"}},
		}},
		{"^TestDocumentMovesReusedTrees$", ".", [][]funcEdit{
			{{"NudNext", "\tp.Frame = f\n", ""}},
			{{"Longest", "Start: start,", "Start: p.Pos,"}},
			{{"LongestStep", "Start: st.M0.Pos,", "Start: p.Pos,"}},
		}},
		{"^TestIgnoreCaseOperatorsRulePragma$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "\t\tp.skipTrivia(r)\n", ""}},
		}},
		{"^TestOperatorsRuleActions$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "failed := p.cutFailed\n\t\t\tp.Reset(m0)\n", "failed := p.cutFailed\n"}},
			{{"ExprLed", "failed := p.cutFailed\n\t\tp.Reset(st.M0)\n", "failed := p.cutFailed\n"}},
			{{"NudNext", "\tst.PrevFrame = prevFrame\n", "\t_ = prevFrame\n"}},
		}},
		{"^TestOperatorsRuleCST$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "\t\t\trmin--\n", ""}},
		}},
		{"^TestOperatorsRuleCut$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "if !rok {\n\t\t\tif a.Cut {\n\t\t\t\treturn nil, false\n\t\t\t}\n", "if !rok {\n"}},
			{{"ExprRhs", "\t\tif st.A.Cut {\n\t\t\treturn true, false\n\t\t}\n", ""}},
		}},
		{"^TestOperatorsRuleJuxtaposition$", ".", [][]funcEdit{
			{{"ExprLed", "level == st.LastNone {\n\t\tp.Reset(st.M0)\n\t\treturn true, true, -1\n", "level == st.LastNone {\n\t\treturn true, true, -1\n"}},
		}},
		{"^TestOperatorsRulePositionsWithActions$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "level == lastNone {\n\t\t\tp.Reset(m0)\n\t\t\tbreak\n", "level == lastNone {\n\t\t\tbreak\n"}},
		}},
		{"^TestOperatorsRulePrefixPartCuts$", ".", [][]funcEdit{
			{{"NudPrefix", "} else if p.cutFailed {", "} else if false {"}},
			{{"Longest", "((best.Op == nil) || p.Pos > best.End)", "true"}},
		}},
		{"^TestOperatorsRuleStreamDepthLimit$", ".", [][]funcEdit{
			{{"ExprLed", "\t\trmin--\n", ""}},
		}},
		{"^TestRuleResultChecks$", ".", [][]funcEdit{
			{{"NudOperand", "LineResult(r, o, st.F, v, st.M0.Pos, nil)", "LineResult(r, o, st.F, v, p.Pos, nil)"}},
		}},
		{"^TestSampleCorpus$", "../../../pkg/sample", [][]funcEdit{
			{{"operatorsRuleNud", "\t\tif a.Cut {\n\t\t\treturn nil, false\n\t\t}\n", ""}},
			{{"operatorsRuleNud", "\t\tp.Reset(m0)\n\t\tp.BacktrackCarry(m0.Pos)\n\t} else if", "\t\tp.BacktrackCarry(m0.Pos)\n\t} else if"}},
			{{"operatorsRuleNud", "} else if p.cutFailed {", "} else if false {"}},
			{{"LongestStep", "((st.Best.Op == nil) || p.Pos > st.Best.End)", "(st.Best.Op == nil)"}},
		}},
		{"^TestTextStructOperatorsRule$", ".", [][]funcEdit{
			{{"NudOperand", "\tp.Frame = st.PrevFrame\n", ""}},
		}},
		{"^TestTracesAgreeAcrossBackends$", ".", [][]funcEdit{
			{{"operatorsRuleExpr", "if failed {", "if failed && false {"}},
			{{"operatorsRuleExpr", "if p.Missing != nil || !a.Errs.None() {", "if p.Missing != nil {"}},
			{{"ExprLed", "if failed {", "if failed && false {"}},
			{{"NudPrefix", "if p.Missing != nil || !st.A.Errs.None() {", "if p.Missing != nil {"}},
			{{"Longest", "((best.Op == nil) || p.Pos > best.End)", "(best.Op == nil)"}},
		}},
	}
	var mutants []printedMutant
	for _, g := range groups {
		for _, edits := range g.mutants {
			mutants = append(mutants, printedMutant{mutantName(edits),
				[]printedEdit{{string(src), applyFuncEdits(t, string(src), edits)}}, g.tests, []string{g.pkg}})
		}
	}
	runPrintedMutants(t, path, mutants)
}

// TestStreamCommitMutantsFail is the negative control of the tests of the stream commit,
// which is printed from Exec IR (internal/runtime/state/stream_exec.go), and of its implementations of the operations
// (internal/runtime/state/stream_ops.go). The operations of the window are host operations without reference models,
// so these mutants are what binds them. Each must fail the test named for it; the two backends'
// calls of the commit are held to their position too, and the memory count of the records that a
// commit drops (internal/runtime/state/skip_records.go and skip_walks.go) to what they held.
//
// Eight edits change nothing that a parse can show, and are left out:
//   - Moving the first checkpoint of EmitStream after the report, or dropping the checkpoint before
//     each diagnostic in reportError: nothing changes state between the two, and the checkpoint
//     after each diagnostic covers the next one, so each stands in for the other at the same state,
//     except for a cancellation that arrives between them, which no order can fix. Together they
//     are not equivalent, which the mutant that takes both edits shows.
//   - Dropping the clamp of diagnosed in deliverRecovered: it exceeds the recovered errors only after
//     a rollback past a report. The elements' own marks are taken after the last report, and the
//     compiler rejects #recover around a #stream repetition, so what can roll back further is a
//     failure of the start rule, after which nothing is reported. A panic in its place passes the
//     tests of the engine.
//   - Splitting the chunks before the frames are given back in streamRelease: the split neither
//     reads nor charges the capture-frame stack, whose capacity the rewind keeps, so the charges,
//     the memory counts and what stays referenced end the same, and an interruption between them
//     leaves state that nothing reads (the proof's Lemma 5).
//   - Releasing before the discard, or settling the recovered errors before the pruning: the steps of
//     a commit count no compute units and observe nothing, so no interruption falls between them, and
//     each changes state that the other does not read.
//   - Clearing the scratch of the errors with clear rather than clearSpend: clearing counts no compute
//     unit, so the two do the same.
//   - Dropping the cut of texts at the commit point: the checker rejects every read after the #stream
//     repetition of a text that the cut would shorten, so no text that a parse takes reaches before
//     the commit point. TestStreamTextCommitMutants of the Go generator runs this edit and checks
//     that the tests of the texts of a stream pass with it.
func TestStreamCommitMutantsFail(t *testing.T) {
	const (
		check   = "\tif BudgetControlsEnabled {\n\t\tp.Control.Check()\n\t}\n"
		report  = "\tif p.Diagnostic != nil || p.DiagnosticTail.Limit > 0 {\n\t\tp.streamReport()\n\t}\n"
		deliver = "\tp.EmitCall = true\n\terr := p.Emit(v)\n\tp.EmitCall = false\n\tif err != nil {\n\t\tpanic(Fatal{Err: err})\n\t}\n"
		window  = "pos-p.Memo.base >= 1024"
		drop    = "\t\tif p.Missing != nil {\n\t\t\tp.commitMissing(pos)\n\t\t}\n"
		prune   = "\tif " + window + " {\n\t\tp.streamDropRecords(pos)\n" + drop + "\t\tp.PruneStreamMemo(pos)\n\t}\n"
		settle  = "\tif p.DiagnosticTail.Limit > 0 {\n\t\tp.streamSettleErrors()\n\t}\n"
		depth   = "(!rec || p.Depth == 1)"
		reuse   = "if p.Tr == nil && cap(p.Recovered) <= streamRecoveryScratchMax {"

		boundary = "^TestBudgetStreamEmitBoundary$"
		after    = "^TestBudgetStreamCommitAfterDelivery$"
		order    = "^TestStreamDiagnosticCallbackReportsAllElementRecoveriesBeforeEmit$"
		storage  = "^TestStreamStorageCommitReferences$"
		stack    = "^TestBudgetStreamDiscardAndStackClearCountNothing$"
		slide    = "^TestStreamCommitWindow$"
		records  = "^TestStreamCommitDropsRecordsBeforeItsPosition$"
		every    = "^TestStreamCommitRemovesEveryRecordBeforeItsPosition$"
		held     = "^TestStreamMemoryWindow$"
		lefts    = "^TestStreamOutsideLeftRecursion$"
		start    = "^TestStreamStartRuleNeedsNoCount$"
		scratch  = "^TestStreamDiagnosticTailCommitScratchOwnership$"
		bounds   = "^TestStreamCommitBoundsTheErrorScratch$"
		charges  = "^TestStreamCommitCountsNoUnits$"
		ends     = "^TestStreamDiagnosticCallbackEndsTheEmission$"
	)
	here, vm, inCore := []string{"."}, []string{"syntaxir.dev/sxir/internal/runtime/vm"}, []string{"syntaxir.dev/sxir/internal/runtime/state"}
	runPrintedMutants(t, "internal/runtime/state/stream_exec.go", []printedMutant{
		{"cancellation is not observed before the delivery",
			[]printedEdit{{check + report, report}}, boundary, here},
		{"the recovered errors are not reported",
			[]printedEdit{{report, ""}}, order, inCore},
		{"a callback alone gets no report",
			[]printedEdit{{"if p.Diagnostic != nil || p.DiagnosticTail.Limit > 0 {", "if p.DiagnosticTail.Limit > 0 {"}}, order, inCore},
		{"a tail alone gets no report",
			[]printedEdit{{"if p.Diagnostic != nil || p.DiagnosticTail.Limit > 0 {", "if p.Diagnostic != nil {"}}, "^TestStreamCommitFeedsATailWithoutCallback$", inCore},
		{"the recovered errors are reported after their element",
			[]printedEdit{{report + deliver, deliver + report}}, order, inCore},
		{"the element is not delivered",
			[]printedEdit{{"\terr := p.Emit(v)\n", "\tvar err error\n"}}, boundary, here},
		{"a delivered element is marked",
			[]printedEdit{{"\terr := p.Emit(v)\n", "\tif v != nil {\n\t\tv.D().SetFresh(true)\n\t}\n\terr := p.Emit(v)\n"}}, "^TestStreamCommitFreezesDeliveredElements$", inCore},
		{"the callback is not marked as the caller's",
			[]printedEdit{{"\tp.EmitCall = true\n", ""}}, "^TestStreamCallerPanicIdentity$", here},
		{"the mark of the callback stays",
			[]printedEdit{{"\tp.EmitCall = false\n", ""}}, boundary, here},
		{"an error of the callback is ignored",
			[]printedEdit{{"\tif err != nil {\n\t\tpanic(Fatal{Err: err})\n\t}\n", "\t_ = err\n"}}, "^TestParseStreamEmitError$", here},
		{"cancellation is not observed after the delivery",
			[]printedEdit{{deliver + check, deliver}}, boundary, here},
		{"a delivered element is not committed",
			[]printedEdit{{"\tp.Commit(end)\n", ""}}, "^TestParseStreamDiscardsInput$", here},
		{"the commit passes the end of the element",
			[]printedEdit{{"\tp.Commit(end)\n", "\tp.Commit(end + 1)\n"}}, after, here},
		{"the commit stops before the end of the element",
			[]printedEdit{{"\tp.Commit(end)\n", "\tp.Commit(end - 1)\n"}}, after, here},
		{"the input before the element is kept",
			[]printedEdit{{"\tp.Discard(pos - 1)\n", ""}}, "^TestParseStreamDiscardsInput$", here},
		{"the unit before the element is discarded",
			[]printedEdit{{"p.Discard(pos - 1)", "p.Discard(pos)"}}, stack, vm},
		{"two units before the element are kept",
			[]printedEdit{{"p.Discard(pos - 1)", "p.Discard(pos - 2)"}}, stack, vm},
		{"what the elements held is not released",
			[]printedEdit{{"\tp.streamRelease()\n", ""}}, storage, vm},
		{"a whole window does not prune", []printedEdit{{window, "pos-p.Memo.base > 1024"}}, slide, inCore},
		{"less than a window prunes", []printedEdit{{window, "pos-p.Memo.base >= 1023"}}, slide, inCore},
		{"the window ignores the floor", []printedEdit{{window, "pos >= 1024"}}, slide, inCore},
		{"the records stay", []printedEdit{{"\t\tp.streamDropRecords(pos)\n", ""}}, records, inCore},
		{"the record at the commit goes", []printedEdit{{"p.streamDropRecords(pos)", "p.streamDropRecords(pos + 1)"}}, records, inCore},
		{"the record before the commit stays", []printedEdit{{"p.streamDropRecords(pos)", "p.streamDropRecords(pos - 1)"}}, records, inCore},
		{"the memo is not pruned", []printedEdit{{"\t\tp.PruneStreamMemo(pos)\n", ""}}, slide, inCore},
		{"the memo loses the commit position", []printedEdit{{"p.PruneStreamMemo(pos)", "p.PruneStreamMemo(pos + 1)"}}, slide, inCore},
		{"the memo keeps the position before the commit", []printedEdit{{"p.PruneStreamMemo(pos)", "p.PruneStreamMemo(pos - 1)"}}, slide, inCore},
		{"a stream prunes after two windows", []printedEdit{{window, "pos-p.Memo.base >= 2048"}}, held, here},
		{"a stream holds its whole memo", []printedEdit{{"\t\tp.PruneStreamMemo(pos)\n", ""}}, held, here},
		{"a stream holds every record", []printedEdit{{"\t\tp.streamDropRecords(pos)\n", ""}}, held, here},
		{"a stream holds every insertion", []printedEdit{{drop, ""}}, held, here},
		{"a stream holds what its elements held", []printedEdit{{"\tp.streamRelease()\n", ""}}, held, here},
		{"the commit settles errors without a tail",
			[]printedEdit{{"if p.DiagnosticTail.Limit > 0 {", "if true {"}}, "^TestStreamElementRecovery$", here},
		{"the commit never settles errors",
			[]printedEdit{{"if p.DiagnosticTail.Limit > 0 {", "if false {"}}, scratch, inCore},
		{"a parse without a callback streams",
			[]printedEdit{{"(p.Emit != nil) && p.StreamID == id", "p.StreamID == id"}}, "^TestRunSitesMatchParsesWithoutRecords$", inCore},
		{"every rule streams", []printedEdit{{"(p.Emit != nil) && p.StreamID == id", "(p.Emit != nil)"}}, start, here},
		{"a recursive rule streams at any depth", []printedEdit{{depth, "true"}}, lefts, here},
		{"a recursive rule never streams", []printedEdit{{depth, "!rec"}}, start, here},
		{"a rule that is entered once counts its depth", []printedEdit{{depth, "p.Depth == 1"}}, after, here},
		{"a recursive rule streams outside its first entry", []printedEdit{{"p.Depth == 1)", "p.Depth == 0)"}}, start, here},
	})
	runPrintedMutants(t, "internal/runtime/state/missing_token.go", []printedMutant{
		{"the start rule cannot fail after the insertions were dropped",
			[]printedEdit{{"\ti := mark - s.dropped\n\tif i < 0 {\n", "\ti := mark - s.dropped\n\tif i < 0 && mark < 0 {\n"}},
			"^TestStreamFailsAfterDroppedInsertions$", here},
	})
	// A stream holds the insertions of no seed that no later step reads: those of the seeds that a
	// growth in a context replaces, and of a result that a call stores nowhere.
	runPrintedMutants(t, "internal/runtime/state/runtime.go", []printedMutant{
		{"a replaced seed keeps its insertions", []printedEdit{{"\tp.DropMissingSeed(g.Best)\n", ""}}, held, here},
	})
	runPrintedMutants(t, "internal/runtime/state/call_ops.go", []printedMutant{
		{"a result stored nowhere keeps its insertions", []printedEdit{{"\t\t\tp.DropMissingSeed(p.grown)\n", ""}}, held, here},
	})
	runPrintedMutants(t, "internal/runtime/state/skip_records.go", []printedMutant{
		{"dropped records stay counted", []printedEdit{{"\ts.expBytes -= r.countedBytes()\n", ""}}, held, here},
		{"an overwritten record stays counted", []printedEdit{{"\t\t\ts.expBytes -= old.countedBytes()\n", ""}}, "^TestSkipRecordOverwriteCountsTheNewRecord$", inCore},
		{"a few records before the commit stay", []printedEdit{{"\ts.floor = pos\n", "\ts.floor = pos\n\tif len(s.recs) < 64 {\n\t\treturn\n\t}\n"}}, every, inCore},
	})
	runPrintedMutants(t, "internal/runtime/state/skip_walks.go", []printedMutant{
		{"what run-site records held stays counted", []printedEdit{{"\treturn steps + p.recountSkipBytes()\n", "\treturn steps\n"}}, held, here},
	})
	runPrintedMutants(t, "internal/runtime/state/stream_ops.go", []printedMutant{
		{"an error of the diagnostic callback is ignored",
			[]printedEdit{{"if err := p.ReportRecovered(); err != nil {\n\t\tpanic(Fatal{Err: err})\n\t}", "_ = p.ReportRecovered()"}},
			"^TestStreamDiagnosticCallbackWithoutElementReceiverStopsBeforeLaterRead$", inCore},
		{"the trail stays", []printedEdit{{"\tp.Trail = cutStack(&p.peaks.trail, p.Trail, 0)\n", ""}}, storage, vm},
		{"the frames stay", []printedEdit{{"\tif StreamFrameScratch {\n\t\t// Only the frames taken before the repetition began are live at an element boundary.\n\t\tp.RewindFrames(p.streamFrames)\n\t}\n", ""}}, "^TestStreamCommitDiscardsAndReleasesUnderAnyLimit$", inCore},
		{"the chunks stay", []printedEdit{{"\tp.splitChunks()\n", ""}}, held, here},
		{"the inactive trail stays",
			[]printedEdit{{"\tif StreamUndoCleanup {\n\t\tp.Trail, _ = clearSpare(p.Trail)\n\t}\n", ""}}, storage, vm},
		{"the inactive stack stays",
			[]printedEdit{{"\tif StreamStackCleanup && p.Backend != nil {\n\t\tp.Backend.ClearInactive()\n\t}\n", ""}}, storage, vm},
		{"the skip records stay", []printedEdit{{"\tp.PruneSkipRecords(pos)\n", ""}}, records, inCore},
		{"a traced parse reuses the scratch", []printedEdit{{reuse, "if cap(p.Recovered) <= streamRecoveryScratchMax {"}}, scratch, inCore},
		{"a large scratch is kept", []printedEdit{{reuse, "if p.Tr == nil {"}}, bounds, inCore},
		{"the scratch is never reused", []printedEdit{{reuse, "if false {"}}, scratch, inCore},
		{"a panic of the diagnostic callback is the parser's",
			[]printedEdit{{"\t\tp.EmitCall = true\n", ""}}, "^TestStreamDiagnosticCallbackPanicIsTheCallers$", inCore},
		{"the mark of the diagnostic callback stays",
			[]printedEdit{{"\t\tp.EmitCall = false\n", ""}}, "^TestStreamDiagnosticCallbackMarkEndsWithIt$", inCore},
		{"cancellation in the last diagnostic is not observed",
			[]printedEdit{{"\t\tp.DiagnosticTail.Add(original)\n\t}\n\tif BudgetControlsEnabled {\n\t\tp.Control.Check()\n\t}\n", "\t\tp.DiagnosticTail.Add(original)\n\t}\n"}}, ends, inCore},
		{"the settled errors stay in the scratch", []printedEdit{{"\t\tclear(p.Recovered[:cap(p.Recovered)])\n", ""}}, scratch, inCore},
		{"the settled errors stay recorded", []printedEdit{{"\t\tp.Recovered = cutStack(&p.peaks.recovered, p.Recovered, 0)\n", ""}}, scratch, inCore},
		{"the settled errors of a large scratch stay", []printedEdit{{"\t\tp.Recovered = nil\n", ""}}, scratch, inCore},
		{"the count of reported errors stays", []printedEdit{{"\tp.diagnosed, p.diagnosedSkip, p.diagnosedList = 0, 0, nil\n", ""}}, "^TestStreamCommitForgetsTheDiagnosedCount$", inCore},
		{"the settled errors stay counted", []printedEdit{{"\t\tp.Control.errs = 0\n", ""}}, "^TestMemoryLimitStream$", here},
	})
	// The checkpoints before the first diagnostic stand in for each other, so only both go together.
	reportFile, reportSrc := mutanttest.Source(t, "internal/runtime/state/stream_ops.go")
	const before = "func (p *Parser) reportError(original *value.SyntaxError) error {\n\tif BudgetControlsEnabled {\n\t\tp.Control.Check()\n\t}\n"
	if strings.Count(string(reportSrc), before) != 1 {
		t.Fatalf("internal/runtime/state/stream_ops.go has no single checkpoint before a diagnostic")
	}
	reportMutant := filepath.Join(t.TempDir(), "stream_ops.go")
	unchecked := strings.Replace(string(reportSrc), before, "func (p *Parser) reportError(original *value.SyntaxError) error {\n", 1)
	if err := os.WriteFile(reportMutant, []byte(unchecked), 0o644); err != nil {
		t.Fatal(err)
	}
	runPrintedMutantsOver(t, "internal/runtime/state/stream_exec.go", map[string]string{reportFile: reportMutant}, []printedMutant{
		{"a cancelled context still gets its diagnostics",
			[]printedEdit{{check + report, report + check}}, "^TestStreamCancelledContextDeliversNoDiagnostic$", inCore},
	})
	runPrintedMutants(t, "internal/backend/closure/builder.go", []printedMutant{
		{"the closure backend commits where the element started",
			[]printedEdit{{"p.EmitStream(v, p.Pos)", "p.EmitStream(v, m0.Pos)"}}, after, here},
	})
}

// TestDocumentReuseMutantsFail is the negative control of Document reuse: the two printed forms of
// AdvanceEntry, the engine's memo.splice and doc.move in internal/runtime/state/document_ops.go, the charges of the runs,
// and the calls of the printed lookup. Each row breaks one step and fails the test it names. Three
// edits are left out because they change nothing a parse can reach.
//   - A lookup that applies the log to an entry that is current: the loop has no edit to apply, and
//     the entry is rewritten with its own values.
//   - A lookup that reads all of p.Edits: a Document sets p.Gen to the length of the log it passes,
//     and no edit reaches the log during a parse.
//   - A model whose memo.store leaves the stored key among the held entries: the pending edits of a
//     lookup read the stored entry before the held ones, and memo.splice holds the entry again with
//     its own edits, so the held value under a stored key is never read.
func TestDocumentReuseMutantsFail(t *testing.T) {
	_, src := mutanttest.Source(t, "internal/runtime/state/document_exec.go")
	const budgeted, plain = "func (p *Parser) AdvanceEntry(", "\nfunc AdvanceEntry("
	state := []string{"syntaxir.dev/sxir/internal/runtime/state"}
	// form replaces the whole of one printed form, since both have the same lines.
	form := func(head, old, new string) []printedEdit {
		text := string(src)
		start := strings.Index(text, head)
		body := text[start : start+strings.Index(text[start:], "\n}\n")]
		if n := strings.Count(body, old); n != 1 {
			t.Fatalf("%q occurs %d times in the form %q, want once", old, n, head)
		}
		return []printedEdit{{body, strings.Replace(body, old, new, 1)}}
	}
	runPrintedMutants(t, "internal/runtime/state/document_exec.go", []printedMutant{
		{"budget: position wrong", form(budgeted, "at := pos", "at := pos + 1"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: reach wrong", form(budgeted, "reach := e.reach()", "reach := e.end() - pos"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: reads every edit", form(budgeted, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1; i >= 0; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: one edit short", form(budgeted, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1; i > applied; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: last edit skipped", form(budgeted, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1 - 1; i >= applied; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: before lt", form(budgeted, "if at+reach > log[i].Start {", "if at+reach >= log[i].Start {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: before never", form(budgeted, "if at+reach > log[i].Start {", "if at+reach > log[i].Start || true {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: before always", form(budgeted, "if at+reach > log[i].Start {", "if at+reach > log[i].Start && false {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: before off by one", form(budgeted, "if at+reach > log[i].Start {", "if at+reach > log[i].Start+1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: side ignores the edit's length", form(budgeted, "if at <= log[i].End+delta {", "if at <= log[i].End {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: after always", form(budgeted, "if at <= log[i].End+delta {", "if false {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: pin ignored", form(budgeted, "!e.pinned() && ", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: errs ignored", form(budgeted, " && e.recs().None()", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: position not moved", form(budgeted, "\t\tat = at - delta\n", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: position moved forwards", form(budgeted, "at = at - delta", "at = at + delta"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: value shift not summed", form(budgeted, "vshift = vshift + vdelta", "vshift = vdelta"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: value shift lost", form(budgeted, "e.advance(len(log), int32(vshift))", "e.advance(len(log), 0)"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: edits not stored", form(budgeted, "e.advance(len(log), int32(vshift))", "e.advance(int(e.vgen()), int32(vshift))"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"budget: limit one edit late", form(budgeted, "> 128 {", "> 129 {"), "^TestAdvanceEntryStopsAtTheEditLimit$", state},
		{"plain: position wrong", form(plain, "at := pos", "at := pos + 1"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: reach wrong", form(plain, "reach := e.reach()", "reach := e.end() - pos"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: reads every edit", form(plain, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1; i >= 0; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: one edit short", form(plain, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1; i > applied; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: last edit skipped", form(plain, "for i = len(log) + -1; i >= applied; i = i + -1 {", "for i = len(log) + -1 - 1; i >= applied; i = i + -1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: before lt", form(plain, "if at+reach > log[i].Start {", "if at+reach >= log[i].Start {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: before never", form(plain, "if at+reach > log[i].Start {", "if at+reach > log[i].Start || true {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: before always", form(plain, "if at+reach > log[i].Start {", "if at+reach > log[i].Start && false {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: before off by one", form(plain, "if at+reach > log[i].Start {", "if at+reach > log[i].Start+1 {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: side ignores the edit's length", form(plain, "if at <= log[i].End+delta {", "if at <= log[i].End {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: after always", form(plain, "if at <= log[i].End+delta {", "if false {"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: pin ignored", form(plain, "!e.pinned() && ", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: errs ignored", form(plain, " && e.recs().None()", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: position not moved", form(plain, "\t\tat = at - delta\n", ""), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: position moved forwards", form(plain, "at = at - delta", "at = at + delta"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: value shift not summed", form(plain, "vshift = vshift + vdelta", "vshift = vdelta"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: value shift lost", form(plain, "e.advance(len(log), int32(vshift))", "e.advance(len(log), 0)"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: edits not stored", form(plain, "e.advance(len(log), int32(vshift))", "e.advance(int(e.vgen()), int32(vshift))"), "^TestAdvanceEntryMatchesItsContract$", state},
		{"plain: limit one edit late", form(plain, "> 128 {", "> 129 {"), "^TestAdvanceEntryStopsAtTheEditLimit$", state},
	})
	// The table applies the edit to the entries at the positions it replaces (memoTable.splice), and an entry
	// keeps the shift of its value until it is placed (memoTable.place).
	runPrintedMutants(t, "internal/runtime/state/memo_table.go", []printedMutant{
		{"edit splice skips its start", printedEdits(mutanttest.Edit{File: "internal/runtime/state/memo_table.go", Old: "t.doc.take(ed.start, ed.end, func(", New: "t.doc.take(ed.start+1, ed.end, func("}), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"edit splice wrong end", printedEdits(mutanttest.Edit{File: "internal/runtime/state/memo_table.go", Old: "t.doc.take(ed.start, ed.end, func(", New: "t.doc.take(ed.start, ed.start, func("}), "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"edit decides none", []printedEdit{{"case e.examined() <= ed.start:", "case false:"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"edit keeps all", []printedEdit{{"case e.examined() <= ed.start:", "case true:"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"moved entry linked at its old place", []printedEdit{{"link(ed.end+ed.delta, moved)", "link(ed.end, moved)"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"moved result keeps its place", []printedEdit{{"e.advance(gen, ed.shift)", "e.advance(gen, 0)"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"entry keeps its shift", []printedEdit{{"\tx.shift = 0\n", ""}}, "^TestShiftResultCharge$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty result takes a shift", []printedEdit{{"shift != 0 && e.valRef() != 0", "shift != 0"}}, "^TestDocMoveChargesOneStep$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	runPrintedMutants(t, "internal/runtime/state/document_ops.go", []printedMutant{
		{"edit not logged", []printedEdit{{"edits = append(edits, ed)\n\tt.Splice(edits)\n", "t.Splice(append(edits, ed))\n"}}, "^TestBudgetDocumentReuseCancellationAndFreshRetry$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"shift not charged", []printedEdit{{"\tp.Spend()\n\treturn p.placeAt(x, d)", "\treturn p.placeAt(x, d)"}}, "^TestDocMoveChargesOneStep$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shift outside the Document's work", []printedEdit{{"\tdefer p.FreeEnd(p.FreeBegin(true))\n\tp.Spend()", "\tp.Spend()"}}, "^TestBudgetDocumentShiftIsOneStep$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shifted result not kept", []printedEdit{{"\te.place(p.shiftStep(e.value(), e.shift()))\n", "\tp.shiftStep(e.value(), e.shift())\n"}}, "^TestShiftResultCharge$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The leaves that a run cuts while it gathers its elements, and the form that its record keeps.
	runPrintedMutants(t, "internal/runtime/state/resume.go", []printedMutant{
		{"run cuts no leaf", []printedEdit{{"if len(to.Last) == valueimpl.PartsFull {", "if false {"}}, "^TestDocumentRunWorkBetweenObservations$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"first take over makes the list of a long run, held by TestRunRecordTakenOverOnce", []printedEdit{
			{"\t\tr.Spans.List = newRunList(vals)\n", "\t\tr.Vals = vals\n"},
			{"\t\treturn runListLen(r.Spans.List)\n", "\t\treturn max(runListLen(r.Spans.List), len(r.Vals))\n"},
			{"\tif r.Spans == nil {\n\t\tr.Spans = &RunSpans", "\tif r.Spans != nil && r.Vals != nil {\n\t\tr.Spans.List, r.Vals = newRunList(r.Vals), nil\n\t}\n\tif r.Spans == nil {\n\t\tr.Spans = &RunSpans"},
		}, "^TestRunRecordTakenOverOnce$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"first take over makes the list of a long run, held by TestDocumentRunWorkBetweenObservations", []printedEdit{
			{"\t\tr.Spans.List = newRunList(vals)\n", "\t\tr.Vals = vals\n"},
			{"\t\treturn runListLen(r.Spans.List)\n", "\t\treturn max(runListLen(r.Spans.List), len(r.Vals))\n"},
			{"\tif r.Spans == nil {\n\t\tr.Spans = &RunSpans", "\tif r.Spans != nil && r.Vals != nil {\n\t\tr.Spans.List, r.Vals = newRunList(r.Vals), nil\n\t}\n\tif r.Spans == nil {\n\t\tr.Spans = &RunSpans"},
		}, "^TestDocumentRunWorkBetweenObservations$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"each take over makes the list of a long run, held by TestRunRecordTakenOverOnce", []printedEdit{
			{"\t\tr.Spans.List = newRunList(vals)\n", "\t\tr.Vals = vals\n"},
			{"\t\treturn runListLen(r.Spans.List)\n", "\t\treturn max(runListLen(r.Spans.List), len(r.Vals))\n"},
			{"\treturn r.Spans\n", "\tif r.Vals != nil {\n\t\treturn &RunSpans{Parts: r.Spans.Parts, List: newRunList(r.Vals)}\n\t}\n\treturn r.Spans\n"},
		}, "^TestRunRecordTakenOverOnce$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"each take over makes the list of a long run, held by TestDocumentRunWorkBetweenObservations", []printedEdit{
			{"\t\tr.Spans.List = newRunList(vals)\n", "\t\tr.Vals = vals\n"},
			{"\t\treturn runListLen(r.Spans.List)\n", "\t\treturn max(runListLen(r.Spans.List), len(r.Vals))\n"},
			{"\treturn r.Spans\n", "\tif r.Vals != nil {\n\t\treturn &RunSpans{Parts: r.Spans.Parts, List: newRunList(r.Vals)}\n\t}\n\treturn r.Spans\n"},
		}, "^TestDocumentRunWorkBetweenObservations$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"span summary ignores the start", []printedEdit{{"o.sumN != n || o.sumAt != i", "o.sumN != n"}}, "^TestRunSpanSummary$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The list of a resumed run, which shares the spans of the old run's list (runListOf).
	runPrintedMutants(t, "internal/runtime/state/run_list.go", []printedMutant{
		{"span after the edit dropped", []printedEdit{{"\t\tl = valueimpl.Join(l, p.shiftedList(tail, r.EditShift), p.placeAt)\n", "\t\t_ = tail\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"distance of the span dropped", []printedEdit{{"\t\treturn l.Shifted(int32(d))\n", "\t\treturn l\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"prefix span dropped", []printedEdit{{"old.Before(r.K, kids", "old.Before(0, kids"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"list of a resumed run not counted", []printedEdit{{"\t\tp.chargeNodes(c.Len())\n", ""}}, "^TestRunListCountsAsFlatList$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"values that the record keeps counted", []printedEdit{{"\t\t\tr.rec.setValues(vals)\n", "\t\t\tp.chargeNodes(len(vals))\n\t\t\tr.rec.setValues(vals)\n"}}, "^TestRunListCountsAsFlatList$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The nodes of the lists and of the records own their arrays: each row lets one refer to a part of a longer one.
	owned := func(name, old, new string) printedMutant {
		return printedMutant{name, []printedEdit{{old, new}}, "^TestTreePartsKeepOnlyTheirOwn$", []string{"syntaxir.dev/sxir/pkg/runtime/value/impl"}}
	}
	runPrintedMutants(t, "pkg/runtime/value/impl/chunked.go", []printedMutant{
		owned("leaf of a cut shares", "if joined && len(elems) < chunkMin {", "if true {"),
		owned("long leaf of a cut shares", "if joined && len(elems) < chunkMin {", "if joined {"),
		owned("short leaf that is the result shares", "if joined && len(elems) < chunkMin {", "if len(elems) < chunkMin {"),
		owned("first leaf of a merge shares", "slices.Clone(elems[:h])", "elems[:h:h]"),
		owned("second leaf of a merge shares", "slices.Clone(elems[h:])", "elems[h:]"),
	})
	runPrintedMutants(t, "pkg/runtime/value/impl/parts.go", []printedMutant{
		owned("record node of a cut shares", "if beside.Len() == 0 || beside.height > height {", "if false {"),
		owned("record node beside none shares", "if beside.Len() == 0 || beside.height > height {", "if beside.height > height {"),
		owned("record node beside a taller tree shares", "if beside.Len() == 0 || beside.height > height {", "if beside.Len() == 0 {"),
		owned("first record leaf of a merge shares", "slices.Clone(elems[:h])", "elems[:h:h]"),
		owned("second record leaf of a merge shares", "slices.Clone(elems[h:])", "elems[h:]"),
		owned("first record node of a split shares", "slices.Clone(kids[:h])", "kids[:h:h]"),
		owned("second record node of a split shares", "slices.Clone(kids[h:])", "kids[h:]"),
	})
	// The model of a lazy memo and the declared cost of memo.lookup and memo.store, which TestMemoChargesMatchTheModel
	// holds to what the engine charges.
	runPrintedMutants(t, "internal/ir/code/exec/ref/ref.go", []printedMutant{
		{"ref pending inflated", []printedEdit{{"return m.edits - e.applied\n", "return m.edits - e.applied + 3\n"}}, "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"ref held pending inflated", []printedEdit{{"return m.edits - applied\n", "return m.edits - applied + 3\n"}}, "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"ref hold start inclusive", []printedEdit{{"case k.pos < start:", "case k.pos <= start:"}}, "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"ref hold end inclusive", []printedEdit{{"case k.pos > end:", "case k.pos >= end:"}}, "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"ref lookup keeps applied", []printedEdit{{"\t\tif e != nil {\n\t\t\te.applied = m.edits\n\t\t}\n", ""}}, "^TestMemoChargesMatchTheModel$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The printed compositions of the runs: each row breaks one rule of the reuse policy or of the
	// charges of the runs, which count no event.
	runPrintedMutants(t, "internal/runtime/state/document_exec.go", []printedMutant{
		{"reuse charges", []printedEdit{{"\tp.runTakeSpan(r, i, n, shift, valueShift, gen)\n", "\tp.Spend()\n\tp.runTakeSpan(r, i, n, shift, valueShift, gen)\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"prefix ignores the edit", []printedEdit{{"\tn = r.oldPast(r.K, r.EditStart) - r.K\n", "\tn = r.OldLen() - r.K\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"count not advanced by the span", []printedEdit{{"\tr.Count = r.Count + n\n", "\tr.Count = r.Count + 1\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tail merge skipped", []printedEdit{{"\t\tp.MergeExpected(far, k)\n", ""}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"end merge skipped", []printedEdit{{"\tp.MergeExpected(far, inner)\n\tfrom := p.lw", "\tfrom := p.lw"}}, "^TestDocumentBatchFreshParity$", []string{"."}},
		{"resync scans nothing", []printedEdit{{"\tif q >= 0 {\n\t\tr.Barred = q + 1\n", "\tif false {\n\t\tr.Barred = q + 1\n"}}, "^TestBudgetDocumentResyncSearchAndTailCountNothing$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"resync rescans", []printedEdit{{"\tif r.Seek < r.Barred {\n\t\treturn false\n\t}\n", ""}}, "^TestRunResyncTakesAtMostTwoSteps$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"resync searches below k", []printedEdit{{"\tif r.Seek < r.K {\n\t\tr.Seek = r.K\n\t}\n", ""}}, "^TestBudgetDocumentResyncSearchAndTailCountNothing$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"take of the parse before kept", []printedEdit{{"\tp.runTakeLast(r, at, last)", "\tp.runTakeLast(r, at, last)\n\tif r.OldLen() > 0 {\n\t\tp.LastRuns[RunKey{r.Key.Site, at}] = r.old.rec\n\t}"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	runPrintedMutants(t, "internal/runtime/state/call_exec.go", []printedMutant{
		{"lookup no advance", []printedEdit{{"if found && e.vgen() != p.Gen && !p.AdvanceEntry(e, start, p.Edits[:p.Gen]) {", "if false {"}}, "^TestBudgetDocumentReuseCancellationAndFreshRetry$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"reuse always shifts", []printedEdit{{"\t\tif e.shift() != 0 {\n", "\t\tif true {\n"}}, "^TestBudgetDiagnosticRecoveredLists$", []string{"syntaxir.dev/sxir/internal/runtime/vm"}},
		{"reuse never shifts", []printedEdit{{"\t\tif e.shift() != 0 {\n", "\t\tif false {\n"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
	})
}

// A funcEdit replaces the only copy of old in the function fn of the printed file, or in Longest the only copy
// in each of its two loops (longestLoops), so that the mutant has its fault whichever loop runs.
type funcEdit struct{ fn, old, new string }

// applyFuncEdits returns the text with the edits made.
func applyFuncEdits(t *testing.T, text string, edits []funcEdit) string {
	t.Helper()
	for _, e := range edits {
		head := "func (p *Parser) " + e.fn + "("
		start := strings.Index(text, head)
		if start < 0 {
			t.Fatalf("no function %s", e.fn)
		}
		length := strings.Index(text[start:], "\n}\n") + 1
		parts, indents := []string{text[start : start+length]}, []string{""}
		if e.fn == "Longest" {
			parts, indents = longestLoops(t, parts[0])
		}
		for i, part := range parts {
			// The lines of a loop that is nested deeper have more tabs. The first line of old needs none, since
			// it matches from the middle of a line.
			old, repl := indentLines(e.old, indents[i]), indentLines(e.new, indents[i])
			if n := strings.Count(part, old); n != 1 {
				t.Fatalf("%s has %d copies of %q, not one", e.fn, n, old)
			}
			parts[i] = strings.Replace(part, old, repl, 1)
		}
		text = text[:start] + strings.Join(parts, "") + text[start+length:]
	}
	return text
}

// longestLoops splits the body of Longest before its second loop over the candidates, and returns the parts with
// the tabs that the lines of each have more than those of the second. The first loop, for a list with a
// dispatch table, matches a candidate as the second does, inside two more blocks.
func longestLoops(t *testing.T, body string) (parts, indents []string) {
	t.Helper()
	const loop = "\tfor i = 0; i < len(l); i++ {\n"
	at := strings.Index(body, "\n"+loop) + 1
	if at == 0 || strings.Count(body, loop) != 2 || strings.Index(body, loop) >= at {
		t.Fatalf("Longest has not two loops over its candidates, the second outside a block")
	}
	return []string{body[:at], body[at:]}, []string{"\t\t", ""}
}

// indentLines returns text with tabs before each line that starts in it.
func indentLines(text, tabs string) string {
	end := ""
	if strings.HasSuffix(text, "\n") {
		text, end = text[:len(text)-1], "\n"
	}
	return strings.ReplaceAll(text, "\n", "\n"+tabs) + end
}

// mutantName names a mutant after its first edit.
func mutantName(edits []funcEdit) string {
	e := edits[0]
	return fmt.Sprintf("%s %q to %q", e.fn, strings.TrimSpace(e.old), strings.TrimSpace(e.new))
}

// A printedMutant is one broken variant of the printed file.
type printedMutant struct {
	name  string
	edits []printedEdit
	// tests is the -run pattern, pkgs the packages, of the tests that detect the mutant.
	tests string
	pkgs  []string
}

// A printedEdit replaces the only copy of old in the printed file.
type printedEdit struct{ old, new string }

// printedEdits returns the edits of a mutant of the printed file that they name. TestMutantAnchors checks the text
// that each of them replaces in the default tier.
func printedEdits(edits ...mutanttest.Edit) []printedEdit {
	printed := make([]printedEdit, len(edits))
	for i, e := range edits {
		printed[i] = printedEdit{e.Old, e.New}
	}
	return printed
}

// runPrintedMutants builds the tests of each mutant with the mutated copy of the printed file path
// in place of the file, and requires that they fail. path is slash-separated from the module root, and a
// missing file stops the test with its name and the package it was expected in (mutanttest.Source).
// The mutants build together, as one mutant schema per package (mutanttest.Batch).
func runPrintedMutants(t *testing.T, path string, mutants []printedMutant) {
	runPrintedMutantsOver(t, path, nil, mutants)
}

// runPrintedMutantsOver is runPrintedMutants with the replacements of over, by absolute path, in
// every overlay, for a mutant that takes edits of two files.
func runPrintedMutantsOver(t *testing.T, path string, over map[string]string, mutants []printedMutant) {
	runPrintedMutantsFlags(t, path, over, "", mutants)
}

// runPrintedMutantsFlags is runPrintedMutantsOver with flags added to GOFLAGS of the mutant builds, for a
// mutant that only the build of a reference control can kill.
func runPrintedMutantsFlags(t *testing.T, path string, over map[string]string, flags string, mutants []printedMutant) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	file, src := mutanttest.Source(t, path)
	broken := make([]string, len(mutants))
	index := make([]int, len(mutants))
	var batch []mutanttest.Mutant
	for i, m := range mutants {
		text := string(src)
		for _, e := range m.edits {
			if n := strings.Count(text, e.old); n != 1 {
				broken[i] = fmt.Sprintf("%s has %d copies of %q, not one", path, n, e.old)
				break
			}
			text = strings.Replace(text, e.old, e.new, 1)
		}
		index[i] = len(batch)
		if broken[i] == "" {
			batch = append(batch, mutanttest.Mutant{Replace: map[string]string{file: text}, Pkgs: m.pkgs, Run: m.tests})
		}
	}
	// -vet=off (in the Batch): the verdict reads what the tests report, and vet would only analyze the mutated code
	// again. The tests run in this module, which resolves without -mod=mod (TestMain).
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags(strings.Fields(flags)...)), over, batch)
	for i, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if broken[i] != "" {
				t.Fatal(broken[i])
			}
			out, err := b.Test(index[i])
			if err == nil {
				t.Fatalf("the tests passed with the mutant:\n%s", out)
			}
			if !strings.Contains(string(out), "--- FAIL: "+strings.Trim(m.tests, "^$")) {
				t.Fatalf("the tests failed for another reason than a failing test:\n%s", out)
			}
		})
	}
}

// TestCaptureFrameMutantsFail binds the capture-frame stack (internal/runtime/state/frame_stack.go):
// the frames given back are cleared, and no frame is given back while a carry can still name it.
func TestCaptureFrameMutantsFail(t *testing.T) {
	runPrintedMutants(t, "internal/runtime/state/frame_stack.go", []printedMutant{
		{"the frames are given back without clearing", []printedEdit{{"\t\tclear(s.slots[c][lo:hi])\n", "\t\t_, _ = lo, hi\n"}}, "^TestStreamCommitCountsNoUnits$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The carry of an activation outlives the levels that kept it, so a level that gave back the
	// frames of its operator parts would leave the carry a dead frame, which the poisoning build
	// catches where the level around it takes the carry.
	runPrintedMutantsFlags(t, "internal/runtime/state/operators_exec.go", nil, "-tags=sxir_frame_poison", []printedMutant{
		{"a level gives back the frames of its operator parts",
			[]printedEdit{{"\tv, ok := p.operatorsRuleExpr(r, min)\n\tp.Depth--\n", "\ttop := p.FrameTop()\n\tv, ok := p.operatorsRuleExpr(r, min)\n\tp.RewindFrames(top)\n\tp.Depth--\n"}},
			"^TestOperatorsCarryKeepsItsFrame$", []string{"."}},
	})
}

// TestMemoRecordMutantsFail binds the parts of the memo entries (internal/runtime/state/memo_table.go) in the
// engine: each mutant loses a part that an entry keeps outside its cell, or the record itself, and the
// tests named for it must fail. TestMemoEntryMutants of the library, whose table this is, has a mutant of each part.
func TestMemoRecordMutantsFail(t *testing.T) {
	state := []string{"syntaxir.dev/sxir/internal/runtime/state"}
	runPrintedMutants(t, "internal/runtime/state/memo_table.go", []printedMutant{
		{"an entry with a value loses its edits", printedEdits(mutanttest.Edit{File: "internal/runtime/state/memo_table.go", Old: "key := next&memoRefMask", New: "if d.v != *new(V) {\n\t\tref &^= memoGenMask\n\t}\n\tkey := next&memoRefMask"}), "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"the errors of an entry are lost", []printedEdit{{"r.errp = unsafe.Pointer(rs.err)", "_ = rs.err"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a set of several expectations is lost", []printedEdit{{"form = memoExpRare", "_ = r"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a present set of a leader of 16 or more is lost", []printedEdit{{"e.extend().present = s", "e.extend()"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a retired entry drops its extension", []printedEdit{{"t.freeExt = memoRef(r)", "_ = r"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a retired entry leaves its rare part to the next", []printedEdit{{"*t.rareOf(x) = memoRare{}", "_ = x.rare"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a parse of a Document loses the edits of new entries", printedEdits(mutanttest.Edit{File: "internal/runtime/state/memo_table.go", Old: "key := next&memoRefMask", New: "if d.v != *new(V) {\n\t\tref &^= memoGenMask\n\t}\n\tkey := next&memoRefMask"}), "^TestDocumentMovesReusedTrees$", []string{"."}},
	})
}
