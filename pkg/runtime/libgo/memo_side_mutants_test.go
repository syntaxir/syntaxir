package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// memoSideMutants lose a part that a memo entry keeps outside its fixed part (lib.go, memoSide), or
// the record itself, in one way each.
var memoSideMutants = []goMutant{
	{"a stored entry without a record loses its edits", "lib.go", "setGens", "if g != 0 || m.x != nil {", "if m.x != nil {"},
	{"the errors of an entry without a rare part are lost", "lib.go", "setRecs", "if rs.err == nil && rs.list == nil && m.rareOrNil() == nil {", "if m.rareOrNil() == nil {"},
	{"a set of several expectations is lost", "lib.go", "setExps", "r.expp, r.expN = unsafe.SliceData(x), r.expN&sideErrList|uint32(len(x))", "_ = r"},
	{"a present set of a leader of 16 or more is lost", "lib.go", "setPresentSet", "m.rareOf(s).present = p", "_ = m.rareOf(s)"},
	{"a cleared entry drops its records", "lib.go", "clear", "*m = memoSide{x: x}", "*m = memoSide{}"},
	{"a cleared entry keeps the edits of its last result", "lib.go", "clear", "*x = memoExt{rare: r}", "_ = r"},
}

// TestMemoSideMutants is the proof that TestMemoSideKeepsItsRecords holds the records of the memo
// entries: with the source of each mutant, it fails.
func TestMemoSideMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range memoSideMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, "func (m *memoSide) ", m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestMemoSideKeepsItsRecords$").CombinedOutput()
			if err == nil {
				t.Fatalf("the record test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestMemoSideKeepsItsRecords") {
				t.Fatalf("the mutant %q fails no record test:\n%s", m.name, out)
			}
		})
	}
}
