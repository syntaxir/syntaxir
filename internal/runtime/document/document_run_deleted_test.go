package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// runDeletedGrammar has a left-recursive rule whose run a Document takes over (runTakeHere) in the
// parse that made it, and a repetition that the edit shifts by a negative delta.
const runDeletedGrammar = `@start
rule main = list $$
rule list = list ";" item / item ("," item)*
rule item = [a-z]+ #atomic`

// TestDocumentRunAfterADeletionTakesTheShiftedRecord deletes input before a long run and parses again,
// twice: the second parse is of the same generation and takes over the record that the first made,
// which an edit that deletes input shifted by a negative offset. The search of the record with the
// position that stands for no edit must still find no element past it, so the run replays the
// elements before the edit and the shifted ones after it instead of evaluating them again. The
// counts are those of the reference build (sxir_reference_flat_document_runs), whose record is flat
// and never shifted: the parses of both forms compute the same, and a value-only check misses the
// difference.
func TestDocumentRunAfterADeletionTakesTheShiftedRecord(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, runDeletedGrammar)
	text := "abc" + strings.Repeat(",xy", 60)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(1, 2, ""); err != nil {
			t.Fatal(err)
		}
		for i, want := range []runtime.ParseStats{
			{Evaluated: 4, Reused: 123, MemoHits: 3, ResumedElements: 120},
			{Evaluated: 0, Reused: 1, MemoHits: 1, ResumedElements: 0},
		} {
			got, gotErr := d.Parse()
			fresh, freshErr := prog.ParseWith("main", d.Text(), ParseOptions{Backend: backend})
			if g, w := resultJSON(got, gotErr), resultJSON(fresh, freshErr); g != w {
				t.Fatalf("%s parse %d: Document %s, fresh %s", backend, i, g, w)
			}
			if st := d.Stats(); st != want {
				t.Errorf("%s parse %d: %+v, want %+v", backend, i, st, want)
			}
		}
	}
}
