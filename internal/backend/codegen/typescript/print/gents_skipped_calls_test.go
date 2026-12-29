package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSkippedCallsPayForObservation checks that the generator prints the parsers of
// codegentest.SkippedCallShapes in every form with and without observability, that all of them make the
// effects of the skipped calls, and that only a parser with observability has the code that computes
// what the calls examine.
func TestSkippedCallsPayForObservation(t *testing.T) {
	t.Parallel()
	forms := []struct {
		name string
		opts common.GenOptions
	}{
		{"plain", common.GenOptions{}},
		{"without limits", common.GenOptions{NoLimitControls: true}},
		{"recognizer", common.GenOptions{Recognize: true}},
		{"types", common.GenOptions{Types: true}},
		{"document", common.GenOptions{Document: true}},
	}
	for _, c := range codegentest.SkippedCallShapes() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, f := range forms {
			for _, observe := range []bool{false, true} {
				o := f.opts
				o.Start, o.Observability = "main", observe
				code, err := codegentest.GenerateTSBundle(g, o)
				if err != nil {
					t.Errorf("%s, %s, observability %v: %v", c.Name, f.name, observe, err)
					continue
				}
				src := string(code)
				if !strings.Contains(src, "skipCallsFrom(") {
					t.Errorf("%s, %s, observability %v: the parser skips no call", c.Name, f.name, observe)
				}
				for _, name := range []string{"skipCallsObserved", "failEnd"} {
					if strings.Contains(src, name) != observe {
						t.Errorf("%s, %s, observability %v: the parser has %s: %v", c.Name, f.name, observe, name, !observe)
					}
				}
			}
		}
	}
}
