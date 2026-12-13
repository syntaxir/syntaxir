//go:build !sxir_budget_controls_reference

package checked

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestGuardsLeaveTheNestingCounted checks that a first-character guard that skips an alternative
// leaves the memory count as the evaluation of the alternative leaves it: the skipped call of p would
// nest a level below the deepest s, and the count of the call stack takes that level whether the
// guard skips the call or the parse evaluates it, so a parse counts the same with the guards and
// without, on every engine backend, for the guard of a literal and of a class.
func TestGuardsLeaveTheNestingCounted(t *testing.T) {
	t.Parallel()
	for _, first := range []string{`"["`, `[ab]`} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			guardsLeaveTheNestingCounted(t, "@start\nrule main = s $$\nrule s = \"(\" s \")\" / p / \"x\"\nrule p = "+first+" s \"]\"\n")
		})
	}
}

func guardsLeaveTheNestingCounted(t *testing.T, src string) {
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	off, err := pass.Settings{}.Without(corepass.PassGuards, corepass.PassTriviaGuards)
	if err != nil {
		t.Fatal(err)
	}
	program := func(s pass.Settings) *engine.Program {
		src, err := Check(g, Options{Settings: s}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return engine.New(src)
	}
	guarded, unguarded := program(pass.Settings{}), program(off)
	const nesting = 50
	in := strings.Repeat("(", nesting) + "x" + strings.Repeat(")", nesting)
	count := func(prog *engine.Program, b engine.Backend) uint64 {
		parse := func(mem uint64) error {
			_, err := prog.ParseWith("main", in, engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}})
			return err
		}
		if err := parse(runtime.Unlimited - 1); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		lo, hi := uint64(0), uint64(1)<<40
		for hi-lo > 1 {
			if mid := lo + (hi-lo)/2; parse(mid) == nil {
				hi = mid
			} else {
				lo = mid
			}
		}
		return hi
	}
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		if a, u := count(guarded, b), count(unguarded, b); a != u {
			t.Errorf("%s: the parse counts %d with the guards and %d without", b, a, u)
		}
	}
}
