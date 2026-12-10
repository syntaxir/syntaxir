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
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestCallProtocolMutantsFail is the negative control of the tests of the engine's call protocol,
// which is printed from Exec IR (internal/runtime/state/call_exec.go): each mutant breaks one part of the protocol
// in a copy of the printed file, and the tests named for it must fail when they build with the
// copy in place of the file.
func TestCallProtocolMutantsFail(t *testing.T) {
	const reuse = "if found && (!c.ctx || p.ctxAllows(&c, e)) && (!e.silent || p.Silent > 0) && "
	const examine = "entry.Examined, entry.From, entry.Positional = uint32(p.Hw), int32(p.lw), false"
	const route = "\tif store == storeMemo {\n"
	runPrintedMutants(t, "internal/runtime/state/call_exec.go", []printedMutant{
		{"a failed call keeps its recovered errors",
			[]printedEdit{{"if !r.Leader && !ok {\n\t\tp.Recovered = p.Recovered[:rec]\n", "if !r.Leader && !ok {\n"}},
			"^TestDocumentFailedEntriesHoldNoErrors$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"an entry examines no input beyond its position",
			[]printedEdit{{examine, "entry.Examined, entry.From, entry.Positional = uint32(start), int32(p.lw), false"}},
			"^TestDocumentMatchesFreshParse$", []string{"."}},
		{"an entry examines nothing before its position",
			[]printedEdit{{examine, "entry.Examined, entry.From, entry.Positional = uint32(p.Hw), int32(start), false"}},
			"^TestDocumentEntriesExamineFromTheirPosition$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"a call reuses a result evaluated in a lookahead",
			[]printedEdit{{reuse, "if found && (!c.ctx || p.ctxAllows(&c, e)) && true && "}},
			"^TestMemoLookaheadStateEvaluations$", []string{"."}},
		{"a call in a context ignores the growths present",
			[]printedEdit{{reuse, "if found && true && (!e.silent || p.Silent > 0) && "}},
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
					"\terrs := p.recSince(rec)\n\tfar, inner := p.Unisolate(m)\n\tkept := p.Keep(inner)\n\tstore := storeMemo\n"},
				{"\t\t\tentry.SetRecs(p.Memo, p.recSince(rec))", "\t\t\tentry.SetRecs(p.Memo, errs)"},
				{"\t\t\te.SetRecs(p.Memo, p.recSince(rec))", "\t\t\te.SetRecs(p.Memo, errs)"},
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
		reset     = "\n\t\tp.Exp = p.Exp[:p.ExpBase]\n\t\tp.ExpBits = 0\n"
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
			[]printedEdit{{"\t\tp.Farthest = pos\n\t\tp.Exp = p.Exp[:p.ExpBase]\n", "\t\tp.Exp = p.Exp[:p.ExpBase]\n"}}, merge, here},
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
			[]printedEdit{{"max(1024, len(s))", "1024"}}, chunks, here},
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
			{{"Longest", "Errs: p.recSince(m0.Recovered)", "Errs: RecEntry{}"}},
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
			{{"LongestStep", "Errs: p.recSince(st.M0.Recovered)", "Errs: RecEntry{}"}},
			{{"LongestStep", "missing: p.MissingEvents(st.M0.missing)", "missing: nil"}},
			{{"LongestStep", "Env: p.Env,", "Env: st.M0.Env,"}},
			{{"LongestStep", "Cut: cut,", "Cut: false,"}},
			{{"LongestStep", "\t\tp.Reset(st.M0)\n\t} else {", "\t} else {"}},
			{{"skipTrivia", "\tp.Silent = p.Silent + 1\n", ""}, {"skipTrivia", "\tp.Silent = p.Silent - 1\n", ""}},
			{{"skipTrivia", "\t\tp.Reset(m)\n", ""}},
			{{"skipTrivia", "\t\tif p.Missing != nil {\n\t\t\tp.ResetMissing(m.missing)\n\t\t}\n", ""}},
			{{"skipTrivia", "\t\tp.Recovered = p.Recovered[:m.Recovered]\n", ""}},
			{{"TriviaBegin", "\tp.Silent = p.Silent + 1\n", ""}, {"TriviaEnd", "\tp.Silent = p.Silent - 1\n", ""}},
			{{"TriviaEnd", "\t\tp.Reset(m)\n", ""}},
			{{"TriviaEnd", "\t\tif p.Missing != nil {\n\t\t\tp.ResetMissing(m.missing)\n\t\t}\n", ""}},
			{{"TriviaEnd", "\t\tp.Recovered = p.Recovered[:m.Recovered]\n", ""}},
			{{"Reset", "\tp.Pos = m.Pos\n", ""}},
			{{"Reset", "\tp.Env = m.Env\n", ""}},
			{{"Reset", "\tif p.Missing != nil {\n\t\tp.ResetMissing(m.missing)\n\t}\n", ""}},
			{{"Reset", "\tp.Recovered = p.Recovered[:m.Recovered]\n", ""}},
			{{"ExprRhs", "st.Lhs, rhs)\n\tst.LastNone = -1\n", "st.Lhs, rhs)\n"}},
			{{"LongestStep", "\t\tp.cutFailed = st.CutFailed\n", ""}},
			{{"LongestStep", "\tp.Cut = false\n", ""}},
			{{"LongestStep", "\tp.Frame = f\n", ""}},
			{{"LongestStep", "\tst.I = st.I + 1\n", "\tst.I = st.I + 2\n"}},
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
			{{"Reset", "\tp.Trail = p.Trail[:m.Trail]\n", ""}},
		}},
		{"^TestBudgetStateOperatorsRuleFrameSnapshotAndRestoration$", "syntaxir.dev/sxir/internal/runtime/vm", [][]funcEdit{
			{{"Longest", "\t\t\tp.Saved = append(p.Saved[:0], f.Vals...)\n\t\t\tp.Reset(m0)\n\t\t\tcopy(f.Vals, p.Saved)\n", "\t\t\tp.Reset(m0)\n"}},
			{{"Longest", "\t\t\tp.Reset(m0)\n\t\t\tcopy(f.Vals", "\t\t\tcopy(f.Vals"}},
			{{"LongestStep", "\t\tp.Saved = append(p.Saved[:0], st.F.Vals...)\n\t\tp.Reset(st.M0)\n\t\tcopy(st.F.Vals, p.Saved)\n", "\t\tp.Reset(st.M0)\n"}},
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
		deliver = "\tif v != nil {\n\t\tnodes.D(v).Fresh = false\n\t}\n\tp.EmitCall = true\n\terr := p.Emit(v)\n\tp.EmitCall = false\n\tif err != nil {\n\t\tpanic(Fatal{Err: err})\n\t}\n"
		window  = "pos-p.Memo.Base >= 1024"
		prune   = "\tif " + window + " {\n\t\tp.streamDropRecords(pos)\n\t\tp.PruneStreamMemo(pos)\n\t}\n"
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
		{"a delivered element stays fresh",
			[]printedEdit{{"\tif v != nil {\n\t\tnodes.D(v).Fresh = false\n\t}\n", "\t_ = nodes.D(v)\n"}}, "^TestStreamCommitFreezesDeliveredElements$", inCore},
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
		{"a whole window does not prune", []printedEdit{{window, "pos-p.Memo.Base > 1024"}}, slide, inCore},
		{"less than a window prunes", []printedEdit{{window, "pos-p.Memo.Base >= 1023"}}, slide, inCore},
		{"the window ignores the floor", []printedEdit{{window, "pos >= 1024"}}, slide, inCore},
		{"the records stay", []printedEdit{{"\t\tp.streamDropRecords(pos)\n", ""}}, records, inCore},
		{"the record at the commit goes", []printedEdit{{"p.streamDropRecords(pos)", "p.streamDropRecords(pos + 1)"}}, records, inCore},
		{"the record before the commit stays", []printedEdit{{"p.streamDropRecords(pos)", "p.streamDropRecords(pos - 1)"}}, records, inCore},
		{"the memo is not pruned", []printedEdit{{"\t\tp.PruneStreamMemo(pos)\n", ""}}, slide, inCore},
		{"the memo loses the commit position", []printedEdit{{"p.PruneStreamMemo(pos)", "p.PruneStreamMemo(pos + 1)"}}, slide, inCore},
		{"the memo keeps the position before the commit", []printedEdit{{"p.PruneStreamMemo(pos)", "p.PruneStreamMemo(pos - 1)"}}, slide, inCore},
		{"a stream prunes after two windows", []printedEdit{{window, "pos-p.Memo.Base >= 2048"}}, held, here},
		{"a stream holds its whole memo", []printedEdit{{"\t\tp.PruneStreamMemo(pos)\n", ""}}, held, here},
		{"a stream holds every record", []printedEdit{{"\t\tp.streamDropRecords(pos)\n", ""}}, held, here},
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
	runPrintedMutants(t, "internal/runtime/state/skip_records.go", []printedMutant{
		{"dropped records stay counted", []printedEdit{{"\t\t\ts.expBytes -= r.countedBytes()\n", "\t\t\t_ = r\n"}}, held, here},
		{"an overwritten record stays counted", []printedEdit{{"\t\tif ok {\n\t\t\ts.expBytes -= old.countedBytes()\n\t\t}\n", ""}}, "^TestSkipRecordOverwriteCountsTheNewRecord$", inCore},
		{"a few records before the commit stay", []printedEdit{{"\ts.floor = pos\n", "\ts.floor = pos\n\tif len(s.recs) < 64 {\n\t\treturn\n\t}\n"}}, every, inCore},
	})
	runPrintedMutants(t, "internal/runtime/state/skip_walks.go", []printedMutant{
		{"what run-site records held stays counted", []printedEdit{{"\tp.recountSkipBytes()\n", ""}}, held, here},
	})
	runPrintedMutants(t, "internal/runtime/state/stream_ops.go", []printedMutant{
		{"an error of the diagnostic callback is ignored",
			[]printedEdit{{"if err := p.ReportRecovered(); err != nil {\n\t\tpanic(Fatal{Err: err})\n\t}", "_ = p.ReportRecovered()"}},
			"^TestStreamDiagnosticCallbackWithoutElementReceiverStopsBeforeLaterRead$", inCore},
		{"the trail stays", []printedEdit{{"\tp.Trail = p.Trail[:0]\n", ""}}, storage, vm},
		{"the frames stay", []printedEdit{{"\tif StreamFrameScratch {\n\t\t// Only the frames taken before the repetition began are live at an element boundary.\n\t\tp.RewindFrames(p.streamFrames)\n\t}\n", ""}}, "^TestStreamCommitDiscardsAndReleasesUnderAnyLimit$", inCore},
		{"the chunks stay", []printedEdit{{"\tp.splitChunks()\n", ""}}, held, here},
		{"the inactive trail stays",
			[]printedEdit{{"\tif StreamUndoCleanup {\n\t\tclear(p.Trail[:cap(p.Trail)])\n\t}\n", ""}}, storage, vm},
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
		{"the settled errors stay recorded", []printedEdit{{"\t\tp.Recovered = p.Recovered[:0]\n", ""}}, scratch, inCore},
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
// and the calls of the printed lookup. Each row breaks one step and fails the test it names. Four
// edits are left out because they change nothing a parse can reach.
//   - ShiftOf testing an edit's start for its end: the node of a reused result lies in the input the
//     result examined, and no edit since overlaps that input, so a node is before the start or at or
//     after the end, and the two tests agree.
//   - A lookup that applies the log to an entry that is current: the loop has no edit to apply, and
//     the entry is rewritten with its own values. Only a seed would differ, and the table holds none,
//     since the one store of a call takes its entry after GrowEnd cleared Growing.
//   - A lookup that reads all of p.Edits: a Document sets p.Gen to the length of the log it passes,
//     and no edit reaches the log during a parse.
//   - A model whose memo.store leaves the stored key among the held entries: the pending edits of a
//     lookup read the stored entry before the held ones, and memo.splice holds the entry again with
//     its own edits, so the held value under a stored key is never read.
func TestDocumentReuseMutantsFail(t *testing.T) {
	_, src := mutanttest.Source(t, "internal/runtime/state/document_exec.go")
	const budgeted, plain = "func (p *Parser) AdvanceEntry(", "\nfunc AdvanceEntry("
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
		{"budget: seed kept", form(budgeted, "\tif e.Growing {\n\t\treturn false\n\t}\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: seed always valid", form(budgeted, "\tif e.Growing {\n\t\treturn false\n\t}\n", "\tif e.Growing {\n\t\treturn true\n\t}\n"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: from wrong", form(budgeted, "from := int(e.From)", "from := int(e.From) + 1"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: examined wrong", form(budgeted, "examined := int(e.Examined)", "examined := int(e.End)"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shifted starts false", form(budgeted, "shifted := e.shifted()", "shifted := false"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: start at zero", form(budgeted, "for i = int(e.Vgen()); i < len(log); i++ {", "for i = 0; i < len(log); i++ {"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: one edit short", form(budgeted, "i < len(log); i++ {", "i < len(log)-1; i++ {"), "^TestBudgetDocumentReuseCancellationAndFreshRetry$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"budget: before lt", form(budgeted, "if examined <= log[i].Start {", "if examined < log[i].Start {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: before never", form(budgeted, "if examined <= log[i].Start {", "if false {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: before off by one", form(budgeted, "if examined <= log[i].Start {", "if examined <= log[i].Start+1 {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: after gt", form(budgeted, "from >= log[i].End &&", "from > log[i].End &&"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: after lower", form(budgeted, "from >= log[i].End &&", "from >= log[i].Start &&"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: after always", form(budgeted, "from >= log[i].End &&", "true &&"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: pin ignored", form(budgeted, " && !e.Positional", " "), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: errs ignored", form(budgeted, " && e.Recs().None()", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: invalid keeps going", form(budgeted, "\t\t\treturn false\n\t\t}\n\t\tdelta", "\t\t\tcontinue\n\t\t}\n\t\tdelta"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: from not moved", form(budgeted, "\t\tfrom = from + delta\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: examined not moved", form(budgeted, "\t\texamined = examined + delta\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shift not summed", form(budgeted, "\t\tshift = shift + delta\n", "\t\tshift = delta\n"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: value shift not summed", form(budgeted, "\t\tvshift = vshift + vdelta\n", "\t\tvshift = vdelta\n"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shifted always", form(budgeted, "shifted = shifted || vdelta != 0", "shifted = true"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shifted overwritten", form(budgeted, "shifted = shifted || vdelta != 0", "shifted = vdelta != 0"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shifted never", form(budgeted, "\t\tshifted = shifted || vdelta != 0\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: end not moved", form(budgeted, "\te.End += int32(shift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: range not stored", form(budgeted, "\te.From, e.Examined = int32(from), uint32(examined)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: far not moved", form(budgeted, "\te.Far += int32(shift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: value shift lost", form(budgeted, "\tx.shift += int32(vshift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: value shift replaced", form(budgeted, "x.shift += int32(vshift)", "x.shift = int32(vshift)"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: shifted not stored", form(budgeted, "\tx.shifted = shifted\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: vgen not stored", form(budgeted, "\tx.vgen = uint32(len(log))\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget: partial publish", form(budgeted, "\t\tif !(from >= log[i].End", "\t\te.ext(nil).vgen = uint32(i)\n\t\tif !(from >= log[i].End"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: seed kept", form(plain, "\tif e.Growing {\n\t\treturn false\n\t}\n", ""), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: seed always valid", form(plain, "\tif e.Growing {\n\t\treturn false\n\t}\n", "\tif e.Growing {\n\t\treturn true\n\t}\n"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: from wrong", form(plain, "from := int(e.From)", "from := int(e.From) + 1"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: examined wrong", form(plain, "examined := int(e.Examined)", "examined := int(e.End)"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shifted starts false", form(plain, "shifted := e.shifted()", "shifted := false"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: start at zero", form(plain, "for i = int(e.Vgen()); i < len(log); i++ {", "for i = 0; i < len(log); i++ {"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: one edit short", form(plain, "i < len(log); i++ {", "i < len(log)-1; i++ {"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: before lt", form(plain, "if examined <= log[i].Start {", "if examined < log[i].Start {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: before never", form(plain, "if examined <= log[i].Start {", "if false {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: before off by one", form(plain, "if examined <= log[i].Start {", "if examined <= log[i].Start+1 {"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: after gt", form(plain, "from >= log[i].End &&", "from > log[i].End &&"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: after lower", form(plain, "from >= log[i].End &&", "from >= log[i].Start &&"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: after always", form(plain, "from >= log[i].End &&", "true &&"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: pin ignored", form(plain, " && !e.Positional", " "), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: errs ignored", form(plain, " && e.Recs().None()", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: invalid keeps going", form(plain, "\t\t\treturn false\n\t\t}\n\t\tdelta", "\t\t\tcontinue\n\t\t}\n\t\tdelta"), "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"plain: from not moved", form(plain, "\t\tfrom = from + delta\n", ""), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: examined not moved", form(plain, "\t\texamined = examined + delta\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shift not summed", form(plain, "\t\tshift = shift + delta\n", "\t\tshift = delta\n"), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: value shift not summed", form(plain, "\t\tvshift = vshift + vdelta\n", "\t\tvshift = vdelta\n"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shifted always", form(plain, "shifted = shifted || vdelta != 0", "shifted = true"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shifted overwritten", form(plain, "shifted = shifted || vdelta != 0", "shifted = vdelta != 0"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shifted never", form(plain, "\t\tshifted = shifted || vdelta != 0\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: end not moved", form(plain, "\te.End += int32(shift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: range not stored", form(plain, "\te.From, e.Examined = int32(from), uint32(examined)\n", ""), "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: far not moved", form(plain, "\te.Far += int32(shift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: value shift lost", form(plain, "\tx.shift += int32(vshift)\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: value shift replaced", form(plain, "x.shift += int32(vshift)", "x.shift = int32(vshift)"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: shifted not stored", form(plain, "\tx.shifted = shifted\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: vgen not stored", form(plain, "\tx.vgen = uint32(len(log))\n", ""), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain: partial publish", form(plain, "\t\tif !(from >= log[i].End", "\t\te.ext(nil).vgen = uint32(i)\n\t\tif !(from >= log[i].End"), "^TestAdvanceEntryMatchesItsContract$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	// The table applies the edit to the entries at the positions it replaces (MemoTable.Splice).
	runPrintedMutants(t, "internal/runtime/state/memo.go", []printedMutant{
		{"edit splice skips its start", []printedEdit{{"for pos := ed.Start; pos <= ed.End; pos++ {", "for pos := ed.Start + 1; pos <= ed.End; pos++ {"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"edit decides none", []printedEdit{{"\t\t\t\tif AdvanceEntry(e, edits) {\n", "\t\t\t\tif false {\n"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"edit keeps all", []printedEdit{{"\t\t\t\tif AdvanceEntry(e, edits) {\n", "\t\t\t\tif AdvanceEntry(e, edits) || true {\n"}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"kept entry not moved", []printedEdit{{"\t\t\t\t\tto += ed.Delta\n", ""}}, "^TestEngineExecConformance$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	runPrintedMutants(t, "internal/runtime/state/document_ops.go", []printedMutant{
		{"edit not logged", []printedEdit{{"edits = append(edits, ed)\n\tt.Splice(edits)\n", "t.Splice(append(edits, ed))\n"}}, "^TestBudgetDocumentReuseCancellationAndFreshRetry$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"move base lost", []printedEdit{{"p.moveBase, p.baseShift = x.gen, int(x.shift)\n", "p.moveBase, p.baseShift = 0, int(x.shift)\n"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"move shift lost", []printedEdit{{"p.moveBase, p.baseShift = x.gen, int(x.shift)\n", "p.moveBase, p.baseShift = x.gen, 0\n"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"entry gen kept", []printedEdit{{"x.gen, x.shift, x.shifted = p.Gen, 0, false", "x.shift, x.shifted = 0, false"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"entry shift kept", []printedEdit{{"x.gen, x.shift, x.shifted = p.Gen, 0, false", "x.gen, x.shifted = p.Gen, false"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"entry shifted kept", []printedEdit{{"x.gen, x.shift, x.shifted = p.Gen, 0, false", "x.gen, x.shift = p.Gen, 0"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"nil moved not made", []printedEdit{{"\tif n == nil {\n\t\treturn\n\t}\n\tif p.Moved == nil {\n\t\tp.Moved = map[*value.Node]*value.Node{}\n\t}\n\tif nodes.D(n).Start == nodes.D(n).End {\n\t\te.Node", "\tif n == nil {\n\t\treturn\n\t}\n\tif nodes.D(n).Start == nodes.D(n).End {\n\t\te.Node"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty root not copied", []printedEdit{{"\t\te.Node = p.MoveEmpty(n, p.baseShift)\n\t} else if", "\t\tp.MoveEmpty(n, p.baseShift)\n\t} else if"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"root moved twice", []printedEdit{{"} else if nodes.D(n).Mark < p.Gen {\n\t\tp.MoveTree(n, p.ShiftOf(n))\n\t}\n\tp.ClearMovementSpend()\n}\n\n// ShiftOf", "} else {\n\t\tp.MoveTree(n, p.ShiftOf(n))\n\t}\n\tp.ClearMovementSpend()\n}\n\n// ShiftOf"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"no clear after entry", []printedEdit{{"\t\tp.MoveTree(n, p.ShiftOf(n))\n\t}\n\tp.ClearMovementSpend()\n}\n\n// ShiftOf", "\t\tp.MoveTree(n, p.ShiftOf(n))\n\t}\n}\n\n// ShiftOf"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof base lt", []printedEdit{{"if nodes.D(n).Mark <= p.moveBase {", "if nodes.D(n).Mark < p.moveBase {"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof never base", []printedEdit{{"if nodes.D(n).Mark <= p.moveBase {", "if false {"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof always base", []printedEdit{{"if nodes.D(n).Mark <= p.moveBase {", "if true {"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof no cache", []printedEdit{{"\tif d, ok := p.Shifts[nodes.D(n).Mark]; ok {\n\t\treturn d\n\t}\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof no charge", []printedEdit{{"\t\tp.Spend()\n\t\tif s >= ed.End {", "\t\tif s >= ed.End {"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"shiftof gt", []printedEdit{{"if s >= ed.End {", "if s > ed.End {"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"shiftof no store", []printedEdit{{"\tp.Shifts[nodes.D(n).Mark] = s - int(nodes.D(n).Start)\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree no charge", []printedEdit{{"func (p *Parser) MoveTree(n *value.Node, shift int) {\n\tp.Spend()\n", "func (p *Parser) MoveTree(n *value.Node, shift int) {\n"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree start", []printedEdit{{"\tnodes.D(n).Start += int32(shift)\n\tnodes.D(n).End += int32(shift)\n\tnodes.D(n).Mark = p.Gen", "\tnodes.D(n).End += int32(shift)\n\tnodes.D(n).Mark = p.Gen"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree end", []printedEdit{{"\tnodes.D(n).End += int32(shift)\n\tnodes.D(n).Mark = p.Gen", "\tnodes.D(n).Mark = p.Gen"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"tree gen", []printedEdit{{"\tnodes.D(n).Mark = p.Gen\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree child no charge", []printedEdit{{"range elems {\n\t\t\tp.Spend()\n\t\t\tif c != nil", "range elems {\n\t\t\tif c != nil"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree child ge", []printedEdit{{"if c != nil && nodes.D(c).Mark < p.Gen {\n\t\t\t\telems[i]", "if c != nil {\n\t\t\t\telems[i]"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree child not stored", []printedEdit{{"elems[i] = p.moveChild(c, gen, shift)", "_ = i\n\t\t\t\tp.moveChild(c, gen, shift)"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"tree field no charge", []printedEdit{{"range nodes.D(n).Fields {\n\t\tp.Spend()\n\t\tif c, ok", "range nodes.D(n).Fields {\n\t\tif c, ok"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree field ge", []printedEdit{{"ok && c != nil && nodes.D(c).Mark < p.Gen {", "ok && c != nil {"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tree field not stored", []printedEdit{{"nodes.D(n).Fields[i].Value = p.moveChild(c, gen, shift)", "_ = i\n\t\t\tp.moveChild(c, gen, shift)"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"child no generation", []printedEdit{{"\t\tif d.Mark != gen {\n\t\t\tshift = p.ShiftOf(c)\n\t\t}\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"child always generation", []printedEdit{{"if d.Mark != gen {", "if true {"}}, "^TestBudgetDocumentMovementChargesEdges$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"child empty unmoved", []printedEdit{{"\tif shift == 0 {\n\t\treturn c\n\t}\n\treturn p.MoveEmpty(c, shift)", "\treturn c"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"child empty zero copies", []printedEdit{{"\tif shift == 0 {\n\t\treturn c\n\t}\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty no charge", []printedEdit{{"func (p *Parser) MoveEmpty(n *value.Node, shift int) *value.Node {\n\tp.Spend()\n", "func (p *Parser) MoveEmpty(n *value.Node, shift int) *value.Node {\n"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty no sharing", []printedEdit{{"\tif c, ok := p.Moved[n]; ok {\n\t\treturn c\n\t}\n", ""}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"empty start", []printedEdit{{"\tnodes.D(c).Start += int32(shift)\n\tnodes.D(c).End += int32(shift)\n\tp.Moved", "\tnodes.D(c).End += int32(shift)\n\tp.Moved"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty end", []printedEdit{{"\tnodes.D(c).End += int32(shift)\n\tp.Moved", "\tp.Moved"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"empty not recorded", []printedEdit{{"\tp.Moved[n] = c\n", ""}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty children alias", []printedEdit{{"\t\t\tmoved := p.Nodes(len(elems))\n", "\t\t\tmoved := elems\n"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"empty chunked children alias", []printedEdit{{"nodes.D(c).SetChunked(valueimpl.NewChunked(moved))", "nodes.D(c).SetChunked(nodes.D(n).Chunked())"}}, "^TestDocMoveChunkedList$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty child no charge", []printedEdit{{"range elems {\n\t\t\t\tp.Spend()\n\t\t\t\tmoved[i]", "range elems {\n\t\t\t\tmoved[i]"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty chunked child no charge", []printedEdit{{"range nodes.D(n).All() {\n\t\t\tp.Spend()\n\t\t\tmoved[i]", "range nodes.D(n).All() {\n\t\t\tmoved[i]"}}, "^TestDocMoveChunkedList$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty field no charge", []printedEdit{{"range nodes.D(n).Fields {\n\t\t\tp.Spend()\n\t\t\tif vn", "range nodes.D(n).Fields {\n\t\t\tif vn"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"empty field not moved", []printedEdit{{"\t\t\t\tf.Value = p.moveDescendant(vn, nodes.D(n).Mark, shift)\n", "\t\t\t\t_ = vn\n"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"descendant nil", []printedEdit{{"\tcase c == nil:\n\t\treturn nil\n", ""}}, "^TestDocumentLeftRecursionMemberReparse$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"descendant empty kept", []printedEdit{{"\t\treturn p.MoveEmpty(c, shift)\n\tcase nodes.D(c).Mark < p.Gen:", "\t\treturn c\n\tcase nodes.D(c).Mark < p.Gen:"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"descendant unmoved", []printedEdit{{"\t\treturn p.moveChild(c, gen, shift)\n\t}\n\treturn c", "\t\treturn c\n\t}\n\treturn c"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"descendant always moved", []printedEdit{{"case nodes.D(c).Mark < p.Gen:\n\t\treturn p.moveChild(c, gen, shift)", "case true:\n\t\treturn p.moveChild(c, gen, shift)"}}, "^TestBudgetDocumentShiftReplayAndSharedEmptyGraph$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"value nil", []printedEdit{{"\tif v == nil {\n\t\treturn nil\n\t}\n\tif p.Moved", "\tif p.Moved"}}, "^TestDocumentResumeEdges$", []string{"."}},
		{"value base", []printedEdit{{"p.moveBase, p.baseShift = base, shift", "p.moveBase, p.baseShift = 0, shift"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"value shift", []printedEdit{{"p.moveBase, p.baseShift = base, shift", "p.moveBase, p.baseShift = base, 0"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"value empty kept", []printedEdit{{"\t\tv = p.MoveEmpty(v, shift)\n", "\t\tp.MoveEmpty(v, shift)\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"value gen", []printedEdit{{"} else if nodes.D(v).Mark < p.Gen {", "} else {"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"value no clear", []printedEdit{{"\t\tp.MoveTree(v, p.ShiftOf(v))\n\t}\n\tp.ClearMovementSpend()\n\treturn v", "\t\tp.MoveTree(v, p.ShiftOf(v))\n\t}\n\treturn v"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	runPrintedMutants(t, "internal/runtime/state/budget_document_checkpoints.go", []printedMutant{
		{"clear moved not charged", []printedEdit{{"\t\t\tp.Spend()\n\t\t\tdelete(p.Moved, key)", "\t\t\tdelete(p.Moved, key)"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"clear shifts not charged", []printedEdit{{"\t\tp.Spend()\n\t\tdelete(p.Shifts, key)", "\t\tdelete(p.Shifts, key)"}}, "^TestDocMoveChargesAtItsBound$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain clear shifts gone", []printedEdit{{"\t\tclear(p.Shifts)\n\t\treturn", "\t\treturn"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain clear moved gone", []printedEdit{{"\t\t} else {\n\t\t\tclear(p.Moved)\n\t\t}\n", "\t\t}\n"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain moved threshold low", []printedEdit{{"p.Control == nil {\n\t\tif len(p.Moved) > 1024 {", "p.Control == nil {\n\t\tif len(p.Moved) > 0 {"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain moved threshold high", []printedEdit{{"p.Control == nil {\n\t\tif len(p.Moved) > 1024 {", "p.Control == nil {\n\t\tif len(p.Moved) > 1025 {"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget moved threshold low", []printedEdit{{"\tif len(p.Moved) > 1024 {\n\t\tp.Moved = nil\n\t} else {\n\t\tfor key", "\tif len(p.Moved) > 8 {\n\t\tp.Moved = nil\n\t} else {\n\t\tfor key"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"budget moved threshold high", []printedEdit{{"\tif len(p.Moved) > 1024 {\n\t\tp.Moved = nil\n\t} else {\n\t\tfor key", "\tif len(p.Moved) > 1025 {\n\t\tp.Moved = nil\n\t} else {\n\t\tfor key"}}, "^TestClearMovementSpend$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain move keeps shifts", []printedEdit{{"\t\tclear(p.Shifts)\n\t\treturn", "\t\treturn"}}, "^TestDocumentMoveWithoutControl$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"plain move keeps a large map", []printedEdit{{"p.Control == nil {\n\t\tif len(p.Moved) > 1024 {", "p.Control == nil {\n\t\tif len(p.Moved) > 1 << 20 {"}}, "^TestDocumentMoveWithoutControl$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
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
		{"reuse charges", []printedEdit{{"\tv := p.runTake(r, i, shift, valueShift, gen)\n", "\tp.Spend()\n\tv := p.runTake(r, i, shift, valueShift, gen)\n"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"prefix ignores the edit", []printedEdit{{"\tif r.Old[r.K].examined > r.EditStart {", "\tif false {"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"tail merge skipped", []printedEdit{{"\t\tp.MergeExpected(far, k)\n", ""}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"end merge skipped", []printedEdit{{"\tp.MergeExpected(far, inner)\n\tfrom := p.lw", "\tfrom := p.lw"}}, "^TestDocumentBatchFreshParity$", []string{"."}},
		{"resync scans nothing", []printedEdit{{"\t\tif r.Old[q].From < r.EditEnd {", "\t\tif false {"}}, "^TestBudgetDocumentResyncSearchAndTailCountNothing$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"resync rescans", []printedEdit{{"\tif r.Seek < r.Barred {\n\t\treturn false\n\t}\n", ""}}, "^TestRunResyncScansEachOldElementOnce$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"resync searches from k", []printedEdit{{"\tif r.Seek < r.K {", "\tr.Seek = 0\n\tif r.Seek < r.K {"}}, "^TestRunResyncScansEachOldElementOnce$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
		{"take of the parse before kept", []printedEdit{{"\tp.runTakeLast(r, at, last)", "\tp.runTakeLast(r, at, last)\n\tif r.Old != nil {\n\t\tp.LastRuns[RunKey{r.Key.Site, at}] = &RunRecord{gen: uint32(last), Elems: r.Old}\n\t}"}}, "^TestRunOperationsChargeNoEvent$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
	runPrintedMutants(t, "internal/runtime/state/call_exec.go", []printedMutant{
		{"lookup no advance", []printedEdit{{"if found && e.Vgen() != p.Gen && !p.AdvanceEntry(e.withExt(p.Memo), p.Edits[:p.Gen]) {", "if false {"}}, "^TestBudgetDocumentReuseCancellationAndFreshRetry$", []string{"syntaxir.dev/sxir/internal/runtime/document"}},
		{"reuse always moves", []printedEdit{{"\t\tif e.shifted() {\n", "\t\tif true {\n"}}, "^TestBudgetDiagnosticRecoveredLists$", []string{"syntaxir.dev/sxir/internal/runtime/vm"}},
		{"reuse never moves", []printedEdit{{"\t\tif e.shifted() {\n", "\t\tif false {\n"}}, "^TestBudgetDocumentStaleMemoCallReplayIsBounded$", []string{"syntaxir.dev/sxir/internal/runtime/state"}},
	})
}

// A funcEdit replaces the only copy of old in the function fn of the printed file.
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
		body := text[start : start+length]
		if n := strings.Count(body, e.old); n != 1 {
			t.Fatalf("%s has %d copies of %q, not one", e.fn, n, e.old)
		}
		text = text[:start] + strings.Replace(body, e.old, e.new, 1) + text[start+length:]
	}
	return text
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
	b := mutanttest.NewBatch(t, "", append(os.Environ(), strings.TrimSpace("GOFLAGS=-trimpath "+flags)), over, batch)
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

// TestMemoRecordMutantsFail binds the records of the memo entries (internal/runtime/state/memo_entry.go):
// each mutant loses a part that an entry keeps outside its 72 bytes, or the record itself, and the
// tests named for it must fail.
func TestMemoRecordMutantsFail(t *testing.T) {
	state := []string{"syntaxir.dev/sxir/internal/runtime/state"}
	runPrintedMutants(t, "internal/runtime/state/memo_entry.go", []printedMutant{
		{"a stored entry without a record loses its edits", []printedEdit{{"\tif g != 0 || e.x != nil {\n\t\tx := e.ext(t)\n", "\tif e.x != nil {\n\t\tx := e.ext(t)\n"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a parse of a Document loses the edits of new entries", []printedEdit{{"\tif g != 0 || e.x != nil {\n\t\tx := e.ext(t)\n", "\tif e.x != nil {\n\t\tx := e.ext(t)\n"}}, "^TestDocumentMovesReusedTrees$", []string{"."}},
		{"the errors of an entry without a rare part are lost", []printedEdit{{"if rs.err == nil && rs.list == nil && e.rareOrNil() == nil {", "if e.rareOrNil() == nil {"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a set of several expectations is lost", []printedEdit{{"\t\tr.expp, r.expN = unsafe.SliceData(s), r.expN&sideErrList|uint32(len(s))\n", "\t\t_ = r\n"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a present set of a leader of 16 or more is lost", []printedEdit{{"\te.rare(t).present = s\n", "\t_ = e.rare(t)\n"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a cleared entry drops its records", []printedEdit{{"\t*e = MemoEntry{x: x}\n", "\t*e = MemoEntry{}\n"}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
		{"a cleared entry keeps the edits of its last result", []printedEdit{{"\t\t*x = memoExt{rare: r}\n", ""}}, "^TestMemoEntryKeepsWhatItIsGiven$", state},
	})
}
