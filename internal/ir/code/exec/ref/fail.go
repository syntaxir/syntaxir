package ref

import (
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// SummarySpec is a failure summary of a case (Config.Summaries, design record 095): the steps that the
// evaluation of an alternative, a line or a call makes where the next character cannot begin it.
// Examined is how far past the position the first terminals of the summary examine the input, which
// fail.examined adds to the position: the model has no input, so a case states what a target computes
// from the input at the position.
type SummarySpec struct {
	Steps    []SummaryStep
	Examined int64
}

// SummaryStep is a step of a SummarySpec. Kind is exec.FailExp, exec.FailFrame or exec.FailCall. An
// expectation step records the conformance identifier Exp; a frame step takes a frame of Slots slots,
// a frame of its own if Fresh although it has none; a call step calls the rule of the index Rule in
// RuleVars, whose body fails with the summary of the index Body in Config.Summaries.
type SummaryStep struct {
	Kind            int64
	Exp, Rule, Body int64
	Slots           int64
	Fresh           bool
}

// SummaryRef is the model's handle of the summary of the index in Config.Summaries.
type SummaryRef struct{ Index int64 }

// step returns step i of the summary of the arguments, and whether the summary has it.
func (m *Model) step(args []any) (SummaryStep, bool) {
	s := m.cfg.Summaries[args[0].(SummaryRef).Index]
	i := args[1].(int64)
	if i < 0 || i >= int64(len(s.Steps)) {
		return SummaryStep{}, false
	}
	return s.Steps[i], true
}

// allowsFail reports whether a call of an operation of the failure summaries meets its precondition:
// the step is one of the summary, of the kind the operation reads.
func (m *Model) allowsFail(o *code.Op, args []any) (allowed, ok bool) {
	kind := map[string]int64{"fail.kind": -1, "fail.exp": exec.FailExp, "fail.rule": exec.FailCall, "fail.body": exec.FailCall,
		"fail.slots": exec.FailFrame, "fail.fresh": exec.FailFrame}
	k, isStep := kind[o.Name]
	if !isStep {
		return false, false
	}
	s, in := m.step(args)
	return in && (k < 0 || s.Kind == k), true
}

// callFail runs an operation of the failure summaries or rule.rec, and reports false for any other.
func (m *Model) callFail(o *code.Op, args []any) ([]any, bool) {
	switch o.Name {
	case "rule.rec":
		return []any{m.spec(args[0].(RuleRef).Index).Rec}, true
	case "fail.steps":
		return []any{int64(len(m.cfg.Summaries[args[0].(SummaryRef).Index].Steps))}, true
	case "fail.examined":
		return []any{m.regs["pos"].(int64) + m.cfg.Summaries[args[0].(SummaryRef).Index].Examined}, true
	}
	switch o.Name {
	case "fail.kind", "fail.exp", "fail.rule", "fail.body", "fail.slots", "fail.fresh":
	default:
		return nil, false
	}
	s, in := m.step(args)
	if !in {
		panic("ref: " + o.Name + " of a step outside the summary")
	}
	switch o.Name {
	case "fail.kind":
		return []any{s.Kind}, true
	case "fail.exp":
		return []any{ExpID{ID: s.Exp}}, true
	case "fail.rule":
		return []any{RuleRef{Index: s.Rule}}, true
	case "fail.body":
		return []any{SummaryRef{Index: s.Body}}, true
	case "fail.slots":
		return []any{s.Slots}, true
	case "fail.fresh":
		return []any{s.Fresh}, true
	}
	return nil, false
}
