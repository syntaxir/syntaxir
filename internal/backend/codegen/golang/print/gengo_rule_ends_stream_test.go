package print_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// ruleEndsStream returns RuleEnds with the repetition of its start rule as a stream.
func ruleEndsStream(t *testing.T) string {
	t.Helper()
	const whole, stream = `rule main = (i:item -" "*)* $$`, `rule main = (item -" "*)* #stream $$`
	if strings.Count(codegentest.RuleEnds, whole) != 1 {
		t.Fatalf("RuleEnds has no start rule %s", whole)
	}
	return strings.Replace(codegentest.RuleEnds, whole, stream, 1)
}

// TestRuleEndsStreams checks generated streams with rule-ends against the engine's: the elements, the
// reads before each, the diagnostics and the errors. The end of the start rule must not run at its top
// call, whose value a stream does not build; the negative control is a library that runs it, which
// evaluates the action of StreamStartActionGrammar.
func TestRuleEndsStreams(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testRuleEndsStreams)
}

func testRuleEndsStreams(t *testing.T) {
	goBin := skipRunsGoBin(t)
	cases := append(slices.Clone(streamCorpus),
		codegentest.Case{Name: "rule ends", Src: ruleEndsStream(t), Inputs: codegentest.RuleEndsInputs})
	testGeneratedStreams(t, goBin, cases, ruleEndOptions(common.GenOptions{}))

	const top = "\tif p.streamTop(r) {\n\t\treturn nil\n\t}\n"
	patched := 0
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "lib.go" {
			return src
		}
		patched += strings.Count(src, top)
		return strings.Replace(src, top, "", 1)
	}, nil)
	if patched != 1 {
		t.Fatalf("lib.go tests for the top call of a stream %d times, want once", patched)
	}
	start := []codegentest.Case{{Name: "start action", Src: codegentest.StreamStartActionGrammar, Inputs: codegentest.StreamStartActionInputs}}
	if len(generatedStreamMismatches(t, goBin, lib, start, ruleEndOptions(common.GenOptions{}))) == 0 {
		t.Error("a stream that runs the end of its start rule agrees with the engine")
	}
}

// TestRuleEndsStreamMemory checks the window of the memory of generated streams with rule-ends, as
// TestGeneratedStreamMemoryWindow does without, and that no stream counts more memory after a commit
// with rule-ends than without.
func TestRuleEndsStreamMemory(t *testing.T) {
	t.Parallel()
	windows := append(slices.Clone(codegentest.StreamWindowCases),
		codegentest.StreamWindowCase{Name: "rule ends", Src: ruleEndsStream(t), Line: "mab nab qhab zhab uhab bhab ", Lines: 512, Per: 6})
	on := streamWindowCounts(t, windows, ruleEndOptions(common.GenOptions{}), nil)
	off := streamWindowCounts(t, windows, common.GenOptions{}, nil)
	for _, bad := range streamWindowProblems(on) {
		t.Errorf("with rule ends: %s", bad)
	}
	for i, a := range on {
		if b := off[i]; a.short > b.short || a.long > b.long {
			t.Errorf("%s: the largest counts are %d and %d bytes with rule ends and %d and %d without", a.name, a.short, a.long, b.short, b.long)
		}
	}
}
