//go:build !sxir_budget_controls_reference

package engine_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestStreamRecoveryUnboundVariableMemory checks that a variable that is never rebound adds nothing to
// the memory count of a parse whose recovery pass resumes at a commit point, in every form
// (spec/runtime/parsing.md#memory-limit): the least memory limit at which the parse recovers is that of
// the grammar without the variable. The recovery pass inserts tokens, so it runs another program than
// the strict pass; the mutant that keeps the strict program's initial environment counts it.
func TestStreamRecoveryUnboundVariableMemory(t *testing.T) {
	t.Parallel()
	const grammar = `@start
rule main = xs:item* #stream $$` + streamItems
	with, err := compileTestSource("var v string\n"+grammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	without, err := compileTestSource(grammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	// The recovery pass needs more memory than the strict pass, as it holds the longer rest.
	input := strings.Repeat("ax", 100) + "b" + strings.Repeat("a;", 3000)
	for _, b := range streamBackends {
		for _, e := range streamForms {
			least := func(p *engine.Parser, mut int) uint64 {
				q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
				return leastMemory(func(limit uint64) error {
					return e.run(q, input, engine.WithMissingTokens(8), engine.WithLimits(runtime.Limits{Memory: limit}))
				})
			}
			got, want := least(with, 0), least(without, 0)
			if got != want {
				t.Errorf("%v %s: least memory %d with a variable that is never rebound, %d without it", b, e.name, got, want)
			}
			if mut := least(with, state.PassForeignInitEnv); mut <= got {
				t.Errorf("%v %s: the mutant that counts the initial environment is not caught: least memory %d, want more than %d", b, e.name, mut, got)
			}
		}
	}
}
