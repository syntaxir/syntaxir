package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorCarryUnits compares the generated Go parsers, Node and typed, with the engine on the
// carry cases (codegentest.CarryCases), whose units the engine's tests pin: results, expectations and
// compute units. Built against a copy of the library that never takes a carry, which is the parse
// without the carry, they count the repeated units of each case more and are otherwise equal. In the
// long tier, each mutant of the wiring of the carry in the library must differ from the engine.
func TestOperatorCarryUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.CarryCorpus()
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	lib := codegentest.LibCopyWith(t, codegentest.NoCarryLibPatch(t), nil)
	codegentest.NoCarryMismatches(t, codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil))
	if !codegentest.Long() {
		return
	}
	// The node parser (Parser) and the typed parser (TParser) wire the carry each in their own code; the
	// binding of a variable, which both share, keeps the environment that keys the carry when it binds
	// the value the variable holds.
	for _, m := range []struct {
		name  string
		edits [][2]string
	}{
		{"an activation keeps the carry of its caller", [][2]string{{"\tp.carry = operatorsRuleCarry{}\n\t{\n", "\t{\n"}}},
		{"a typed activation keeps the carry of its caller", [][2]string{{"\tp.tcarry = toperatorsRuleCarry{}\n\t{\n", "\t{\n"}}},
		{"an activation does not give the carry of its caller back", [][2]string{{"\t\tp.carry = outer\n\t\treturn v, ok", "\t\t_ = outer\n\t\treturn v, ok"}}},
		{"a typed activation does not give the carry of its caller back", [][2]string{{"\t\tp.tcarry = outer\n\t\treturn v, ok", "\t\t_ = outer\n\t\treturn v, ok"}}},
		{"a failed right operand does not restore the carry", [][2]string{{"\t\t\tp.carry = saved\n", "\t\t\t_ = saved\n"}}},
		{"a typed failed right operand does not restore the carry", [][2]string{{"\t\t\tp.tcarry = saved\n", "\t\t\t_ = saved\n"}}},
		{"a failed right operand is not recorded", [][2]string{{"\t\t\tp.carry.failOp, p.carry.failMin = op, rmin\n", ""}}},
		{"a typed failed right operand is not recorded", [][2]string{{"\t\t\tp.tcarry.failOp, p.tcarry.failMin = op, rmin\n", ""}}},
		{"a backtrack before the carry keeps it",
			[][2]string{{"\t\tp.backtrackCarry(m0.Pos)\n\t} else if p.cutFailed {\n\t\treturn nil, false\n", "\t} else if p.cutFailed {\n\t\treturn nil, false\n"}}},
		{"a typed backtrack before the carry keeps it",
			[][2]string{{"\t\tp.backtrackCarry(m0.Pos)\n\t} else if p.cutFailed {\n\t\treturn nil, 0, false\n", "\t} else if p.cutFailed {\n\t\treturn nil, 0, false\n"}}},
		{"an equal binding makes a new environment", [][2]string{{"\tif p.Env.get(slot, p.envDepth) == val {", "\tif false && p.Env.get(slot, p.envDepth) == val {"}}},
	} {
		file := "operators_exec.go"
		if strings.Contains(m.edits[0][0], "p.Env.get") {
			file = "lib.go"
		}
		lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{file: m.edits}), nil)
		if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil)) == 0 {
			t.Errorf("a library in which %s agrees with the engine on the carry cases", m.name)
		}
	}
}
