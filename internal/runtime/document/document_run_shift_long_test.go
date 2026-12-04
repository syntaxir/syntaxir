//go:build sxir_long

package document_test

import (
	"math/rand"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
)

// runShiftGrammars are repetitions whose elements a Document records as a run and reuses after an
// edit at moved positions: the values of the second grammar include elements that match nothing,
// whose nodes the move copies instead of moving in place, so that the resumed list holds values
// that the old list does not.
var runShiftGrammars = []string{
	`rule main = item ("," item)* $$
rule item = num / name
rule num = [0-9]+ #atomic
rule name = [a-z]+ #atomic`,
	`rule main = item ("," item)* $$
rule item = num / name / none
rule num = [0-9]+ #atomic
rule name = [a-z]+ #atomic
rule none = ""`,
}

// TestDocumentRunSharedSubtreesAfterRandomEdits edits long runs at random, with edits that change the
// length (so the old record, list and values of the elements after the edit move and are shared with
// the new ones) and edits that keep it, parses after each, and checks that every Document parse
// equals the fresh parse of its text, values and positions included, on every backend. It also checks
// that the runs were resumed, so that the equality is not one of two from-scratch parses.
func TestDocumentRunSharedSubtreesAfterRandomEdits(t *testing.T) {
	const pieces = "ab,12,,x9,k,7,"
	for gi, src := range runShiftGrammars {
		prog := mustCompile(t, src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: backend}
			rng := rand.New(rand.NewSource(int64(gi) + 346))
			resumed := 0
			for round := range 60 {
				n := 20 + rng.Intn(120)
				var b strings.Builder
				for i := range n {
					if i > 0 {
						b.WriteByte(',')
					}
					if rng.Intn(5) != 0 || gi == 0 {
						b.WriteString([]string{"ab", "12", "x9", "k", "7", "zz"}[rng.Intn(6)])
					}
				}
				d, err := prog.NewDocumentWith("main", b.String(), opts)
				if err != nil {
					t.Fatal(err)
				}
				for step := range 12 {
					got, gotErr := d.Parse()
					want, wantErr := prog.ParseWith("main", d.Text(), opts)
					if g, w := resultJSON(got, gotErr), resultJSON(want, wantErr); g != w {
						t.Fatalf("grammar %d %s round %d step %d text %q:\nDocument %s\nfresh    %s", gi, backend, round, step, d.Text(), g, w)
					}
					resumed += d.Resumed()
					l := len(d.Text())
					start := rng.Intn(l + 1)
					end := start + rng.Intn(min(4, l-start)+1)
					var ins string
					switch rng.Intn(4) {
					case 0: // the same length
						ins = strings.Repeat("q", end-start)
					case 1: // shorter, or deleting
						ins = ""
					default: // longer: a piece of the alphabet of the elements
						from := rng.Intn(len(pieces))
						ins = pieces[from:min(len(pieces), from+1+rng.Intn(3))]
					}
					if err := d.Edit(start, end, ins); err != nil {
						t.Fatal(err)
					}
				}
			}
			if resumed == 0 {
				t.Fatalf("grammar %d %s: no run was resumed", gi, backend)
			}
		}
	}
}
