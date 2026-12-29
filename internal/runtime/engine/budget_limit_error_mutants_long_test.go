//go:build sxir_long && !sxir_budget_controls_reference

package engine_test

import "testing"

// TestEngineLimitErrorsMutants checks that TestEngineLimitErrors fails for an engine whose compute
// LimitError requests a unit, whose check stops a parse that used no more than the limit, or whose
// bytecode machine counts the steps of its loops, which the closure backend does not count, and that
// TestRecoveryPassLimitError fails for one whose LimitError under the default limit includes the units
// of the strict pass.
func TestEngineLimitErrorsMutants(t *testing.T) {
	t.Parallel()
	const tests = "^TestEngineLimitErrors$"
	t.Run("engine", func(t *testing.T) {
		runPrintedMutants(t, "internal/runtime/state/budget_control.go", []printedMutant{
			{"a limit error requests a unit",
				[]printedEdit{{"\t\t\tUsed: c.Used - c.unreported(), Hotspot: c.hotspot(),\n", "\t\t\tUsed: c.Used - c.unreported(), Requested: 1, Hotspot: c.hotspot(),\n"}}, tests, []string{"."}},
			{"a check stops a parse at the limit",
				[]printedEdit{
					{"c.Limits.Compute != 0 && c.Used > c.Limits.Compute {\n\t\tc.chargeSlow()", "c.Limits.Compute != 0 && c.Used >= c.Limits.Compute {\n\t\tc.chargeSlow()"},
					{"if c.Limits.Compute != 0 && c.Used > c.Limits.Compute {\n\t\tpanic(", "if c.Limits.Compute != 0 && c.Used >= c.Limits.Compute {\n\t\tpanic("},
				}, tests, []string{"."}},
			{"a limit error of the recovery pass includes the strict pass",
				[]printedEdit{{"return c.Doc + (c.PassBase - c.PassDoc)", "return c.Doc"}},
				"^TestRecoveryPassLimitError$", []string{"."}},
		})
	})
	t.Run("vm", func(t *testing.T) {
		runPrintedMutants(t, "internal/runtime/vm/flow.go", []printedMutant{{"a loop step counts a unit",
			[]printedEdit{{"\t\tcase bytecode.FlowStep:\n", "\t\tcase bytecode.FlowStep:\n\t\t\tp.SpendN(1)\n"}},
			tests, []string{"."}}})
	})
}
