//go:build !sxir_budget_controls_reference

package engine

import (
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

func TestBudgetLazyClosureSavedFlagsAndOptions(t *testing.T) {
	t.Parallel()
	original := mustCompile(t, `rule main = first:item rest:(-"," value:item)* $$ => concat(list($first), map($rest, (e) => e.$value))
rule item = [a-z]+`)
	flags := make([]checkpkg.RuleFlags, len(original.Static().RuleList))
	for i, r := range original.Static().RuleList {
		flags[i] = checkpkg.RuleFlags{Memo: r.Memo, Leader: r.Leader, Positional: r.Positional, Twin: r.TwinOK}
	}
	for _, savedFlags := range [][]checkpkg.RuleFlags{nil, flags} {
		for _, noProjections := range []bool{false, true} {
			p, err := build(original.Static().Grammar, checkpkg.Options{NoProjections: noProjections}, savedFlags)
			if err != nil {
				t.Fatal(err)
			}
			for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
				o := ParseOptions{Unit: unit}
				plain, plainErr := p.ParseWith("main", "abc,def", o)
				o.Limits = runtime.Limits{Compute: 1000000}
				active, activeErr := p.ParseWith("main", "abc,def", o)
				if codegentest.ResultJSON(plain, plainErr) != codegentest.ResultJSON(active, activeErr) || activeErr != nil {
					t.Fatalf("options changed output: %v", activeErr)
				}
				o.Recognize = true
				if n, err := p.ParseWith("main", "abc,def", o); n.IsValid() || err != nil {
					t.Fatalf("recognition options: %v", err)
				}
			}
			if p.budgetProgram == nil || p.budgetProgram.Static().NoProjections != noProjections {
				t.Fatal("projection policy changed")
			}
		}
	}
}
