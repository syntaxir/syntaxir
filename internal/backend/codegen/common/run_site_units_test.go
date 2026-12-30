package common_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestRunSiteUnitsAgree checks that generated Go and TypeScript parsers count the units of the
// engine's parse on the run-site grammars, on inputs long enough for their sites to turn hot at the
// span of the charge model (RunHotSpan), so that walks reuse records and copy their suffixes: a
// suffix copy counts a unit for each element it copies on every backend (spec/runtime/parsing.md,
// Compute Units). The corpus of TestUnitsAgree has no input that turns a site hot. The negative
// control builds the Go parsers against a library whose suffix copies count nothing, and expects a
// difference, so the inputs reach the copies.
func TestRunSiteUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	cases := codegentest.RunSiteCases(4, true)
	goBin := "go"
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("go without suffix copies", func(t *testing.T) {
		t.Parallel()
		const charge = "p.unitsSized(n) // a suffix copy"
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != "skip_runs_lib.go" {
				return src
			}
			if !strings.Contains(src, charge) {
				t.Fatalf("libgo/skip_runs_lib.go has no %q", charge)
			}
			return strings.Replace(src, charge, "_ = n // a suffix copy", 1)
		}, nil)
		if ms := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil); len(ms) == 0 {
			t.Error("a library whose suffix copies count no unit agrees with the engine")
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

// TestRunSiteShortWalkUnitsAgree checks that generated Go and TypeScript parsers leave a walk of a run site
// that has fewer characters than the hot span out of the site, as the engine does (TestRunSiteShortWalkUnits),
// also where it has that many bytes: nested calls walk the site back from the end of the input, and the site
// turns hot at the same walk everywhere, so the parses and recognitions count the same units. The negative
// control builds the Go parsers against a library that compares the bytes of a walk.
func TestRunSiteShortWalkUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	var cases []codegentest.Case
	for _, char := range []string{"a", "é"} {
		cases = append(cases, codegentest.Case{
			Name:   "short walks of " + char,
			Src:    fmt.Sprintf("rule main = %[1]q main \"!\" / x*\nrule x = %[1]q", char),
			Inputs: []string{strings.Repeat(char, 200)},
		})
	}
	goBin := "go"
	t.Run("go", func(t *testing.T) {
		t.Parallel()
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
	t.Run("go comparing bytes", func(t *testing.T) {
		t.Parallel()
		const length = "utf8.RuneCountInString(walk) >= span"
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != "skip_runs_lib.go" {
				return src
			}
			if !strings.Contains(src, length) {
				t.Fatalf("libgo/skip_runs_lib.go has no %q", length)
			}
			return strings.Replace(src, length, "len(walk) >= span", 1)
		}, nil)
		if ms := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil); len(ms) == 0 {
			t.Error("a library that compares the bytes of a walk with the hot span agrees with the engine")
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
