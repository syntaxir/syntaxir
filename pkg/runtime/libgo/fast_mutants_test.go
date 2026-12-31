package libgo_test

import (
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// fastInputLimitEdit refuses an input of exactly the Input limit.
var fastInputLimitEdit = mutanttest.Edit{File: "pkg/runtime/libgo/lib.go", Old: "if n > max {\n\t\tpanic", New: "if n >= max {\n\t\tpanic"}

// TestFastInputLimitMutant is the proof that TestStartFastInputLimit holds the Input limit at which
// StartFast leaves an input to the exact tier: refusing an input of exactly the limit fails it.
func TestFastInputLimitMutant(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	t.Parallel()
	tests := checkedLibTests(t, "TestStartFastInputLimit")
	overlay := libOverlay(t, func(name, src string) string {
		if name != path.Base(fastInputLimitEdit.File) {
			return src
		}
		out, err := fastInputLimitEdit.Apply(src)
		if err != nil {
			t.Fatal(err)
		}
		return out
	})
	out, err := tests.Mutated(t, overlay).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "--- FAIL: TestStartFastInputLimit ") {
		t.Errorf("the mutant passes TestStartFastInputLimit: %v\n%s", err, out)
	}
}

// fastFirstEdits leave out, each, a condition or an effect of the part of the first-call record that
// decides a first call without the general function (firstNew).
var fastFirstEdits = map[string]mutanttest.Edit{
	"no count":                {File: "pkg/runtime/libgo/memo_first.go", Old: "\t\tf.seen[w] |= b\n\t}\n\tc.calls++\n", New: "\t\tf.seen[w] |= b\n\t}\n"},
	"no eager test":           {File: "pkg/runtime/libgo/memo_first.go", Old: "if c.eager || c.calls == math.MaxInt32 {", New: "if c.calls == math.MaxInt32 {"},
	"no rescaling":            {File: "pkg/runtime/libgo/memo_first.go", Old: "if c.eager || c.calls == math.MaxInt32 {", New: "if c.eager || c.calls == math.MinInt32 {"},
	"repeated call":           {File: "pkg/runtime/libgo/memo_first.go", Old: "if w >= len(f.seen) || f.seen[w]&b != 0 {\n\t\t\treturn false", New: "if w >= len(f.seen) {\n\t\t\treturn false"},
	"repeated call in a page": {File: "pkg/runtime/libgo/memo_first.go", Old: "if page == nil || !markSeenPage(page, pos) {\n\t\t\treturn false\n\t\t}", New: "if page == nil {\n\t\t\treturn false\n\t\t}\n\t\tmarkSeenPage(page, pos)"},
}

// TestFastFirstMutants is the proof that TestFastFirst holds each condition of fastFirstEdits.
func TestFastFirstMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "TestFastFirst")
	for name, edit := range fastFirstEdits {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			overlay := libOverlay(t, func(file, src string) string {
				if file != path.Base(edit.File) {
					return src
				}
				out, err := edit.Apply(src)
				if err != nil {
					t.Fatal(err)
				}
				return out
			})
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "--- FAIL: TestFastFirst ") {
				t.Errorf("the mutant passes TestFastFirst: %v\n%s", err, out)
			}
		})
	}
}
