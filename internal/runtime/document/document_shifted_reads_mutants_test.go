package document_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// shiftedReadMutant changes in one way how the engine reads the elements of a list under a shift: file is
// slash-separated from the module root, and test the test of document_shifted_reads_test.go that must fail.
type shiftedReadMutant struct{ name, file, fn, old, new, test string }

var shiftedReadMutants = []shiftedReadMutant{
	{"an element read is not shifted", "internal/runtime/state/action_value.go", "seqAt", "return p.shift(n, d)", "return n", "TestDocumentShiftedReadsMatchFromScratch"},
	{"a kept element is not shifted", "internal/runtime/state/action_value.go", "seqElem", "x, d := items.Ref(i)\n\treturn p.shift(x, d)", "x, _ := items.Ref(i)\n\treturn x", "TestDocumentShiftedReadsMatchFromScratch"},
	{"the elements under a shift are materialized", "pkg/runtime/value/impl/seq.go", "ElemsOf", "\tif c := t.d.Chunked(); c != nil {", "\tif d != 0 {\n\t\treturn SeqOf(t.d.MaterializeElemsAt(d, ShiftHeap))\n\t}\n\tif c := t.d.Chunked(); c != nil {", "TestDocumentShiftedReadsBounded"},
}

// TestShiftedReadMutants is the proof that the tests of document_shifted_reads_test.go hold how the engine reads
// the elements of a list that a Document reuses under a shift: the values check fails when a read element is
// not placed at the distance of the list, and the bound fails when the reads build every element under the
// shift.
func TestShiftedReadMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	broken := make([]string, len(shiftedReadMutants))
	index := make([]int, len(shiftedReadMutants))
	var batch []mutanttest.Mutant
	for i, m := range shiftedReadMutants {
		path, src := mutanttest.Source(t, m.file)
		mutated, ok := codegentest.MutateFunc(string(src), m.fn, m.old, m.new)
		index[i] = len(batch)
		if !ok {
			broken[i] = fmt.Sprintf("%s has no %s with %q", m.file, m.fn, m.old)
			continue
		}
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{path: mutated}, Pkgs: []string{"./internal/runtime/document"}, Run: "^" + m.test + "$"})
	}
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), "GOFLAGS="), nil, batch)
	for i, m := range shiftedReadMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if broken[i] != "" {
				t.Fatal(broken[i])
			}
			out, err := b.Test(index[i])
			if err == nil {
				t.Fatalf("%s passes with the mutant %q:\n%s", m.test, m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: "+m.test) {
				t.Fatalf("the mutant %q does not fail %s:\n%s", m.name, m.test, out)
			}
		})
	}
}
