//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"strings"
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
)

// stepOf returns the text of the method Step of the frame type frame in the file of the module root,
// relative to it, which a mutant changes where the text it changes recurs in the Steps of other frames.
func stepOf(t *testing.T, file, frame string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", filepath.FromSlash(file)))
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "func (fr_ *"+frame+") Step(")
	if i < 0 {
		t.Fatalf("%s: no Step of %s", file, frame)
	}
	j := strings.Index(s[i:], "\n}\n")
	return s[i : i+j+3]
}

// TestDeepFormMutants checks that the tests of the resumable forms notice a parser that never hands a
// call over to them (DeepPast), that ignores the threshold in rule.body or in a level of an Operators
// Rule either way, that keeps the nesting of a call that a resumable form ended, that leaves the levels of
// the call stack out of the parse's memory, counts them only past the threshold, counts a level as one
// call whatever the grammar or leaves out the nesting of the calls that a guard skips, that takes frames from the stacks of another generated package, or
// whose observed wrapper observes a call that it hands over and that the library observes again, or
// whose back helpers convert a value that may nest in place instead of leaving it to the conversion in
// progress, or whose walks over a result (the conversion of a Node result, the copies of CloneValue, the
// moves of a typed Document) fill each value in place however deep it nests.
func TestDeepFormMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the library again for each mutant")
	}
	const deepExec = "pkg/runtime/libgo/deep_exec.go"
	depthKept := func(name, frame, want string) engineObservationMutant {
		old := stepOf(t, deepExec, frame)
		if strings.Count(old, "\tp.Depth--\n") != 1 {
			t.Fatalf("the Step of %s gives the nesting back %d times", frame, strings.Count(old, "\tp.Depth--\n"))
		}
		return engineObservationMutant{name: name, file: deepExec, old: old, new: strings.Replace(old, "\tp.Depth--\n", "", 1),
			runs: []engineObservationRun{expecting(deepNestingRun, want)}}
	}
	mutants := []engineObservationMutant{
		{name: "no handover", file: "pkg/runtime/libgo/deep.go",
			old: "func (p *Parser) DeepPast() bool { return p.Depth > p.deep.at }", new: "func (p *Parser) DeepPast() bool { return false }",
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "body always resumable", file: "pkg/runtime/libgo/lib.go",
			old: "if p.Depth > p.deep.at && r.Deep != nil {", new: "if r.Deep != nil {",
			runs: []engineObservationRun{expecting(deepThresholdRun, "at the threshold")}},
		{name: "body never resumable", file: "pkg/runtime/libgo/lib.go",
			old: "if p.Depth > p.deep.at && r.Deep != nil {", new: "if false && r.Deep != nil {",
			runs: []engineObservationRun{expecting(deepThresholdRun, "past the threshold")}},
		{name: "level always resumable", file: "pkg/runtime/libgo/deep.go",
			old: "(*valueimpl.Node, bool) {\n\tif p.Depth > p.deep.at {", new: "(*valueimpl.Node, bool) {\n\tif true {",
			runs: []engineObservationRun{expecting(deepThresholdRun, "below the threshold reached")}},
		{name: "level never resumable", file: "pkg/runtime/libgo/deep.go",
			old: "(*valueimpl.Node, bool) {\n\tif p.Depth > p.deep.at {", new: "(*valueimpl.Node, bool) {\n\tif false {",
			runs: []engineObservationRun{expecting(deepThresholdRun, "no parse past the threshold took a frame")}},
		depthKept("plain invocation keeps its nesting", "deepInvokePlainBodyFrame", "FAIL plain paren"),
		depthKept("invoke keeps its nesting", "deepInvokeFrame", "FAIL captured paren"),
		depthKept("level keeps its nesting", "deepOperatorsRuleLevelFrame", "FAIL prefix operator"),
		{name: "levels not counted", file: "pkg/runtime/libgo/budget_memory.go",
			old: "\t\tn = saturatingAdd(n, saturatingMul(uint64(p.depthPeak), p.g.levelBytes))\n", new: "",
			runs: []engineObservationRun{expecting(deepCountedRun, "a new level adds 0 bytes")}},
		{name: "levels counted past the threshold only", file: "pkg/runtime/libgo/lib.go",
			old: "\tp.depthPeak = p.Depth\n", new: "\tif p.Depth > p.deep.at {\n\t\tp.depthPeak = p.Depth\n\t}\n",
			runs: []engineObservationRun{expecting(deepMemoryRun, "in the default build")}},
		{name: "a level counted as one call", file: "internal/backend/codegen/golang/print/generator.go",
			old: "\targs := []string{strconv.Itoa(g.levelCalls)}\n", new: "\targs := []string{\"1\"}\n",
			runs: []engineObservationRun{expecting(deepMemoryRun, "less than 5 calls")}},
		{name: "a guard that skips leaves the nesting out", file: "pkg/runtime/libgo/lib.go",
			old: "\tif n := p.Depth + depth; n > p.depthPeak {\n\t\tp.depthPeak = n\n\t}\n\treturn true\n", new: "\treturn true\n",
			runs: []engineObservationRun{expecting(deepMemoryRun, "without them")}},
		{name: "stacks of another package", file: "pkg/runtime/libgo/deep.go",
			old: "\tif p.deep.owner != o {", new: "\tif false && p.deep.owner != o {",
			runs: []engineObservationRun{expecting(deepOwnerRun, "interface conversion")}},
		{name: "observed handover observed twice", file: "internal/backend/codegen/golang/print/observe.go",
			old:  "%[7]s if p.Observation == nil { return %[4]s(p) }\n p.Observation.Enter(%[5]q, p.Pos, 0)\n",
			new:  " if p.Observation == nil { return %[4]s(p) }\n p.Observation.Enter(%[5]q, p.Pos, 0)\n%[7]s",
			runs: []engineObservationRun{expecting(deepObservationRun, "the first producer has")}},
		{name: "back helpers convert what nests", file: "internal/backend/codegen/golang/print/types.go",
			old: "\t\treturn d + \".Later(\" + v + \")\"\n", new: "\t\treturn libAlias + \".TBack(\" + hooksName + \", \" + v + \")\"\n",
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "walks fill in place", file: "pkg/runtime/libgo/deep_walk.go",
			old: "func (w *DeepWalk) Deep() bool { return w.depth >= deepFrom }", new: "func (w *DeepWalk) Deep() bool { return false }",
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		{name: "moves fill in place", file: "pkg/runtime/libgo/typed_document_move.go",
			old: "\t\tm.pending = append(m.pending, seqMove{x, c})\n", new: "\t\tm.fill(x, c)\n",
			runs: []engineObservationRun{expecting(deepNestingRun, "goroutine stack exceeds")}},
		// The control changes nothing that the tests observe.
		{name: "control", file: "pkg/runtime/libgo/deep.go",
			old: "\ts.at = deepFrom\n", new: "\ts.at = deepFrom\n\t_ = s\n",
			runs: []engineObservationRun{deepThresholdRun, deepCountedRun, deepOwnerRun, deepNestingRun, deepObservationRun, deepMemoryRun}},
	}
	runSourceMutants(t, mutants)
}
