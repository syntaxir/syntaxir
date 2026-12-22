package flowplan_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// lineGuardGrammar has an Operators Rule with an operand line that calls a rule before its class, an
// operand line and an operator line that begin with a literal, and a skip line. The body of num
// begins with a class: a scan site, as [0-9]+ would be, has no first set.
const lineGuardGrammar = `rule main = expr !.
rule num = [0-9] [0-9]*
rule expr = #operators {
  skip [ ]*
  operand num
  operand "(" expr ")"
  level { infix left "+" }
}
`

// guardLines gives every line of the Operators Rules of m but the skip line its body's First as its
// guard, as the Core pass operator-line-guards does, and returns the rule of the last such Operators
// Rule with its guarded lines in order.
func guardLines(t *testing.T, m *core.Module) (int, []*core.OpLine) {
	t.Helper()
	rule, lines := -1, []*core.OpLine(nil)
	for id, r := range m.Rules {
		if r == nil {
			continue
		}
		o, ok := r.Body.(*core.OperatorsRule)
		if !ok {
			continue
		}
		rule, lines = id, nil
		for _, l := range o.Lines() {
			if l != o.Skip {
				l.Guard = l.Body.Attrs().First
				if l.Guard == nil {
					t.Fatalf("line %s has no first set", core.PrintNode(m, l.Body, false))
				}
				lines = append(lines, l)
			}
		}
	}
	if rule < 0 {
		t.Fatal("the grammar has no Operators Rule")
	}
	return rule, lines
}

// TestLineGuardsLowered checks that the pass dispatch keeps the guards of the lines of an Operators
// Rule by the options as it keeps those of alternatives, and that the function of each guarded line
// tests its guard at its head, making the calls of the operand line that calls a rule under logical
// units, while the skip line and the lines of a lowering that keeps no guard test none.
func TestLineGuardsLowered(t *testing.T) {
	for _, tc := range []struct {
		name   string
		guards lowerdata.LogicalGuards
		kept   int
	}{
		{"exact", lowerdata.GuardsExact, 3},
		{"none", lowerdata.GuardsNone, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ir, rules := tableIR(t, lineGuardGrammar, check.BuildValues)
			rule, lines := guardLines(t, ir.M)
			ir.Opts.Guards = tc.guards
			ir.Opts.Guarded = flowplan.Guarded(ir.M, ir.Opts)
			ir.Opts.LineGuarded = flowplan.LineGuarded(ir.M, ir.Opts)
			if len(ir.Opts.LineGuarded) != tc.kept {
				t.Fatalf("%d lines keep their guard, want %d", len(ir.Opts.LineGuarded), tc.kept)
			}
			p := flowplan.Plan(ir, planRules(rules), nil)
			lt, err := lowerTable(flowplan.Unit(p, ir, nil), flowpass.Pipeline())
			if err != nil {
				t.Fatal(err)
			}
			text := func(k plandata.Key) string {
				t.Helper()
				i, ok := lt.Index(k)
				if !ok {
					t.Fatalf("no function of %+v", k)
				}
				f := lt.Module.Module().FuncUnit(i)
				return code.FuncStringIn(f, flow.FuncOf(f))
			}
			guards := func(s string) bool {
				return strings.Contains(s, flow.OpGuardFails+"(") || strings.Contains(s, flow.OpGuardLitFails+"(")
			}
			if s := text(plandata.Key{Use: plandata.OperatorsSkip, Rule: rule}); guards(s) {
				t.Errorf("the skip line tests a guard:\n%s", s)
			}
			for i, l := range lines {
				s := text(plandata.Key{Use: plandata.OperatorsLine, Rule: rule, Line: i})
				_, kept := ir.Opts.LineGuarded[l]
				if guards(s) != kept {
					t.Errorf("line %d: tests a guard %v, keeps it %v:\n%s", i, guards(s), kept, s)
				}
				if calls := kept && len(ir.Opts.LineGuarded[l].Calls) > 0; strings.Contains(s, flow.OpSkippedCalls) != calls {
					t.Errorf("line %d: makes skipped calls %v, want %v:\n%s", i, !calls, calls, s)
				}
			}
			if tc.kept > 0 && len(ir.Opts.LineGuarded[lines[0]].Calls) == 0 {
				t.Error("the operand line that calls num makes no call on its skip under logical units")
			}
		})
	}
}
