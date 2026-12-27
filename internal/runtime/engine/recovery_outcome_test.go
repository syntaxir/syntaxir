package engine

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestRecoveryPassOutcome checks the outcome rules of a recovery pass (passes.outcome) on the errors
// themselves: the strict error leads a recovered result and only the first later recovered error
// equal to it is left out, so that a second one stays, where equal is the same position and reported
// content (the @error messages, whatever expected items they hide, or else the expected items); a
// failure or a stop at the missing-token limit gives the strict error;
// any other stop is returned as it is. Its mutants are caught.
func TestRecoveryPassOutcome(t *testing.T) {
	strict := &value.SyntaxError{Pos: 3, Expected: []string{`"a"`}}
	same := &value.SyntaxError{Pos: 3, Expected: []string{`"a"`}}
	again := &value.SyntaxError{Pos: 3, Expected: []string{`"a"`}}
	other := &value.SyntaxError{Pos: 3, Expected: []string{`"b"`}}
	labeled := &value.SyntaxError{Pos: 3, Expected: []string{`"a"`}, Messages: []string{"m"}}
	relabeled := &value.SyntaxError{Pos: 3, Expected: []string{`"b"`}, Messages: []string{"m"}}
	moved := &value.SyntaxError{Pos: 4, Expected: []string{`"a"`}}
	ended := &state.Parser{}
	aborted := &state.Parser{Aborted: true}
	limit := &state.MissingLimitStop{Limit: 1}
	compute := &runtime.LimitError{Kind: runtime.LimitCompute}
	cases := []struct {
		name  string
		p     *state.Parser
		err   error
		want  []*value.SyntaxError // the errors of a recovered result
		wantE error                // the error of any other outcome
		value bool
		first *value.SyntaxError // the strict error, strict when nil
	}{
		{"no recovered error", ended, nil, []*value.SyntaxError{strict}, nil, true, nil},
		{"other errors", ended, value.SyntaxErrors{other}, []*value.SyntaxError{strict, other}, nil, true, nil},
		{"first equal dropped", ended, value.SyntaxErrors{other, same, again}, []*value.SyntaxError{strict, other, again}, nil, true, nil},
		{"same message, other hidden items", ended, value.SyntaxErrors{other, relabeled}, []*value.SyntaxError{labeled, other}, nil, true, labeled},
		{"elsewhere", ended, value.SyntaxErrors{moved}, []*value.SyntaxError{strict, moved}, nil, true, nil},
		{"message only on one", ended, value.SyntaxErrors{labeled}, []*value.SyntaxError{strict, labeled}, nil, true, nil},
		{"failure", ended, other, nil, strict, false, nil},
		{"missing-token limit", aborted, limit, nil, strict, false, nil},
		{"compute limit", aborted, compute, nil, compute, false, nil},
	}
	check := func(mut int) (diffs int) {
		ps := passes{strict: true, recovers: true, mut: mut}
		for _, c := range cases {
			first := c.first
			if first == nil {
				first = strict
			}
			err, ok := ps.outcome(c.p, first, c.err)
			good := ok == c.value
			if c.want != nil {
				l, isList := err.(value.SyntaxErrors)
				good = good && isList && slices.Equal(l, value.SyntaxErrors(c.want))
			} else {
				good = good && err == c.wantE
			}
			if !good {
				diffs++
				if mut == 0 {
					t.Errorf("%s: got %v (value %t)", c.name, err, ok)
				}
			}
		}
		return diffs
	}
	check(0)
	for _, mut := range []int{state.PassRecoveryError, state.PassRecoveryLimitError, state.PassRecoveryNoStrictDiagnostic, state.PassRecoveryDuplicateStrict, state.PassRecoveryDropAllEqual} {
		if check(mut) == 0 {
			t.Errorf("mutant %d not caught", mut)
		}
	}
}
