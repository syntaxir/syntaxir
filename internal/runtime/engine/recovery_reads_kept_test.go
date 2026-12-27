//go:build !sxir_budget_controls_reference

package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestRecoveryReadsKeptRules checks that the rules whose strict entries a recovery pass reads
// (strictReads) are among those whose entries the strict pass of a reader parse keeps for it
// (state.Parser.KeepForReread): the rules that are adoptable in the pass, by whether the
// parse inserts (keptRules). The rule item reaches a #missing literal and no #recover, so it is kept and read
// only when the parse does not insert, and name, which reaches neither, always is. The check runs
// on every program that a recovery pass runs: on each backend, in a parse and a recognition, with
// and without a budget control, for which the closure backend runs its metered program.
func TestRecoveryReadsKeptRules(t *testing.T) {
	t.Parallel()
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, recognize := range []bool{false, true} {
			for _, controlled := range []bool{false, true} {
				for _, missing := range []int{0, 8} {
					prog := mustCompile(t, `rule main = (item "." / item "!" / name "?" / name ",")* tail $$
rule tail = "x" #recover(skip=[^;]* ";")
rule item = letter ";" #missing
rule name = letter [0-9]
rule letter = [a-z]`)
					o := ParseOptions{Backend: b, Recognize: recognize, MissingTokens: missing}
					var c *state.BudgetControl
					if controlled {
						o.ComputeReport = new(runtime.ComputeReport)
						c = state.NewReportControl(o.Limits)
					}
					f := optionsFamily(o)
					strict, _, _, err := prog.admitFirst("main", o, prog.planPasses("main", o), f, false, textSource("a1"))
					if err != nil {
						t.Fatal(err)
					}
					active, err := prog.recoveryProgram("main", o, f, c)
					if err != nil {
						t.Fatal(err)
					}
					reads, err := active.strictReads(strict, b, f, c, state.StrictUsesOf(0))
					if err != nil {
						t.Fatal(err)
					}
					rules, err := strict.ruleSet(b, f, c)
					if err != nil {
						t.Fatal(err)
					}
					kept := prog.keptRules(o)
					found := map[string]bool{}
					for _, r := range rules {
						if r == nil || reads == nil || !reads(int32(r.ID)) {
							continue
						}
						found[r.Name] = true
						if !kept(r) {
							t.Errorf("%v, recognize %v, controlled %v, %d missing tokens: the recovery pass reads the entries of %s, which the strict pass does not keep", b, recognize, controlled, missing, r.Name)
						}
					}
					if !found["name"] || found["item"] != (missing == 0) {
						t.Errorf("%v, recognize %v, controlled %v, %d missing tokens: the recovery pass reads the entries of the rules %v", b, recognize, controlled, missing, found)
					}
				}
			}
		}
	}
}
