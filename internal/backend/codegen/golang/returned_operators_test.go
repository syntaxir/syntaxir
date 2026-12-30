package golang_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestReturnedOperatorsCondition is the negative control of the condition under which the levels of an
// Operators Rule return their outcomes (design record 087, Returned Outcomes): in a rule whose operand can
// match without input, an iteration that follows an operand can begin where an earlier one settled the outcome,
// so the form evaluates again what the carry gives. Parsers whose rules all take the form must differ from the
// engine, and those that the condition judges must agree. The control covers rules whose operand can be empty,
// with an infix operator that can and with one that binds a variable; for a rule that only an infix operator or
// an insertion (#missing) makes nullable, TestReturnedOperatorsRules checks the refusal alone. The controls
// compare values, errors and units, not limits, traces or Documents. The test replaces the condition, so it does
// not run beside another test.
func TestReturnedOperatorsCondition(t *testing.T) {
	codegentest.NeedsBudgetControls(t)
	opts := common.GenOptions{Opt: map[string]int{golang.ReturnedOperators: 1, golang.OperatorLineState: 0, flowplan.PassRuleEnds: 0}}
	cases := []codegentest.Case{
		{Name: "an operand and an infix operator that can be empty", Src: `rule main = e [ab!+\-]* $$
rule e = #operators {
    operand "a"?
    level { infix right "+"? }
    level { prefix "-" }
    level { postfix "!" ("ab")* "?" }
}`, Inputs: []string{"", "a", "-a", "-a!abab", "a+a", "a+-a!abab", "--a!ab", "+", "-+a"}},
		{Name: "an empty infix operator that binds a variable", Src: `package v
var y int = 0
@start
rule main = e [ab!\-]* $$
rule e = #operators {
    operand "a"?
    level { infix right {y := 2} }
    level { prefix "-" }
    level { postfix "!" ("ab")* "?" }
}`, Inputs: []string{"", "a", "-a", "-a!abab", "--a!abab", "-a!abab?"}},
	}
	if m := codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, opts, nil); len(m) > 0 {
		t.Fatalf("parsers of the condition differ from the engine: %s", m[0])
	}
	refused := 0
	defer golang.ReturnAllOutcomes(func() { refused++ })()
	m := codegentest.GeneratedParsersUnitsMismatches(t, "go", cases, opts, nil)
	if refused == 0 {
		t.Error("the condition refuses no rule")
	}
	if len(m) == 0 {
		t.Error("parsers in which rules with operands that can be empty return their outcomes agree with the engine")
	}
}
