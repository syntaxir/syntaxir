//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

var (
	deepThresholdRun   = engineObservationRun{"./pkg/runtime/libgo", "TestDeepThreshold", "", ""}
	deepCountedRun     = engineObservationRun{"./pkg/runtime/libgo", "TestDeepFramesCounted", "", ""}
	deepOwnerRun       = engineObservationRun{"./pkg/runtime/libgo", "TestDeepStacksFollowTheirPackage", "", ""}
	deepNestingRun     = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDeepNesting", "", "sxir_long"}
	deepObservationRun = engineObservationRun{"./internal/backend/codegen/golang/print", "TestObservationsAgreeAcrossTheDeepThreshold", "", ""}
	deepMemoryRun      = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDeepMemory", "", "sxir_long"}
	deepParityRun      = engineObservationRun{"./internal/backend/codegen/golang/print", "TestGeneratedDeepFormsParity", "", "sxir_long"}
	deepDriverRun      = engineObservationRun{"./pkg/runtime/libgo", "TestDeepDriverRuns", "", ""}
	deepUnwindRun      = engineObservationRun{"./pkg/runtime/libgo", "TestDeepDriverUnwinds", "", ""}
	deepNestedRun      = engineObservationRun{"./pkg/runtime/libgo", "TestDeepDriverNestedRecovers", "", ""}
	deepLevelRun       = engineObservationRun{"./pkg/runtime/libgo", "TestDeepThresholdOfALevel", "", ""}
	deepLimitRun       = engineObservationRun{"./pkg/runtime/libgo", "TestDepthStopIsNoEvaluation", "", ""}
	resumeRun          = engineObservationRun{"./internal/backend/codegen/golang/print", "TestResumableFunctionsRun", "", ""}
	resumeAddressRun   = engineObservationRun{"./internal/backend/codegen/golang/print", "TestResumableAddressedLocalsStayInTheFrame", "", ""}
)

// The anchors of the mutants of the printed resumable forms in the library's deep_exec.go. The text that
// they change recurs in the Steps of other frames, so each anchor takes in what makes it the Step of one
// frame: the untyped invoke cuts the trail in place (the typed one drops it), the plain invocation makes
// the value of a valueless rule nil, and the level pushes the frame of the expression of an untyped
// Operators Rule.
const (
	// invokeEnd is the end of the Step of deepInvokeFrame, from its nesting given back to the value made.
	invokeEnd = "\tp.Depth--\n\tgoto l4\nl3:\nl4:\n\tp.Frame = prevFrame\n\tp.Cut = prevCut\n\tp.Trail = p.Trail[:trail]\n" +
		"\tif !ok {\n\t\tgoto l5\n\t}\n\tv = p.Finish(r, f, v, start)\n"
	// invokeEndNoDepth is invokeEnd without the nesting given back.
	invokeEndNoDepth = "\tgoto l4\nl3:\nl4:\n\tp.Frame = prevFrame\n\tp.Cut = prevCut\n\tp.Trail = p.Trail[:trail]\n" +
		"\tif !ok {\n\t\tgoto l5\n\t}\n\tv = p.Finish(r, f, v, start)\n"
	// plainEnd is the end of the Step of deepInvokePlainBodyFrame, from its nesting given back to the value made.
	plainEnd = "\tp.Depth--\n\tgoto l5\nl4:\nl5:\n\tp.Cut = prevCut\n\tp.Trail = p.Trail[:trail]\n\tif !ok {\n\t\tgoto l6\n\t}\n" +
		"\tif !r.Novalue {\n\t\tgoto l8\n\t}\n\tv = nil\n\tgoto l9\nl8:\n\tv = p.Finish(r, p.NewFrame(0), v, start)\n"
	// plainEndNoDepth is plainEnd without the nesting given back.
	plainEndNoDepth = "\tgoto l5\nl4:\nl5:\n\tp.Cut = prevCut\n\tp.Trail = p.Trail[:trail]\n\tif !ok {\n\t\tgoto l6\n\t}\n" +
		"\tif !r.Novalue {\n\t\tgoto l8\n\t}\n\tv = nil\n\tgoto l9\nl8:\n\tv = p.Finish(r, p.NewFrame(0), v, start)\n"
	// levelEnd is the end of the Step of deepOperatorsRuleLevelFrame, with its nesting given back.
	levelEnd = "\tp.deep.driver.push(p.deepTakeOperatorsRuleExpr(r, min))\n\treturn false\nr1:\n\tp.Depth--\n"
	// invokeRewind and plainRewind give back the frames of the calls of deepInvokeFrame and of
	// deepInvokePlainBodyFrame.
	invokeRewind = "l6:\n\tp.Env = prevEnv\n\tp.RewindFrames(frames)\n"
	plainRewind  = "l7:\n\tp.Env = prevEnv\n\tp.RewindFrames(frames)\n"
	// invokeSuspend is where the Step of deepInvokeFrame saves the start of the rule's match before it
	// suspends for the body.
	invokeSuspend = "\tfr_.start = start\n\tfr_.pc = 1\n\tp.deepBody(r, min)\n\treturn false\nr1:\n\tif !r.Rec {\n\t\tgoto l3\n\t}\n" + invokeEnd
)

