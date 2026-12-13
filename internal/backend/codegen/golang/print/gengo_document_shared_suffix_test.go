package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// A walk of a run site in a Document parse that takes a record after iterations of its own shares the
// rest of the walk, with no copy and no unit, and a resumed run that takes the record holds each taken
// iteration with the range its own evaluation examined ("Run Sites" in spec/runtime/parsing.md), which
// the engine's tests hold to at most the units of a parse from scratch (TestDocumentSharedSuffixFirstParse,
// TestDocumentSharedSuffixLongWitness, TestDocumentTakenIterationsKeepOwnRanges). A generated Document
// counts the engine's units on the same texts and edits, so the bound holds of it too.
func TestGeneratedDocumentUnitsAgreeWithEngineOnSharedSuffixes(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	witness := func(k int) string { return strings.Repeat("ab", 40) + ";1" + strings.Repeat("ab", k) + ";" }
	for _, c := range []struct {
		name, src string
		scripts   []documentScript
	}{
		{"takes after own iterations", `@start
rule main = R0 !.
rule R0 = R0 "a" (R2)? / !!R0 R2 / "a"
rule R1 = R1 / (("a")?)+
rule R2 = !R1`, []documentScript{
			{Initial: strings.Repeat("a", 16)},
			{Initial: strings.Repeat("a", 64), Edits: []documentEditStep{{32, 32, "a"}}},
		}},
		{"walks at descending positions", `@start
rule main = Warm ";" Body ";" !.
rule Warm = (&(L "x") "q" / "ab")*
rule L = ("ab" "")*
rule Body = "1" R1 / "2" R2
rule R1 = &(l:L "x") / "ab" &(l:L "x") / M
rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(d:D) M
rule D = "ab" D "!" / L
rule M = ("ab" "c"?)*`, []documentScript{{Initial: witness(400), Edits: []documentEditStep{{81, 82, "2"}}}}},
		{"taken iterations keep their own ranges", `@start
rule main = "ab" L "x" / L "y"
rule L = ("ab")*`, []documentScript{{Initial: strings.Repeat("ab", 100) + "y", Edits: []documentEditStep{{200, 201, "y"}, {100, 102, "ab"}}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			documentUnitsAgree(t, goBin, c.src, c.scripts)
		})
	}
}
