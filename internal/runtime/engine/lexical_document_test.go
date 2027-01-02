package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestLexicalTwinsInsertingDocument checks that a Document that inserts missing tokens reads a long
// comment whose value is discarded once: a parse that inserts keeps no records of scan sites, so the entry
// of the comment alone answers the second call in a parse and the calls after an edit beside the comment.
// Blanks shorter than 16 units leave no entry, so each of their calls evaluates them.
func TestLexicalTwinsInsertingDocument(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.LexicalMissingGrammar)
	for _, back := range engineBackends {
		for _, c := range []struct {
			name, between string
			first, edited int
		}{
			// The first parse evaluates main and, at the name and at the end, item and name, and a parse after an
			// edit all but one of those at the end. The twin of ws comes on top: once in the first parse
			// and never after an edit where its evaluation goes far, and at both of its calls otherwise.
			{"a comment", "/* " + strings.Repeat("c", 400) + " */", 6, 4},
			{"16 blanks", strings.Repeat(" ", 16), 6, 4},
			{"15 blanks", strings.Repeat(" ", 15), 7, 6},
		} {
			t.Run(fmt.Sprintf("%s/%s", back, c.name), func(t *testing.T) {
				o := ParseOptions{Backend: back, Unit: input.Bytes, MissingTokens: 4}
				d, err := prog.NewDocumentWith("main", "a"+c.between, o)
				if err != nil {
					t.Fatal(err)
				}
				for i, want := range []int{c.first, c.edited, c.edited} {
					if i > 0 {
						if err := d.Edit(0, 0, "x"); err != nil {
							t.Fatal(err)
						}
					}
					n, err := d.ParseWith(o)
					fresh, ferr := prog.ParseWith("main", d.Text(), o)
					if got, want := codegentest.ResultJSON(n, err), codegentest.ResultJSON(fresh, ferr); got != want {
						t.Fatalf("parse %d: %.200s, from scratch %.200s", i, got, want)
					}
					if got := d.Stats().Evaluated; got != want {
						t.Errorf("parse %d: %d evaluations, want %d", i, got, want)
					}
				}
			})
		}
	}
}
