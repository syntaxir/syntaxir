package opttest

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestBuildSettingsKeepDocumentEdits checks seeded edit traces of the texts of
// codegentest.LexicalEditedDocuments on the engines' Documents, with and without missing-token insertion:
// each parse returns the tree and the error of a parse of its text from scratch, and with each
// optimization that acts on the engines turned off it counts the units, evaluations and reuses of the
// default build on every engine.
func TestBuildSettingsKeepDocumentEdits(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.LexicalEditedDocuments() {
		for _, missing := range []int{0, 3} {
			t.Run(fmt.Sprintf("%s/missing=%d", c.Name, missing), func(t *testing.T) {
				t.Parallel()
				want := documentEdits(t, c, pass.Settings{}, engine.Closure, missing)
				for _, b := range enginesRun[1:] {
					sameParses(t, fmt.Sprint(b), documentEdits(t, c, pass.Settings{}, b, missing), want)
				}
				for _, f := range pass.Flags() {
					if f.Backends&pass.Engines == 0 && f.Kind != pass.KindBuild {
						continue
					}
					s, err := pass.Settings{}.With(f.Name, 0)
					if err != nil {
						t.Fatal(err)
					}
					for _, b := range enginesRun {
						sameParses(t, fmt.Sprintf("%v with %s off", b, f.Name), documentEdits(t, c, s, b, missing), want)
					}
				}
			})
		}
	}
}

// sameParses reports the first parse of got, the parses of the build name, that is not that of want.
func sameParses(t *testing.T, name string, got, want []string) {
	t.Helper()
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: parse after edit %d: %s, want %s", name, i, got[i], want[i])
			return
		}
	}
}

// documentEdits returns a line for each parse of an edit trace of c, the first one included, on the
// engine b compiled under s, which inserts at most missing tokens.
func documentEdits(t *testing.T, c codegentest.EditedDocument, s pass.Settings, b engine.Backend, missing int) []string {
	t.Helper()
	prog := compileCase(t, codegentest.Case{Name: c.Name, Src: c.Src}, s)
	o := engine.ParseOptions{Backend: b, MissingTokens: missing}
	d, err := prog.NewDocumentWith("", c.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	text := c.Text
	var out []string
	for i, e := range append([]codegentest.DocumentEdit{{}}, c.Trace(150, 0x5eed)...) {
		if i > 0 {
			if err := d.Edit(e.Start, e.End, e.Text); err != nil {
				t.Fatal(err)
			}
			text = c.Apply(text, e)
		}
		var units uint64
		o.ComputeReport = &units
		n, err := d.ParseWith(o)
		fresh, ferr := prog.ParseWith("", text, engine.ParseOptions{Backend: b, MissingTokens: missing})
		if got, want := codegentest.ResultJSON(n, err), codegentest.ResultJSON(fresh, ferr); got != want {
			t.Fatalf("%v: parse after edit %d: %.300s, from scratch %.300s", b, i, got, want)
		}
		out = append(out, fmt.Sprintf("%d units, %+v, %v", units, d.Stats(), err == nil))
	}
	return out
}
