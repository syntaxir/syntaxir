package document_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestDocumentRecoveryResumesReusedRun checks, on every backend, that the recovery pass of a Document
// parse resumes the #stream repetition of its start rule after the elements that the strict pass
// reused from the run of the parse before: the strict pass records the checkpoint of each reused
// element as of an element it evaluates, so that the parse after an edit at the end returns what a
// parse from scratch returns, and does not restart the recovery pass from the beginning of the input.
func TestDocumentRecoveryResumesReusedRun(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = item* #stream $$
rule item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic`)
	first := strings.Repeat("ax", 40) + "cz;"
	text := first + "b"
	for _, b := range docBackends {
		d, err := prog.NewDocumentWith("main", first, docRecovering(b, state.Tuning{}))
		if err != nil {
			t.Fatal(err)
		}
		d.Parse()
		if err := d.Edit(len(first), len(first), "b"); err != nil {
			t.Fatal(err)
		}
		if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", text, docRecovering(b, state.Tuning{}))); got != want {
			t.Errorf("%s: got %.300s; from scratch %.300s", b, got, want)
		}
		if s := d.Stats().Strict; s.ResumedElements == 0 {
			t.Errorf("%s: the strict pass after the edit reused no element: %+v", b, s)
		}
	}
}
