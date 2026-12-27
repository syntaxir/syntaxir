package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// missingRunGrammar evaluates R at 0 first outside a growth of L, where the lookahead of X grows L on
// its own, and then inside the growth of L at 0, after an insertion of "(". A lookahead that reads
// the failing seed of that growth ends R at once, so a run recorded the first time must not be
// resumed the second.
const missingRunGrammar = `rule L = "(" #missing R "?" / "x"+ "?" "z"
rule R = X*
rule X = &L "x"
@start
rule main = R "!" / L $$`

// TestDocumentRunLookaheadUnderInsertion checks that a Document with a limit of missing tokens
// parses as a fresh parse does where a recorded run grew an inserting leader inside a lookahead and
// the repetition runs again inside a growth of that leader.
func TestDocumentRunLookaheadUnderInsertion(t *testing.T) {
	prog := mustCompile(t, missingRunGrammar)
	for _, c := range []struct{ n, minRec int }{{2, 1}, {3, 1}, {16, 0}, {40, 0}} {
		text := strings.Repeat("x", c.n) + "?z"
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend, MissingTokens: 1000, Tune: state.Tuning{MinRec: c.minRec}}
			d, err := prog.NewDocumentWith("main", text, opts)
			if err != nil {
				t.Fatal(err)
			}
			got, gotErr := d.Parse()
			want, wantErr := prog.ParseWith("main", text, opts)
			t.Logf("%s, %d x: the fresh parse returns the error %v", backend, c.n, wantErr)
			if g, w := resultJSON(got, gotErr), resultJSON(want, wantErr); g != w {
				t.Errorf("%s, %d x: Document %s; fresh %s", backend, c.n, g, w)
			}
		}
	}
}
