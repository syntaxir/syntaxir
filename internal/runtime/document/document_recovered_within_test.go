package document_test

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// recoveredRunGrammar repeats b inside l, so that l's entry holds the run of b. The lookahead of b
// recovers an error at an element that lacks "zz" ("kq;") and none at one that has it ("kzz;"): the
// lookahead keeps none of its errors, so the run records its elements (a run whose outcome keeps a
// recovered error is not recorded at all), and the element whose evaluation recovered one carries
// the bit all the same.
const recoveredRunGrammar = `rule main = l $$
rule l = b*
rule b = &w "k" [a-z]* ";"
rule w = (e "zz") #recover(skip=[^;]+ ";")
rule e = "k"`

// recoveredWithin reports, for each memo entry of the rule name in d, its position and whether its
// evaluation recovered an error (memo.recovered).
func recoveredWithin(prog *Program, d *document.Document, name string) map[int][]bool {
	id := int32(prog.ByName[name].ID)
	got := map[int][]bool{}
	d.Memo().EachAt(func(pos int, e *state.MemoEntry) {
		if e.Rule == id {
			got[pos] = append(got[pos], e.RecoveredWithin())
		}
	})
	return got
}

// runRecovered returns, for the run of b* in d, which starts at 0, the start of each element and
// whether its evaluation recovered an error (run.oldRecovered). Runs of the skip of a recovery start
// elsewhere.
func runRecovered(t *testing.T, d *document.Document) string {
	t.Helper()
	var s string
	found := 0
	for _, r := range d.Runs() {
		if len(r.Elems) == 0 || r.Elems[0].Start != 0 {
			continue
		}
		found++
		for _, el := range r.Elems {
			s += fmt.Sprintf("%d:%v ", el.Start, el.Recovered)
		}
	}
	if found != 1 {
		t.Fatalf("%d runs start at 0, want 1", found)
	}
	return s
}

// bEvaluated returns the positions at which a parse of d with o, which succeeds, evaluated the body
// of b.
func bEvaluated(t *testing.T, d *document.Document, o ParseOptions) []int {
	t.Helper()
	var at []int
	o.Trace = func(e TraceEvent) {
		if e.Kind == TraceExit && e.Rule == "b" && e.Evals > 0 {
			at = append(at, e.Pos)
		}
	}
	if _, err := d.ParseWith(o); err != nil {
		t.Fatal(err)
	}
	return at
}

// TestDocumentRecoveredWithinBits checks which entries and run elements of a Document carry the bit
// that their evaluation recovered an error, hereditarily, and so stay put when an edit comes before
// them (spec/runtime/documents.md). The units of a parse do not show every path that sets or reads
// the bit (the Document's own work counts no unit, and a wrong bit can leave the units and result
// unchanged), so this test reads the bit itself after each path:
//
//   - an evaluation that recovers an error marks its entry (memo.markRecovered), in a lookahead as
//     well;
//   - a memo hit on a marked entry marks the entry of the evaluation that made it (rec.inherit);
//   - the end of a run element that recovered an error marks the element (run.add), and one that
//     recovered none leaves it clear;
//   - a resumed element that is marked marks the entry of the evaluation that resumed it;
//   - an edit before a marked element bars resuming it, so that the parse evaluates it again.
func TestDocumentRecoveredWithinBits(t *testing.T) {
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		o := ParseOptions{Backend: b}
		t.Run(b.String()+"/hit", func(t *testing.T) {
			// The lookahead evaluates b, which recovers an error, and so does q, which then fails; r
			// takes b from the memo.
			prog := mustCompile(t, `rule main = &b q / r
rule q = b "!"
rule r = b $$
rule b = x:((e "zz") #recover(skip=[^;]+ ";")) => $x
rule e = "k"`)
			d, err := prog.NewDocumentWith("main", "kq;", o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.ParseWith(o); err == nil {
				t.Fatal("the parse recovered no error")
			}
			for _, c := range []struct {
				rule string
				want []bool
			}{{"b", []bool{true}}, {"q", []bool{true}}, {"r", []bool{true}}} {
				if got := recoveredWithin(prog, d, c.rule)[0]; !slices.Equal(got, c.want) {
					t.Errorf("entries of %s at 0 recovered %v, want %v", c.rule, got, c.want)
				}
			}
		})
		t.Run(b.String()+"/run", func(t *testing.T) {
			// Record the short run.
			o := o
			o.Tune = state.Tuning{MinRec: 1}
			prog := mustCompile(t, recoveredRunGrammar)
			d, err := prog.NewDocumentWith("main", "kzz;kq;kzz;", o)
			if err != nil {
				t.Fatal(err)
			}
			if at := bEvaluated(t, d, o); !slices.Equal(at, []int{0, 4, 7, 11}) {
				t.Fatalf("b evaluated at %v", at)
			}
			if got, want := runRecovered(t, d), "0:false 4:true 7:false "; got != want {
				t.Errorf("run elements %q, want %q", got, want)
			}
			if got := recoveredWithin(prog, d, "l")[0]; !slices.Equal(got, []bool{true}) {
				t.Errorf("entries of l recovered %v, want [true]", got)
			}

			// An edit after the run: the parse resumes the elements before it, the marked one
			// included, so l's new entry is marked by inheritance alone.
			if err := d.Edit(11, 11, "kzz;"); err != nil {
				t.Fatal(err)
			}
			if at := bEvaluated(t, d, o); slices.Contains(at, 4) {
				t.Fatalf("b evaluated at %v: the marked element was not resumed", at)
			}
			if got, want := runRecovered(t, d), "0:false 4:true 7:false 11:false "; got != want {
				t.Errorf("run elements after the edit %q, want %q", got, want)
			}
			if got := recoveredWithin(prog, d, "l")[0]; !slices.Equal(got, []bool{true}) {
				t.Errorf("entries of l after the edit recovered %v, want [true]", got)
			}

			// An edit before the run: the marked element, now at 8, is evaluated again, not resumed.
			if err := d.Edit(0, 0, "kzz;"); err != nil {
				t.Fatal(err)
			}
			if at := bEvaluated(t, d, o); !slices.Contains(at, 8) {
				t.Fatalf("b evaluated at %v: the marked element was resumed after an edit before it", at)
			}
			if got, want := runRecovered(t, d), "0:false 4:false 8:true 11:false 15:false "; got != want {
				t.Errorf("run elements after the second edit %q, want %q", got, want)
			}
		})
	}
}
