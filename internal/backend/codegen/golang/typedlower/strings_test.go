package typedlower

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	flowops "syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// TestHoldsOffsets checks Representation Selection rule 2 per function: a function holds the offsets of string nodes
// unless the values have no ranges, it has a commit site, or it calls a rule whose call a commit site lies below.
func TestHoldsOffsets(t *testing.T) {
	site := &core.Repeat{}
	committed := &core.Call{Rule: 3}
	commits := &corepass.Commits{Sites: map[core.Node]corepass.CommitSite{site: {}}, Calls: map[*core.Call]corepass.CommitCall{committed: {}}}
	fn := func(calls ...code.Expr) *code.Func {
		b := &code.Block{}
		for _, c := range calls {
			b.Stmts = append(b.Stmts, &code.Set{Dst: []code.Place{{Name: "x"}}, Values: []code.Expr{c}})
		}
		return &code.Func{Body: b}
	}
	call := func(rule int) code.Expr { return code.CI(prim.OpCallRule, prim.RuleCall{Rule: rule}) }
	for _, c := range []struct {
		name     string
		commits  *corepass.Commits
		spanless bool
		f        *code.Func
		want     bool
	}{
		{"no commit sites", nil, false, fn(call(3)), true},
		{"no ranges", nil, true, fn(), false},
		{"a call of a rule that commits nothing", commits, false, fn(call(2)), true},
		{"a call of a rule that commits", commits, false, fn(call(2), call(3)), false},
		{"a commit site", commits, false, fn(code.C(flowops.OpCommit, code.L("g"))), false},
		{"a commit site of the runtime", commits, false, fn(code.C(prim.OpCommit)), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			ir := &plandata.TableIR{}
			ir.Opts.Commits = c.commits
			l := &lowering{t: &plandata.Table[code.Exec]{IR: ir}, spanless: c.spanless}
			if got := l.holdsOffsets(c.f); got != c.want {
				t.Errorf("holdsOffsets = %v, want %v", got, c.want)
			}
		})
	}
}
