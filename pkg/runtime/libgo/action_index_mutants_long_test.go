//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// actionIndexMutants break list.at, one way each.
var actionIndexMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"an index materializes the elements", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "e, ed := D(l.list).Elem(i)\n\treturn p.shift(e, l.dist+ed)",
		New: "items := p.appendReader(nil, readerOf(l.list))\n\treturn p.shift(items[i], l.dist)"}},
	{"an index drops the distance of a shift object of the list", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "return p.shift(e, l.dist+ed)", New: "return p.shift(e, ed)"}},
	{"an index drops the distance of the path in a chunked list", mutanttest.Edit{File: "pkg/runtime/libgo/action_value.go",
		Old: "return p.shift(e, l.dist+ed)", New: "_ = ed\n\treturn p.shift(e, l.dist)"}},
}

// TestActionIndexMutants is the proof that TestActionIndexPlacesOneElement pins list.at: with the source of
// each mutant, it fails.
func TestActionIndexMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	tests := checkedLibTests(t, "TestActionIndexPlacesOneElement")
	for _, m := range actionIndexMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			out, err := tests.Mutated(t, editedLib(t, m.edit)).CombinedOutput()
			if err == nil {
				t.Fatalf("the index test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestActionIndexPlacesOneElement") {
				t.Fatalf("the mutant %q fails no index test:\n%s", m.name, out)
			}
		})
	}
}
