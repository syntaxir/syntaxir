package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// historyDropMutants change the rule for the edits that drop the history of a Document in one way each: in the
// decision printed into call_exec.go or in the lengths that document.go gives it.
var historyDropMutants = []struct {
	goMutant
	head string
}{
	{goMutant{"a text of 4096 units keeps its history", "call_exec.go", "historyDrops", "longest >= 4096", "longest > 4096"}, "func "},
	{goMutant{"a text of 4095 units drops its history", "call_exec.go", "historyDrops", "longest >= 4096", "longest >= 4095"}, "func "},
	{goMutant{"a quarter is too little", "call_exec.go", "historyDrops", "(longest-1)/4", "longest/4"}, "func "},
	{goMutant{"less than a quarter is enough", "call_exec.go", "historyDrops", "kept <= ", "kept < "}, "func "},
	{goMutant{"the text after the edit is not a longest one", "document.go", "editReuse", "\td.longest = max(d.longest, d.length)\n", ""}, "func (d *documentState) "},
	{goMutant{"the inserted units count as kept", "document.go", "editReuse", "historyDrops(length-(end-start), d.longest)", "historyDrops(d.length, d.longest)"}, "func (d *documentState) "},
	{goMutant{"a drop keeps the longest length", "document.go", "dropMemo", "\td.longest = d.length\n", ""}, "func (d *documentState) "},
}

// TestDocumentHistoryDropMutants is the proof that the tests of document_history_drop_test.go hold the rule: with the
// source of each mutant, one of them fails.
func TestDocumentHistoryDropMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range historyDropMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestDocumentHistory(DropsWithTheText|LengthStartsAgain)$").CombinedOutput()
			if err == nil {
				t.Fatalf("the tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestDocumentHistory") {
				t.Fatalf("the mutant %q fails no test of the rule:\n%s", m.name, out)
			}
		})
	}
}
