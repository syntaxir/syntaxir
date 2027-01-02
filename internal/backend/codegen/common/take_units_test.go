package common_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTakeUnitsControls is the negative control of the cases whose walks take records
// (codegentest.TakeCases), on which TestEqualUnitsCorpus and TestEqualUnitsTSCorpus hold the units of the
// generated parsers to the engine's: a parser that counts nothing for a take, one that counts a take of a
// record without an iteration that advanced, and one that counts a take at a site with a key besides the key
// must differ from the engine.
func TestTakeUnitsControls(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.TakeCases()
	goBin := "go"
	const goTake, tsTake = "if w.key == nil && r.end > p.Pos && p.countsWalks()", "if (w.key === null && r.end > this.pos && this.control !== null)"
	for _, c := range []struct{ name, goMutant, tsMutant string }{
		{"a take at no unit", "if false", "if (false)"},
		{"a take of a record without an advance", "if w.key == nil && p.countsWalks()", "if (w.key === null && this.control !== null)"},
		{"a take besides the key", "if r.end > p.Pos && p.countsWalks()", "if (r.end > this.pos && this.control !== null)"},
	} {
		t.Run("go/"+c.name, func(t *testing.T) {
			t.Parallel()
			lib := codegentest.LibCopyWith(t, func(name, src string) string {
				if name != "skip_walks.go" {
					return src
				}
				if strings.Count(src, goTake) != 1 {
					t.Fatalf("libgo/skip_walks.go has %q %d times, want once", goTake, strings.Count(src, goTake))
				}
				return strings.Replace(src, goTake, c.goMutant, 1)
			}, nil)
			if ms := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil); len(ms) == 0 {
				t.Error("the parsers agree with the engine")
			}
		})
		t.Run("typescript/"+c.name, func(t *testing.T) {
			node := tooltest.RequireNode(t)
			t.Parallel()
			ms := codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, func(src string) string {
				if strings.Count(src, tsTake) > 1 {
					t.Errorf("the parser has %q %d times", tsTake, strings.Count(src, tsTake))
				}
				return strings.Replace(src, tsTake, c.tsMutant, 1)
			})
			if len(ms) == 0 {
				t.Error("the parsers agree with the engine")
			}
		})
	}
}
