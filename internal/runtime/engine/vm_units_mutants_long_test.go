//go:build sxir_long

package engine_test

import "testing"

// TestVMUnitsMutantsFail is the negative control of TestChargeAgreementEngine for the bytecode
// machines, which run Flow bodies: each mutant makes a machine count a unit that is no event, miss
// one that is, or skip an alternative whose calls the closure engine counts, so that its total
// differs from the closure engine's on a charge case.
func TestVMUnitsMutantsFail(t *testing.T) {
	const test = "^TestChargeAgreementEngine$"
	runPrintedMutants(t, "internal/runtime/vm/ivm.go", []printedMutant{
		{"the iterative machine counts a plain call twice",
			[]printedEdit{{"func (mc *ivmMachine) plainCallFrame(r *state.Rule, min int) iframe {\n\tp := mc.p\n", "func (mc *ivmMachine) plainCallFrame(r *state.Rule, min int) iframe {\n\tp := mc.p\n\tp.Spend()\n"}},
			test, []string{"."}},
	})
	runPrintedMutants(t, "internal/runtime/vm/flow.go", []printedMutant{
		{"a Flow loop step counts a unit",
			[]printedEdit{{"\t\tcase bytecode.FlowStep:\n", "\t\tcase bytecode.FlowStep:\n\t\t\tp.Spend()\n"}},
			test, []string{"."}},
		{"a Flow advance does not count its input",
			[]printedEdit{{"\t\tcase bytecode.FlowAdvance:\n\t\t\tp.AdvanceUnits(*at(w, r[0]), *at(w, r[1]))\n", "\t\tcase bytecode.FlowAdvance:\n\t\t\tp.Pos += *at(w, r[0])\n"}},
			"^TestChargeRegisterAdvance$", []string{"."}},
		{"a Flow character advance does not count its character",
			[]printedEdit{{"\t\tcase bytecode.FlowAdvanceChar:\n\t\t\tp.AdvanceUnits(*at(w, r[0]), 1)\n", "\t\tcase bytecode.FlowAdvanceChar:\n\t\t\tp.Pos += *at(w, r[0])\n"}},
			test, []string{"."}},
		{"a Flow recovery builds its error without counting it",
			[]printedEdit{{"p.RecoveryError(*at(w, r[1]), *at(e, r[2]))", "p.MakeError(*at(w, r[1]), *at(e, r[2]))"}},
			test, []string{"."}},
		{"a guard of a literal counts a unit",
			[]printedEdit{{"\t_, hit := p.MatchChar(ch, fold)\n", "\tp.Spend()\n\t_, hit := p.MatchChar(ch, fold)\n"}},
			test, []string{"."}},
		{"a guard of a class counts a unit",
			[]printedEdit{{"\thit := ok && vm.has(p, class, ch)\n", "\tp.Spend()\n\thit := ok && vm.has(p, class, ch)\n"}},
			test, []string{"."}},
	})
	runPrintedMutants(t, "internal/backend/closure/builder.go", []printedMutant{
		{"a skipped trivia run counts its bytes in CodePoints",
			[]printedEdit{{"run := p.PositionOf(p.Pos) - p.PositionOf(start)", "run := p.Pos - start"}},
			test, []string{"."}},
	})
	runPrintedMutants(t, "internal/runtime/vm/flow.go", []printedMutant{
		{"a skipped trivia run of a Flow counts its bytes in CodePoints",
			[]printedEdit{{"run := p.PositionOf(p.Pos) - p.PositionOf(start)", "run := p.Pos - start"}},
			test, []string{"."}},
	})
	runPrintedMutants(t, "internal/driver/vm.go", []printedMutant{
		{"the Flow table skips alternatives that call rules without counting the calls",
			[]printedEdit{{"Guards: lowerdata.GuardsEvent,", "Guards: lowerdata.GuardsKeep,"}},
			test, []string{"."}},
	})
}
