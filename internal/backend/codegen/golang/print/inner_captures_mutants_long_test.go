//go:build sxir_long

package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

var (
	// The engine's check of the values that the specification gives to the capture access cases, on
	// the closure backend, and of the agreement of the bytecode backends with it.
	captureAccessEngineRun = engineObservationRun{"./internal/runtime/engine", "TestCaptureAccessAcrossBackends", "--- FAIL: TestCaptureAccessAcrossBackends"}
	// The agreement of generated Go and TypeScript parsers with the engine on the same cases.
	captureAccessGoRun = engineObservationRun{"./internal/backend/codegen/golang/print", "TestCaptureAccessGeneratedGoParity", "--- FAIL: TestCaptureAccessGeneratedGoParity"}
	captureAccessTSRun = engineObservationRun{"./internal/backend/codegen/typescript/print", "TestCaptureAccessGeneratedTypeScriptParity", "--- FAIL: TestCaptureAccessGeneratedTypeScriptParity"}
)

// innerCaptureMutants stop the node of an alternative of a choice, of the operand of ? or of the expression
// of a #recover from carrying the captures made inside it, in the closure backend and in the Flow lowering
// that the bytecode backends and the generated Go and TypeScript parsers share.
var innerCaptureMutants = []engineObservationMutant{
	{name: "closure alternative", edit: mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "ms[i] = b.carry(alt.Body, singleMatcher(alt.Body.Attrs().Shape, ms[i]))", New: "ms[i] = singleMatcher(alt.Body.Attrs().Shape, ms[i])"},
		runs: []engineObservationRun{captureAccessEngineRun}},
	{name: "closure optional", edit: mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "m = b.carry(body, singleMatcher(body.Attrs().Shape, m))", New: "m = singleMatcher(body.Attrs().Shape, m)"},
		runs: []engineObservationRun{captureAccessEngineRun}},
	{name: "closure recovery", edit: mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "m = b.carry(body, captureMatcher(body.Attrs().Shape, m))", New: "m = captureMatcher(body.Attrs().Shape, m)"},
		runs: []engineObservationRun{captureAccessEngineRun}},
	{name: "flow alternative", edit: mutanttest.Edit{File: "internal/middleend/flowlower/lower.go",
		Old: "if build && carriesBody(a.Body) {", New: "if false && carriesBody(a.Body) {"},
		runs: []engineObservationRun{captureAccessEngineRun, captureAccessGoRun, captureAccessTSRun}},
	{name: "flow optional", edit: mutanttest.Edit{File: "internal/middleend/flowlower/lower.go",
		Old: "if build && carriesBody(n.Body) {\n\t\t\tc = l.carryBegin(n.Body, s)\n\t\t}\n\t\tx, cut", New: "if false && carriesBody(n.Body) {\n\t\t\tc = l.carryBegin(n.Body, s)\n\t\t}\n\t\tx, cut"},
		runs: []engineObservationRun{captureAccessEngineRun, captureAccessGoRun, captureAccessTSRun}},
	{name: "flow recovery", edit: mutanttest.Edit{File: "internal/middleend/flowlower/lower.go",
		Old: "if build && carriesBody(n.Body) {\n\t\tc = l.carryBegin(n.Body, s)\n\t}\n\tinner :=", New: "if false && carriesBody(n.Body) {\n\t\tc = l.carryBegin(n.Body, s)\n\t}\n\tinner :="},
		runs: []engineObservationRun{captureAccessEngineRun, captureAccessGoRun, captureAccessTSRun}},
	// The control changes nothing the tests observe, so that a failure of the others is their change.
	{name: "control", edit: mutanttest.Edit{File: "internal/middleend/flowlower/lower.go",
		Old: "if build && carriesBody(a.Body) {", New: "if build && (carriesBody(a.Body) || false) {"},
		runs: []engineObservationRun{{captureAccessEngineRun.pkg, captureAccessEngineRun.test, ""}, {captureAccessGoRun.pkg, captureAccessGoRun.test, ""}, {captureAccessTSRun.pkg, captureAccessTSRun.test, ""}}},
}

// TestInnerCaptureMutants checks that the capture access tests fail when the node of an alternative, of the
// operand of ? or of a recovered expression does not carry the captures made inside it, on each backend
// that builds that node.
func TestInnerCaptureMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the engine again for each mutant")
	}
	runSourceMutants(t, innerCaptureMutants)
}
