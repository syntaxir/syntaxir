//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// takeUnits returns the units of a parse of text on each engine, which must be the same, and the number of
// run sites that turned hot in it.
func takeUnits(t *testing.T, prog *Program, text string, tune state.Tuning) (units uint64, hot int64) {
	t.Helper()
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		stats := new(state.HotStats)
		tune.Stats = stats
		var used uint64
		if _, err := prog.ParseWith("main", text, ParseOptions{Backend: b, Tune: tune, ComputeReport: &used}); err != nil {
			t.Fatalf("%v: %v", b, err)
		}
		if b == Closure {
			units, hot = used, stats.RunHotTurns.Load()
		} else if used != units {
			t.Errorf("%v counts %d units on %.20q, the closure backend %d", b, used, text, units)
		}
	}
	return units, hot
}

// TestTakesCountTheirSteps checks that the units of a parse grow with its steps where nested sites without a
// key are walked from every position: a repetition around them, which is no site, makes two takes for each
// "abcd" left, from each "ab" and each "cd", so m of them make more than 2*m*m steps, each of which advances
// by a take alone. The totals are pinned. Without a unit for a take they would be linear in the input (5950
// for m = 250).
func TestTakesCountTheirSteps(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, codegentest.NestedTakesGrammar)
	for _, c := range []struct {
		m     int
		units uint64
	}{{250, 169816}, {500, 588566}, {1000, 2176066}} {
		text := strings.Repeat("ab", 40) + strings.Repeat("cd", 40) + strings.Repeat("abcd", c.m) + ";"
		units, hot := takeUnits(t, prog, text, state.Tuning{})
		if hot == 0 {
			t.Errorf("m = %d: no site turns hot", c.m)
		}
		if steps := uint64(2 * c.m * c.m); units < steps {
			t.Errorf("m = %d: %d units for more than %d steps", c.m, units, steps)
		}
		if units != c.units {
			t.Errorf("m = %d: %d units, want %d", c.m, units, c.units)
		}
	}
}

// TestTakeUnits pins the units of parses whose walks take records, which the events of the grammars give. The
// rule r walks its site at each of the n characters of the text and at its end, and fails after the walk;
// then one character is taken apart. So the parse counts 1 for the call of main, n+1 for the calls of r, n
// for the characters taken apart, and 2 for each iteration that a walk evaluates, a character and a call
// of X. At a hot span of one, the first two walks of a run site are ordinary and the second turns it hot, the
// third marks its positions and the fourth records them: they evaluate n, n-1, n-2 and n-3 iterations. Each
// later walk takes the record where it starts. That counts 1 at a site without a key, except for the walk at
// the end, whose record holds only the iteration that ended the others, whether it failed or matched the
// empty string. At a site with a key of one unit, each walk counts the key from the third on, whatever its
// record holds. The walks of a skip run mark and record from the first two on, which evaluate n and n-1
// iterations, and the recovery counts 1 for each error.
func TestTakeUnits(t *testing.T) {
	t.Parallel()
	const walks = "@start\nrule main = (-r \"!\" / [a])* $$\nrule X = \"\"\n"
	for _, c := range []struct {
		name, src string
		units     func(n int) int
		hot       int64
	}{
		{"no key", walks + `rule r = ("a" X)*`, func(n int) int { return 1 + n + 1 + n + 2*(4*n-6) + n - 4 }, 1},
		{"no key, empty last iteration", walks + `rule r = (("a" X)?)*`, func(n int) int { return 1 + n + 1 + n + 2*(4*n-6) + n - 4 }, 1},
		{"key", "var v int = 1\n" + walks + `rule r = ({ v > 0 } "a" X)*`, func(n int) int { return 1 + n + 1 + n + 2*(4*n-6) + n - 1 }, 1},
		{"key, empty last iteration", "var v int = 1\n" + walks + `rule r = ({ v > 0 } ("a" X)?)*`, func(n int) int { return 1 + n + 1 + n + 2*(4*n-6) + n - 1 }, 1},
		{"skip run", walks + `rule r = ("b" #recover(skip=([a] X)*)) "c"`, func(n int) int { return 1 + n + 1 + n + n + 2*(2*n-1) + n - 2 }, 0},
	} {
		prog := mustCompile(t, c.src)
		for _, n := range []int{8, 9, 20, 100} {
			units, hot := takeUnits(t, prog, strings.Repeat("a", n), state.Tuning{RunHot: 1})
			if hot != c.hot {
				t.Errorf("%s: %d sites turn hot, want %d", c.name, hot, c.hot)
			}
			if want := uint64(c.units(n)); units != want {
				t.Errorf("%s: %d characters count %d units, want %d", c.name, n, units, want)
			}
		}
	}
}

// TestRunSitesTurnHotAt64PositionUnits checks where the site of a walk turns hot
// (spec/runtime/parsing.md#run-sites), without a key and with one: on runs of characters of one to four bytes and
// of invalid bytes, in code points, a walk turns it hot that walks 64 characters again, however many bytes
// they have.
func TestRunSitesTurnHotAt64PositionUnits(t *testing.T) {
	t.Parallel()
	for _, key := range []struct{ decl, set, test string }{{}, {"var v string\n", `{ v := "é" } `, `{ v != "" } `}} {
		prog := mustCompile(t, key.decl+"@start\nrule main = "+key.set+"(-r \"!\" / x)* $$\nrule r = ("+key.test+"x)*\nrule x = [^!]\n")
		for _, char := range []string{"a", "é", "日", "😀", "\xff"} {
			for n, want := range map[int]int64{17: 0, 33: 0, 63: 0, 64: 0, 65: 1, 66: 1} {
				if _, hot := takeUnits(t, prog, strings.Repeat(char, n), state.Tuning{}); hot != want {
					t.Errorf("key %q: %d of %q: %d sites turn hot, want %d", key.test, n, char, hot, want)
				}
			}
		}
	}
}
