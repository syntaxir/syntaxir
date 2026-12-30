package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestMemoLookaheadStateEvaluations checks that calls that alternate between lookahead states
// evaluate a rule at most three times per variant, whether or not its result has recovered errors:
// an entry computed outside a lookahead answers the calls in both states ("Evaluations of Rules" in
// spec/runtime/parsing.md).
//
// The input of each case is invalid only where a has a #recover, whose body fails on it. Then the
// strict pass fails and the recovery pass runs: a reaches a fallible #recover, so it is pass-dependent
// and the recovery pass evaluates it again instead of reading the strict memo ("Recovery Passes" in
// spec/runtime/parsing.md). Each pass evaluates it as the case says, so a twice as often in all;
// s and a are the pass-dependent rules, and b is pass-independent. The other cases are valid and
// run one pass.
func TestMemoLookaheadStateEvaluations(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.MemoLookaheadCases() {
		prog := mustCompile(t, c.Src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for _, lim := range []runtime.Limits{{}, {Compute: 1 << 40}} {
				if lim.Compute != 0 && !state.BudgetControlsEnabled {
					// The reference build has no budget controls: it rejects a parse with a limit
					// (ErrNoControls) before the parse starts.
					continue
				}
				for _, recognize := range []bool{false, true} {
					var pr instrument.Profile
					// The parses with recovered errors end with a syntax error.
					_, _ = prog.ParseWith("s", c.Input, ParseOptions{Backend: b, Limits: lim, Recognize: recognize, Profiles: []*instrument.Profile{&pr}})
					evals := -1
					for _, r := range pr.Snapshot().Rules {
						if r.Rule == "a" {
							evals = r.Evals
						}
					}
					want := c.Evals
					if recognize {
						want = c.Recognized
					}
					if strings.Contains(c.Src, "#recover") {
						want *= 2
					}
					if evals != want {
						t.Errorf("%s %v limits %v recognize %v: a evaluated %d times, want %d", c.Name, b, lim.Compute != 0, recognize, evals, want)
					}
				}
			}
		}
	}
}
