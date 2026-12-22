package print_test

import (
	"math"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// operatorsBoundMutation drops the bound of the Operators Rule loop and the carry of the activation,
// which keeps the failure of a refused right operand too: a level then tries again every operator part
// that a level ending at the same position refused. It changes every loop that the parser prints per
// rule (go-static-operators).
var operatorsBoundMutation = [][2]string{
	{"level <= min || level > bound ||", "level <= min || level > bound && false ||"},
	{"a, took := p.TakeCarry(newest)", "a, took := p.TakeCarry(-1)"},
	{"if p.Carry.FailOp == op && p.Carry.FailMin == rmin {", "if false {"},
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

// operatorsBoundDeepMutation is operatorsBoundMutation for the resumable forms of the library's levels
// (deep_exec.go), which run the levels past the nesting that the goroutine stack holds, the printed
// functions of a rule handing a level over to them there: each text once, for a build that replaces
// every occurrence.
var operatorsBoundDeepMutation = [][2]string{
	{"level <= min || level > bound ||", "level <= min || level > bound && false ||"},
	{"fr_.a, took = p.TakeCarry(newest)", "fr_.a, took = p.TakeCarry(-1)"},
	{"if !(p.Carry.FailOp == op && p.Carry.FailMin == rmin) {", "if !(false) {"},
	{"if !(p.TCarry.FailOp == op && p.TCarry.FailMin == rmin) {", "if !(false) {"},
}

// operatorsBoundDeepTableMutation is operatorsBoundDeepMutation for a build that replaces the first
// occurrence of each text: the untyped form, then the typed one.
var operatorsBoundDeepTableMutation = [][2]string{
	operatorsBoundDeepMutation[0], operatorsBoundDeepMutation[0],
	operatorsBoundDeepMutation[1], operatorsBoundDeepMutation[1],
	operatorsBoundDeepMutation[2], operatorsBoundDeepMutation[3],
}

// TestOperatorsRefusedPartGeneratedLinear checks the cost contract of an Operators Rule that nests
// in generated parsers, in the form printed per rule and in the table form: on the probe of
// complexitytest, the levels that end at one position do not parse the right operand of a part that
// one of them refused again, so the spend is linear, and a loop without its bound and the carry makes
// it quadratic.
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
	for _, form := range []struct {
		name   string
		clean  spendBuild
		mutant spendBuild
	}{
		{"printed per rule", spendBuild{}, spendBuild{mutations: map[string][][2]string{"parser.go": operatorsBoundMutation, "libgo/deep_exec.go": operatorsBoundDeepMutation}, all: true}},
		{"table", spendBuild{noOpt: tableOperators.NoOpt}, spendBuild{noOpt: tableOperators.NoOpt, mutations: map[string][][2]string{"libgo/operators_exec.go": operatorsBoundTableMutation, "libgo/deep_exec.go": operatorsBoundDeepTableMutation}}},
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
