//go:build sxir_long

package print_test

import (
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestGeneratedStreamFailsAfterDropsMutant is the negative control of the streams of
// StreamFailAfterDropsCorpus in TestGeneratedStreamsInsertMissingTokens: with a library whose reset
// cannot go back before the dropped insertions, the generated parser breaks on each stream whose
// start rule fails after the drops.
func TestGeneratedStreamFailsAfterDropsMutant(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	edit := mutanttest.Edit{File: "pkg/runtime/libgo/missing.go",
		Old: "\ti := n - s.dropped\n\tif i < 0 {\n\t\t// Only",
		New: "\ti := n - s.dropped\n\tif i < 0 && n < 0 {\n\t\t// Only"}
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != path.Base(edit.File) {
			return src
		}
		out, err := edit.Apply(src)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}, nil)
	for _, c := range codegentest.StreamFailAfterDropsCorpus() {
		if !c.Fails {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			ms, err := runGeneratedStreamInsertions(t, goBin, lib,
				[]codegentest.Case{{Name: c.Name, Src: c.Grammar("streamed", "main"), Inputs: c.Inputs}})
			got := strings.Join(ms, "\n")
			if err != nil {
				got = err.Error()
			}
			if !strings.Contains(got, "slice bounds out of range") {
				t.Fatalf("the mutant does not break the reset:\n%s", got)
			}
		})
	}
}
