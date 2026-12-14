package conform

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

func (m modelImpl) Summary(index int64) any { return ref.SummaryRef{Index: index} }

// failMutant breaks one operation of the failure summaries of the model.
type failMutant struct {
	modelImpl
	op   string
	edit func(res []any) []any
}

func (m *failMutant) Call(o *code.Op, args []any) []any {
	res := m.Model.Call(o, args)
	if o.Name == m.op {
		return m.edit(res)
	}
	return res
}

// failSuite is a suite of the failure summaries over the model, broken by mu if it is not nil.
func failSuite(mu *failMutant) Suite {
	return Suite{Name: "model", Ops: FailOps, New: func(c ref.Config) Impl {
		if mu == nil {
			return modelImpl{ref.New(c)}
		}
		b := *mu
		b.modelImpl = modelImpl{ref.New(c)}
		return &b
	}}
}

func TestFailCasesVerify(t *testing.T) {
	if err := code.Verify(FailCases()[0].Module); err != nil {
		t.Fatal(err)
	}
}

// TestModelPassesFailCases checks the cases of the failure summaries against the contract as the model
// states it.
func TestModelPassesFailCases(t *testing.T) {
	for _, c := range FailCases() {
		if skipped, err := Run(failSuite(nil), c); err != nil || skipped {
			t.Errorf("%s: skipped %v, %v", c.Func.Name, skipped, err)
		}
	}
}

// TestFailCasesCatchMutants checks that the cases tell each operation of the failure summaries from a
// version that answers wrongly.
func TestFailCasesCatchMutants(t *testing.T) {
	mutants := map[string]func(res []any) []any{
		"fail.steps":    func(res []any) []any { return []any{res[0].(int64) - 1} },
		"fail.kind":     func(res []any) []any { return []any{(res[0].(int64) + 1) % 3} },
		"fail.exp":      func(res []any) []any { return []any{ref.ExpID{ID: res[0].(ref.ExpID).ID + 1}} },
		"fail.rule":     func(res []any) []any { return []any{ref.RuleRef{Index: (res[0].(ref.RuleRef).Index + 1) % 3}} },
		"fail.body":     func(res []any) []any { return []any{ref.SummaryRef{Index: (res[0].(ref.SummaryRef).Index + 1) % 3}} },
		"fail.slots":    func(res []any) []any { return []any{res[0].(int64) + 1} },
		"fail.fresh":    func(res []any) []any { return []any{!res[0].(bool)} },
		"fail.examined": func(res []any) []any { return []any{res[0].(int64) + 1} },
		"rule.rec":      func(res []any) []any { return []any{!res[0].(bool)} },
	}
	for op, edit := range mutants {
		failed := false
		for _, c := range FailCases() {
			if _, err := Run(failSuite(&failMutant{op: op, edit: edit}), c); err != nil {
				failed = true
			}
		}
		if !failed {
			t.Errorf("no case tells a broken %s", op)
		}
	}
}
