package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
)

// TestDocumentRunWithRepeatMaximumResumes edits a repetition that a #repeat maximum ends, long enough
// to be recorded: an edit before the maximum moves its end over the old elements, so the resumed run
// must stop at the maximum and leave the rest to what follows it, whether the old run is longer or
// shorter than the new one. Every Document parse equals the fresh parse, and the run is resumed.
func TestDocumentRunWithRepeatMaximumResumes(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "@start\nrule main = x#repeat(3,24) y* $$\nrule x = [a-z]\nrule y = [a-z]")
	text := strings.Repeat("abcdefgh", 5)
	edits := []struct {
		start, end int
		text       string
	}{{10, 10, "zz"}, {0, 3, ""}, {30, 31, "q"}, {5, 5, "k"}, {2, 12, "mn"}, {0, 0, "pq"}, {39, 39, "z"}, {1, 2, ""}}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		resumed := 0
		for i := 0; i <= len(edits); i++ {
			got, gotErr := d.Parse()
			want, wantErr := prog.ParseWith("main", d.Text(), ParseOptions{Backend: backend})
			if g, w := resultJSON(got, gotErr), resultJSON(want, wantErr); g != w {
				t.Fatalf("%s after %d edits, text %q:\nDocument %s\nfresh    %s", backend, i, d.Text(), g, w)
			}
			resumed += d.Resumed()
			if i < len(edits) {
				if err := d.Edit(min(edits[i].start, len(d.Text())), min(edits[i].end, len(d.Text())), edits[i].text); err != nil {
					t.Fatal(err)
				}
			}
		}
		if resumed == 0 {
			t.Fatalf("%s: no run was resumed", backend)
		}
	}
}
