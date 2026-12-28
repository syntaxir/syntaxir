package common_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestRunSiteUnitsAgree checks that generated Go and TypeScript parsers count the units of the
// engine's parse on the run-site grammars, on inputs long enough for their sites to turn hot at the
// span of the charge model (RunHotSpan), so that walks reuse records and take their elements, which
// counts nothing on any backend (spec/runtime/parsing.md, Compute Units). The corpus of TestUnitsAgree has no
// input that turns a site hot. The negative control builds the Go parsers against a library whose takes count a
// unit for each element taken, as a copy of the elements would, and expects a difference, so the inputs reach the
// takes.
func TestRunSiteUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.RunSiteCases(4, true)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("go with counted takes", func(t *testing.T) {
		t.Parallel()
		const take = "\t\ttail, cut := rn.list.SuffixCounted(rn.at, p.shift)\n"
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != "skip_runs_lib.go" {
				return src
			}
			if !strings.Contains(src, take) {
				t.Fatalf("libgo/skip_runs_lib.go has no %q", take)
			}
			return strings.Replace(src, take, "\t\tp.unitsSized(taken)\n"+take, 1)
		}, nil)
		if ms := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil); len(ms) == 0 {
			t.Error("a library whose takes count units agrees with the engine")
		}
	})
	t.Run("typescript", func(t *testing.T) {
		node := tooltest.RequireNode(t)
		t.Parallel()
		for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
}
