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

// TestStreamRecoverySharedKey checks that a recovery pass that resumes at a commit point where no
// variable was rebound still looks up the calls of a rule that reads a variable with the key that all
// calls in the initial environment share (Parser.memoEnv): the mutant that keeps the strict program's
// initial environment allocates a key for each call, and returns the same.
func TestStreamRecoverySharedKey(t *testing.T) {
	const calls = 4000
	p, err := compileTestSource(`var v string
@start
rule main = xs:item* #stream $$
rule item = k "!" / k "?" / k ";" / "b" ";" #missing
rule k = l l* {v == ""}
rule l = [ac-z]`, "main")
	if err != nil {
		t.Fatal(err)
	}
	input := "a;b" + strings.Repeat("a;", calls)
	for _, b := range streamBackends {
		var outcome [2]string
		allocs := func(i, mut int) float64 {
			q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
			return testing.AllocsPerRun(3, func() {
				err := q.Recognize(input, engine.WithMissingTokens(8))
				if !isSyntaxErrors(err) {
					t.Fatalf("%v: %v", b, err)
				}
				outcome[i] = err.Error()
			})
		}
		shared, own := allocs(0, 0), allocs(1, state.PassForeignInitEnv)
		if outcome[0] != outcome[1] {
			t.Errorf("%v: error %q, with the strict program's environment %q", b, outcome[0], outcome[1])
		}
		if own < shared+calls {
			t.Errorf("%v: %.0f allocations, %.0f with a key for each of at least %d calls", b, shared, own, calls)
		}
	}
}