// TestDeepFormMutants checks that the tests of the resumable forms notice a parser that never hands a
// call over to them (DeepPast), that ignores the threshold in rule.body or in a level of an Operators
// Rule either way, that keeps the nesting of a call that a resumable form ended or the frames that it took, that leaves the levels of
// the call stack out of the parse's memory, counts them only past the threshold, counts a level as one
// call whatever the grammar or leaves out the nesting of the calls that a guard skips, that takes frames from the stacks of another generated package, or
// whose observed wrapper observes a call that it hands over and that the library observes again, or
// whose back helpers convert a value that may nest in place instead of leaving it to the conversion in
// progress, or whose walks over a result (the conversion of a Node result, the copies of CloneValue, the
// moves of a typed Document) fill each value in place however deep it nests. They notice too the threshold
// or the nesting limit off by one, frames of the driver not cleared when given back, a cleanup not run on
// unwind, a nested driver that unwinds the frames of an outer one, a live local left out of a frame, an
// address-taken local copied instead of kept in the frame, and hoisting that moves an operand across a
// suspending call.
func TestDeepFormMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the library again for each mutant")
	}
	mutants := []engineObservationMutant{
		{name: "no handover", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "func (p *Parser) DeepPast() bool { return p.Depth > p.deep.at }", New: "func (p *Parser) DeepPast() bool { return false }"},
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "body always resumable", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "if p.Depth > p.deep.at && r.Deep != nil {", New: "if r.Deep != nil {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "at the threshold")}},
		{name: "body never resumable", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "if p.Depth > p.deep.at && r.Deep != nil {", New: "if false && r.Deep != nil {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "past the threshold")}},
		{name: "level always resumable", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "(*valueimpl.Node, bool) {\n\tif p.Depth > p.deep.at {", New: "(*valueimpl.Node, bool) {\n\tif true {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "below the threshold reached")}},
		{name: "level never resumable", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "(*valueimpl.Node, bool) {\n\tif p.Depth > p.deep.at {", New: "(*valueimpl.Node, bool) {\n\tif false {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "no parse past the threshold took a frame")}},
		{name: "plain invocation keeps its nesting", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: plainEnd, New: plainEndNoDepth},
			runs: []engineObservationRun{expecting(deepNestingRun, "FAIL plain paren")}},
		{name: "invoke keeps its nesting", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: invokeEnd, New: invokeEndNoDepth},
			runs: []engineObservationRun{expecting(deepNestingRun, "FAIL captured paren")}},
		{name: "level keeps its nesting", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: levelEnd,
			New: "\tp.deep.driver.push(p.deepTakeOperatorsRuleExpr(r, min))\n\treturn false\nr1:\n"},
			runs: []engineObservationRun{expecting(deepNestingRun, "FAIL prefix operator")}},
		// The frames of a call that a resumable form ends one after another past the threshold, which
		// the memory count shows when the form never gives them back.
		{name: "invoke keeps its frames", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: invokeRewind, New: "l6:\n\tp.Env = prevEnv\n"},
			runs: []engineObservationRun{expecting(deepMemoryRun, "in the default build")}},
		{name: "plain invocation keeps its frames", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: plainRewind, New: "l7:\n\tp.Env = prevEnv\n"},
			runs: []engineObservationRun{expecting(deepMemoryRun, "in the default build")}},
		{name: "levels not counted", edit: mutanttest.Edit{File: "pkg/runtime/libgo/budget_memory.go",
			Old: "\t\tn = saturatingAdd(n, saturatingMul(uint64(p.depthPeak), p.g.levelBytes))\n", New: ""},
			runs: []engineObservationRun{expecting(deepCountedRun, "a new level adds 0 bytes")}},
		{name: "levels counted past the threshold only", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "\tp.depthPeak = p.Depth\n", New: "\tif p.Depth > p.deep.at {\n\t\tp.depthPeak = p.Depth\n\t}\n"},
			runs: []engineObservationRun{expecting(deepMemoryRun, "in the default build")}},
		{name: "a level counted as one call", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/generator.go",
			Old: "\targs := []string{strconv.Itoa(g.levelCalls)}\n", New: "\targs := []string{\"1\"}\n"},
			runs: []engineObservationRun{expecting(deepMemoryRun, "less than 5 calls")}},
		{name: "a guard that skips leaves the nesting out", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "\tif n := p.Depth + depth; n > p.depthPeak {\n\t\tp.depthPeak = n\n\t}\n\treturn true\n", New: "\treturn true\n"},
			runs: []engineObservationRun{expecting(deepMemoryRun, "without them")}},
		{name: "stacks of another package", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "\tif p.deep.owner != o {", New: "\tif false && p.deep.owner != o {"},
			runs: []engineObservationRun{expecting(deepOwnerRun, "interface conversion")}},
		{name: "observed handover observed twice", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/observe.go",
			Old: "%[7]s if p.Observation == nil { return %[4]s(p) }\n p.Observation.Enter(%[5]q, p.Pos, 0)\n",
			New: " if p.Observation == nil { return %[4]s(p) }\n p.Observation.Enter(%[5]q, p.Pos, 0)\n%[7]s"},
			runs: []engineObservationRun{expecting(deepObservationRun, "the first producer has")}},
		{name: "back helpers convert what nests", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/types.go",
			Old: "\t\treturn d + \".Later(\" + v + \")\"\n", New: "\t\treturn libAlias + \".TBack(\" + hooksName + \", \" + v + \")\"\n"},
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "walks fill in place", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_walk.go",
			Old: "func (w *DeepWalk) Deep() bool { return w.depth >= deepFrom }", New: "func (w *DeepWalk) Deep() bool { return false }"},
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "moves fill in place", edit: mutanttest.Edit{File: "pkg/runtime/libgo/typed_document_move.go",
			Old: "\t\tm.pending = append(m.pending, seqMove{x, c})\n", New: "\t\tm.fill(x, c)\n"},
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "body resumable at the threshold", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "if p.Depth > p.deep.at && r.Deep != nil {", New: "if p.Depth >= p.deep.at && r.Deep != nil {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "at the threshold")}},
		{name: "typed body resumable at the threshold", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "if p.Depth > p.deep.at && r.Deep != nil {", New: "if p.Depth >= p.deep.at && r.Deep != nil {"},
			runs: []engineObservationRun{expecting(deepThresholdRun, "at the threshold")}},
		{name: "level resumable at the threshold", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "(*valueimpl.Node, bool) {\n\tif p.Depth > p.deep.at {", New: "(*valueimpl.Node, bool) {\n\tif p.Depth >= p.deep.at {"},
			runs: []engineObservationRun{expecting(deepLevelRun, "at the threshold")}},
		{name: "limit one level short", edit: mutanttest.Edit{File: "pkg/runtime/libgo/lib.go",
			Old: "\tif p.Depth > p.MaxDepth {\n\t\tp.TooDeep()\n", New: "\tif p.Depth >= p.MaxDepth {\n\t\tp.TooDeep()\n"},
			runs: []engineObservationRun{expecting(deepLimitRun, "reaches the nesting limit")}},
		{name: "frames not cleared when given back", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "\tvar zero T\n\ts.chunks[s.n/deepChunk][s.n%deepChunk] = zero\n", New: ""},
			runs: []engineObservationRun{expecting(deepDriverRun, "not cleared")}},
		{name: "cleanup not run on unwind", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "\t\tif c, ok := f.(cleaner[P]); ok {\n\t\t\tc.Cleanup(p)\n\t\t}\n", New: ""},
			runs: []engineObservationRun{expecting(deepUnwindRun, "log")}},
		{name: "inner driver unwinds the frames of an outer one", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "for i := len(d.frames) - 1; i >= base; i-- {", New: "for i := len(d.frames) - 1; i >= 0; i-- {"},
			runs: []engineObservationRun{expecting(deepNestedRun, "TestDeepDriverNestedRecovers")}},
		// A live local left out of a frame: in the library's printed resumable form of invoke, the start of
		// the rule's match, which the value's range reads after the body; in the printer, the locals live
		// only along the branch of a conditional.
		{name: "a live local left out of a frame", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep_exec.go", Old: invokeSuspend,
			New: "\tfr_.pc = 1\n\tp.deepBody(r, min)\n\treturn false\nr1:\n\tif !r.Rec {\n\t\tgoto l3\n\t}\n" + invokeEnd},
			runs: []engineObservationRun{expecting(deepParityRun, "differs from the default build")}},
		{name: "a local live along a branch left out of a frame", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/exec_resume.go",
			Old: "\t\tcase iIf:\n\t\t\treturn []int{i + 1, at[it.label]}\n", New: "\t\tcase iIf:\n\t\t\treturn []int{i + 1}\n"},
			runs: []engineObservationRun{expecting(resumeRun, "TestResumableFunctionsRun")}},
		{name: "an address-taken local copied", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/exec_resume.go",
			Old: "\t\tif !v.fin && rs.r.Addressed != nil && rs.r.Addressed(v.typ) {", New: "\t\tif false {"},
			runs: []engineObservationRun{expecting(resumeAddressRun, "a Step declares a local of an addressed type")}},
		{name: "hoisting moves an operand across a suspending call", edit: mutanttest.Edit{File: "internal/backend/codegen/golang/print/exec_resume.go",
			Old: "\t\tcase i < last:\n\t\t\tout[i] = rs.settle(x)\n", New: "\t\tcase i < last:\n\t\t\tout[i] = x\n"},
			runs: []engineObservationRun{expecting(resumeRun, "TestResumableFunctionsRun")}},
		// The control changes nothing that the tests observe.
		{name: "control", edit: mutanttest.Edit{File: "pkg/runtime/libgo/deep.go",
			Old: "\ts.at = deepFrom\n", New: "\ts.at = deepFrom\n\t_ = s\n"},
			runs: []engineObservationRun{deepThresholdRun, deepCountedRun, deepOwnerRun, deepNestingRun, deepObservationRun, deepMemoryRun,
				deepParityRun, deepDriverRun, deepUnwindRun, deepNestedRun, deepLevelRun, deepLimitRun, resumeRun, resumeAddressRun}},
	}
	runSourceMutants(t, mutants)
}
