//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// actionIndexMutants break seq.get, one way each.
var actionIndexMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"an index materializes the elements", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "t, d := valueimpl.Follow(x.(*valueimpl.Node), 0)\n\te, ed := D(t).Elem(i)\n\treturn p.shift(e, d+ed)",
		New: "items, _ := p.valItems(x)\n\treturn items[i]"}},
	{"an index drops the distance of a shift object of the list", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "return p.shift(e, d+ed)", New: "_ = d\n\treturn p.shift(e, ed)"}},
	{"an index drops the distance of the path in a chunked list", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "return p.shift(e, d+ed)", New: "_ = ed\n\treturn p.shift(e, d)"}},
}

// TestActionIndexMutants is the proof that TestActionIndexPlacesOneElement pins seq.get: with the source of
// each mutant, it fails.
func TestActionIndexMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	for _, m := range actionIndexMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			base := m.edit.File[strings.LastIndex(m.edit.File, "/")+1:]
			done := false
			overlay := libOverlay(t, func(name, src string) string {
				if name != base {
					return src
				}
				out, err := m.edit.Apply(src)
				if err != nil {
					t.Fatal(err)
				}
				done = true
				return out
			})
			if !done {
				t.Fatalf("the library has no %s", base)
			}
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestActionIndexPlacesOneElement$").CombinedOutput()
			if err == nil {
				t.Fatalf("the index test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestActionIndexPlacesOneElement") {
				t.Fatalf("the mutant %q fails no index test:\n%s", m.name, out)
			}
		})
	}
}
