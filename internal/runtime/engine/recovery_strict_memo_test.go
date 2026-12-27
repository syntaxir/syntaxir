//go:build !sxir_budget_controls_reference

package engine_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// strictMemoGrammar calls r from two places, p and the skip of e. Its strict pass makes the
// skip inert, which leaves the call of r in p the only one that it evaluates; strictMemoBottom is
// the grammar with that skip replaced by _|_, in which r is called from one place.
const (
	strictMemoRules = `rule main = (p / "q")* e $$
rule p = q r "!"
rule q = "q" q / ""
rule r = z "?"
rule z = zz*
rule zz = "z" @error("zed")
`
	strictMemoGrammar = strictMemoRules + `rule e = "." #recover(skip=r "y")`
	strictMemoBottom  = strictMemoRules + `rule e = "." #recover(skip=_|_)`
)

// TestStrictPassMemoizesRecoveryRules checks that the strict program memoizes every rule that the
// program with recovery memoizes, deciding by the call sites of the grammar, skips included, and
// not by those of the grammar with every skip replaced by _|_. On q^m z^m each of the m iterations
// of the repetition of main calls r at position m, which the memo answers after its first
// evaluation, so the strict pass stays linear in m. The program compiled from the grammar with
// _|_ for the skip, whose memoization is that of the grammar of the strict pass alone, evaluates r
// at every call, and its units grow with m^2.
func TestStrictPassMemoizesRecoveryRules(t *testing.T) {
	t.Parallel()
	units := func(src string, m int) uint64 {
		t.Helper()
		p, err := compileTestSource(src, "main")
		if err != nil {
			t.Fatal(err)
		}
		var u runtime.ComputeReport
		in := strings.Repeat("q", m) + strings.Repeat("z", m)
		if _, err := p.OnBackend(engine.Closure).Parse(in, engine.WithoutRecovery(), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}), engine.Use(runtime.WithComputeReport(&u))); err == nil {
			t.Fatalf("%d: the strict pass accepted q^m z^m", m)
		}
		return u.Units
	}
	const m = 400
	small, large := units(strictMemoGrammar, m), units(strictMemoGrammar, 4*m)
	if large > 5*small {
		t.Errorf("strict pass: %d units for m = %d and %d for 4m, not linear", small, m, large)
	}
	if small, large := units(strictMemoBottom, m), units(strictMemoBottom, 4*m); large < 10*small || small < 2*m*m {
		t.Errorf("memoization of the grammar with _|_ for the skip: %d units for m = %d and %d for 4m, want quadratic", small, m, large)
	}
}
