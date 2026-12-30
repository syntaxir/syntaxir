package print_test

import (
	"maps"
	"math"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// operatorsBoundMutation drops the bound of the Operators Rule loop and the carry of the activation,
// which keeps the failure of a refused right operand too, where the levels share a carry: a level then
// tries again every operator part that a level ending at the same position refused. It changes every loop
// that the parser prints per rule (go-static-operators).
var operatorsBoundMutation = [][2]string{
	{"level <= min || level > bound ||", "level <= min || level > bound && false ||"},
	{"a, took := p.TakeCarry(newest)", "a, took := p.TakeCarry(-1)"},
	{"if p.Carry.FailOp == op && p.Carry.FailMin == rmin {", "if false {"},
}

// operatorsBoundReturnedMutation is operatorsBoundMutation for levels that return their outcomes
// (returned-operators): the level whose right operand failed leaves the operator that it refused, in place
// of none, to the level around it.
var operatorsBoundReturnedMutation = [][2]string{
	operatorsBoundMutation[0],
	{"\t\t\tp.Settled, p.CutFailed = rt.OperatorsRuleAttempt{}, false\n", "\t\t\tp.Settled, p.CutFailed = rt.OperatorsRuleAttempt{Op: op, Start: astart, End: aend}, false\n"},
}

// operatorsBoundTableMutation is operatorsBoundMutation for the table form: the first replacement of
// each text in the untyped interpreter of the embedded library, the second in the typed one, which
// holds the typed carry.
var operatorsBoundTableMutation = [][2]string{
	operatorsBoundMutation[0], operatorsBoundMutation[0],
	operatorsBoundMutation[1], operatorsBoundMutation[1],
	operatorsBoundMutation[2],
	{"if p.TCarry.FailOp == op && p.TCarry.FailMin == rmin {", "if false {"},
}

// TestOperatorsRefusedPartGeneratedLinear checks the cost contract of an Operators Rule that nests
// in generated parsers, in both forms printed per rule and in the table form: on the probe of
// complexitytest, the levels that end at one position do not parse the right operand of a part that
// one of them refused again, so the spend is linear, and a loop without its bound and what the levels
// keep of the refused part makes it quadratic.
func TestOperatorsRefusedPartGeneratedLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testOperatorsRefusedPartGeneratedLinear)
}

func testOperatorsRefusedPartGeneratedLinear(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	controls := []complexitytest.Control{{Name: "Operators Rule refused part", Source: complexitytest.OperatorsRefusedPartGrammar, Input: complexitytest.OperatorsRefusedPartInput}}
	sizes := []int{100, 200, 400}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	// The levels share the carry where they do not return their outcomes.
	carried := slices.Sorted(maps.Keys(withoutNodeSettings.Opt))
	for _, form := range []struct {
		name   string
		clean  spendBuild
		mutant spendBuild
	}{
		{"printed per rule", spendBuild{}, spendBuild{file: "parser.go", mutation: operatorsBoundReturnedMutation, all: true}},
		{"printed per rule, a shared carry", spendBuild{noOpt: carried}, spendBuild{noOpt: carried, file: "parser.go", mutation: operatorsBoundMutation, all: true}},
		{"table", spendBuild{noOpt: tableOperators.NoOpt}, spendBuild{noOpt: tableOperators.NoOpt, file: "libgo/operators_exec.go", mutation: operatorsBoundTableMutation}},
	} {
		spends, _ := libSpends(t, goBin, controls, sizes, nil, form.clean)
		t.Logf("%s: spends at %v: %v", form.name, sizes, spends)
		if _, hi := slopes(spends[0]); hi > 1.2 {
			t.Errorf("%s: spends %v grow faster than linearly", form.name, spends[0])
		}
		spends, _ = libSpends(t, goBin, controls, sizes, nil, form.mutant)
		t.Logf("%s: spends without the bound and the carry: %v", form.name, spends)
		if lo, _ := slopes(spends[0]); lo < 1.7 {
			t.Errorf("%s: without the bound and the carry: spends %v are not quadratic", form.name, spends[0])
		}
	}
}
