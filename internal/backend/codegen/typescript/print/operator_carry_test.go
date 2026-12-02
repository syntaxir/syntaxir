package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestOperatorCarryTSUnits compares the TypeScript parsers with the engine on the carry cases
// (codegentest.CarryCases), whose units the engine's tests pin: results, expectations and compute
// units. Changed to never take a carry, which is the parse without the carry, they count the
// repeated units of each case more and are otherwise equal. In the long tier, each mutant of the
// wiring of the carry must differ from the engine.
func TestOperatorCarryTSUnits(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.CarryCorpus()
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, nil) {
		t.Error(m)
	}
	mutate, check := codegentest.NoCarryTS(t)
	codegentest.NoCarryMismatches(t, codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, mutate))
	check()
	if !codegentest.Long() {
		return
	}
	for _, m := range []struct {
		name  string
		edits [][2]string
	}{
		{"an activation keeps the carry of its caller",
			[][2]string{{"    this.carry = null;\n    const v = this.operatorsRuleLevel(r, min);", "    const v = this.operatorsRuleLevel(r, min);"}}},
		{"an activation does not give the carry of its caller back",
			[][2]string{{"    this.carry = outer;\n    return v;", "    void outer;\n    return v;"}}},
		{"a failed right operand does not restore the carry",
			[][2]string{{"        this.carry = saved;\n        this.recordFailure(op, rmin);", "        void saved;\n        this.recordFailure(op, rmin);"}}},
		{"a failed right operand is not recorded", [][2]string{{"        this.recordFailure(op, rmin);\n", ""}}},
		{"a backtrack before the carry keeps it", [][2]string{{"      this.backtrackCarry(m0Pos);\n", ""}}},
		{"an equal binding makes a new environment", [][2]string{{"    if (old === val) return;\n", ""}}},
	} {
		mutate, check := codegentest.TSEdits(t, m.edits)
		if len(codegentest.TSParsersUnitsMismatches(t, node, cases, common.GenOptions{}, mutate)) == 0 {
			t.Errorf("a parser in which %s agrees with the engine on the carry cases", m.name)
		}
		check()
	}
}
