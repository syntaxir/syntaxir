package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestEqualUnitsCorpus compares the generated Go parsers, Node and typed, with the engine on the
// grammars of the differential tests of design record 083 (codegentest.EqualUnitsCases): results,
// expectations and compute units. The tests of the settings of that record run the same corpus with
// each setting off.
func TestEqualUnitsCorpus(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.EqualUnitsCases()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	// Negative control, in the long tier: a parser that charges one unit too many for a matched
	// literal of one character must be caught.
	if !codegentest.Long() {
		return
	}
	mutate := func(b []byte) []byte {
		return []byte(strings.ReplaceAll(string(b), "p.Pos++\n\t\tp.Units += 1\n", "p.Pos++\n\t\tp.Units += 2\n"))
	}
	if len(codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases[:1], common.GenOptions{}, mutate)) == 0 {
		t.Error("a parser that overcharges literals agrees with the engine on the calculator")
	}
}

// TestEqualUnitsGrowthCompare compares the generated Go parsers, Node and typed, with the engine on
// the grammars whose growths compare equal results that were built again (GrowthCompareCases): the
// typed parse must find the same results equal as the node comparison, under the same cap, whatever
// the representation of its values.
func TestEqualUnitsGrowthCompare(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.GrowthCompareCases()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	// Negative control, in the long tier: a typed comparison that counts four pairs for each pair of
	// the library's values, as a comparison by reflection did, reaches the cap on a shorter list.
	if !codegentest.Long() {
		return
	}
	const count = "\t*budget--\n\treturn *budget >= 0\n"
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "context_memo.go" {
			return src
		}
		if strings.Count(src, count) != 1 {
			t.Fatalf("context_memo.go has %d counts of a pair of typed values, want 1", strings.Count(src, count))
		}
		return strings.Replace(src, count, "\t*budget -= 4\n\treturn *budget >= 0\n", 1)
	}, nil)
	if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases[:1], common.GenOptions{}, nil)) == 0 {
		t.Error("a typed comparison that overcounts pairs agrees with the engine on lists at the cap")
	}
}

// TestEqualUnitsCalculators checks that the calculator grammars of the corpus are those of the
// examples.
func TestEqualUnitsCalculators(t *testing.T) {
	for file, src := range map[string]string{"calc_lr.sxir": codegentest.CalcLR, "calc.sxir": codegentest.CalcOps} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "examples", "calculator", file))
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimRight(l, " "); l != "" && !strings.HasPrefix(l, "//") {
				lines = append(lines, l)
			}
		}
		if got := strings.Join(lines, "\n") + "\n"; got != src {
			t.Errorf("%s differs from the copy in codegentest:\n%s", file, got)
		}
	}
}
