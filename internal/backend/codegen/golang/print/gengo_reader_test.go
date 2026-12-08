package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedReaderMatchesString checks the reader entry points of generated Go parsers against
// their entry points of strings: the results, errors and compute units of ParseReader,
// RecognizeReader and ParseValueReader and of their ReaderAt forms equal those of Parse, Recognize
// and ParseValue of the same input, in both units, for every size of the reads. The cases compare
// units on multi-byte text, the conversions of texts and positions, and the corpus that compares
// generated parsers with the engine.
func TestGeneratedReaderMatchesString(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		cases := append(codegentest.EqualUnitsCases(), codegentest.ReaderTextCase())
		cases = append(cases, codegentest.CompareCases()...)
		for _, m := range codegentest.GeneratedReaderMismatches(t, goBin, cases) {
			t.Error(m)
		}
	})
}
