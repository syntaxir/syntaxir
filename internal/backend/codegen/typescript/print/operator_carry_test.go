package print_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// carryMutant is a change of the wiring of the carry in the generated TypeScript parsers: the edits of
// TSEdits.
type carryMutant struct {
	name  string
	edits [][2]string
}

// carryPartEdits returns the edits that drop each copy of a part of the carry between the parser's fields
// and the locals named from, as `this.carryX = fromX;` prints under ts-carry-fields: the copy becomes a read
// of the local.
func carryPartEdits(from string) [][2]string {
	var edits [][2]string
	for _, p := range []string{"A", "Pos", "Depth", "Newest", "Env", "CutFailed", "FailOp", "FailMin"} {
		edits = append(edits, [2]string{fmt.Sprintf("this.carry%s = %s%s;", p, from, p), fmt.Sprintf("void %s%s;", from, p)})
	}
	return edits
}

// carryForms are the forms of the carry in the TypeScript library: an object for each carry, and the
// parser's fields with the setting ts-carry-fields on, each with the mutants of its wiring.
var carryForms = []struct {
	name    string
	opts    common.GenOptions
	fields  bool
	mutants []carryMutant
}{
	{"objects", common.GenOptions{}, false, []carryMutant{
		{"an activation keeps the carry of its caller",
			[][2]string{{"    this.carry = null;\n    {\n", "    {\n"}}},
		{"an activation does not give the carry of its caller back",
			[][2]string{{"      this.carry = outer;\n      return v;", "      void outer;\n      return v;"}}},
		{"a failed right operand does not restore the carry",
			[][2]string{{"        this.carry = saved;\n        this.recordFailure(op, rmin);", "        void saved;\n        this.recordFailure(op, rmin);"}}},
		{"a failed right operand is not recorded", [][2]string{{"        this.recordFailure(op, rmin);\n", ""}}},
		{"a backtrack before the carry keeps it", [][2]string{{"      this.backtrackCarry(m0Pos);\n", ""}}},
		{"an equal binding makes a new environment", [][2]string{{"    if (old === val) return;\n", ""}}},
		{"a carry is taken at a deeper nesting", [][2]string{{" && this.depth <= c.depth && ", " && "}}},
	}},
	{"fields", common.GenOptions{Opt: map[string]int{"ts-carry-fields": 1}}, true, []carryMutant{
		{"an activation keeps the carry of its caller", [][2]string{{"    this.dropCarry();\n    {\n", "    {\n"}}},
		{"an activation does not give the carry of its caller back", carryPartEdits("outer")},
		{"a failed right operand does not restore the carry", carryPartEdits("saved")},
		{"a failed right operand is not recorded", [][2]string{{"        this.recordFailure(op, rmin);\n", ""}}},
		{"a backtrack before the carry keeps it", [][2]string{{"      this.backtrackCarry(m0Pos);\n", ""}}},
		{"an equal binding makes a new environment", [][2]string{{"    if (old === val) return;\n", ""}}},
		{"a dropped carry keeps its position", [][2]string{{"    this.carryPos = -1;\n", ""}}},
		{"a carry is taken at a deeper nesting", [][2]string{{"this.depth <= this.carryDepth && ", ""}}},
	}},
}

// TestOperatorCarryTSUnits compares the TypeScript parsers with the engine on the carry cases
// (codegentest.CarryCases), whose units the engine's tests pin: results, expectations and compute
// units, with the carry an object and in the parser's fields (ts-carry-fields). Changed to never take a
// carry, which is the parse without the carry, they count the repeated units of each case more and are
// otherwise equal. In the long tier, each mutant of the wiring of the carry must differ from the engine.
func TestOperatorCarryTSUnits(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.CarryCorpus()
	for _, form := range carryForms {
		t.Run(form.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.TSParsersUnitsMismatches(t, node, cases, form.opts, nil) {
				t.Error(m)
			}
			mutate, check := codegentest.NoCarryTS(t, form.fields)
			codegentest.NoCarryMismatches(t, codegentest.TSParsersUnitsMismatches(t, node, cases, form.opts, mutate))
			check()
			if !codegentest.Long() {
				return
			}
			for _, m := range form.mutants {
				mutate, check := codegentest.TSEdits(t, m.edits)
				if len(codegentest.TSParsersUnitsMismatches(t, node, cases, form.opts, mutate)) == 0 {
					t.Errorf("a parser in which %s agrees with the engine on the carry cases", m.name)
				}
				check()
			}
		})
	}
}
