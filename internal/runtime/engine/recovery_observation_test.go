//go:build !sxir_budget_controls_reference

package engine_test

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of what a parse with recovery enabled shows of its passes, on every backend that runs
// them: the compute report splits the units by pass, the trace events and the profile rows name
// the pass of their calls, and a limit stop names the pass that it stopped. Each check runs under
// the mutants that swap the passes (state.PassSwapped) and that report the recovery pass as strict
// (state.PassReportAllStrict), which it must catch.

// observationGrammar is a grammar whose strict pass fails on an input with a "!" and whose
// recovery pass skips it.
const observationGrammar = `rule main = item* $$
rule item = "a" end
rule end = ";" #recover(skip="!")`

// observationBackends are the backends that run the passes.
var observationBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// reportOf returns the compute report of the parse of input by p with the options opts, and its
// error.
func reportOf(p *engine.Parser, input string, opts ...engine.ParseOption) (runtime.ComputeReport, error) {
	r := runtime.ComputeReport{Units: 7, StrictUnits: 5, RecoveryUnits: 2} // the parse overwrites it
	_, err := p.Parse(input, withUnits(&r, opts)...)
	return r, err
}

// TestRecoveryPassesComputeReport checks the compute report of a parse with recovery enabled: a
// parse that runs both passes reports the units of the strict parse as StrictUnits, the rest as
// RecoveryUnits, which are not 0, and their sum as Units; a parse that runs its strict pass alone,
// with recovery enabled or not, reports all its units as StrictUnits; a parse rejected before it
// starts reports zeros.
func TestRecoveryPassesComputeReport(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource(observationGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			p := prog.OnBackend(b)
			const invalid, valid = "a;a!a;", "a;a;"
			strict, serr := reportOf(p, invalid, engine.WithoutRecovery())
			var se *value.SyntaxError
			if !errors.As(serr, &se) || isSyntaxErrors(serr) || strict.Units == 0 || strict.StrictUnits != strict.Units || strict.RecoveryUnits != 0 {
				t.Fatalf("the strict parse: %v, report %+v", serr, strict)
			}
			both, err := reportOf(p, invalid)
			if !isSyntaxErrors(err) {
				t.Fatalf("no recovery: %v", err)
			}
			if both.StrictUnits != strict.Units || both.RecoveryUnits == 0 || both.StrictUnits+both.RecoveryUnits != both.Units {
				t.Errorf("both passes: report %+v, the strict parse %d units", both, strict.Units)
			}
			for _, mut := range []int{state.PassSwapped, state.PassReportAllStrict} {
				if got, _ := reportOf(p.WithTuning(state.Tuning{PassMut: mut}), invalid); got == both {
					t.Errorf("mutant %d not caught: report %+v", mut, got)
				}
			}
			for _, c := range []struct {
				name, input string
				opts        []engine.ParseOption
			}{
				{"valid", valid, nil},
				{"recovery off", invalid, []engine.ParseOption{engine.WithoutRecovery()}},
			} {
				got, _ := reportOf(p, c.input, c.opts...)
				if got.Units == 0 || got.StrictUnits != got.Units || got.RecoveryUnits != 0 {
					t.Errorf("%s: report %+v, want all strict", c.name, got)
				}
			}
			var le *runtime.LimitError
			got, err := reportOf(p, invalid, engine.WithLimits(runtime.Limits{Input: 2}))
			if !errors.As(err, &le) || le.Kind != runtime.LimitInput || got != (runtime.ComputeReport{}) {
				t.Errorf("rejected: %v, report %+v, want zeros", err, got)
			}
		})
	}
}

// TestRecoveryPassesTracePass checks the passes that the trace events of a parse with recovery
// enabled name: the events of the strict pass, then those of the recovery pass, each starting
// with the one call of the start rule in its pass; a parse that runs its strict pass alone names
// the strict pass only.
func TestRecoveryPassesTracePass(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource(observationGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	// passesOf returns the pass of each event of the parse of input by p, and the passes of the
	// calls of the start rule.
	passesOf := func(p *engine.Parser, input string, opts ...engine.ParseOption) (events, roots []instrument.Pass) {
		p.Parse(input, append(opts, engine.WithTrace(func(e engine.TraceEvent) {
			events = append(events, e.Pass)
			if e.Kind == engine.TraceEnter && e.Depth == 1 {
				roots = append(roots, e.Pass)
			}
		}))...)
		return events, roots
	}
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			p := prog.OnBackend(b)
			strictEvents, _ := passesOf(p, "a;a!a;", engine.WithoutRecovery())
			events, roots := passesOf(p, "a;a!a;")
			// The strict pass makes the events of the strict parse.
			first := len(strictEvents)
			if len(events) <= first || !slicesAll(events[:first], instrument.PassStrict) || !slicesAll(events[first:], instrument.PassRecovery) {
				t.Errorf("events of the passes %v, the strict parse makes %d", events, first)
			}
			if len(roots) != 2 || roots[0] != instrument.PassStrict || roots[1] != instrument.PassRecovery {
				t.Errorf("calls of the start rule in the passes %v", roots)
			}
			if !slicesAll(strictEvents, instrument.PassStrict) {
				t.Errorf("recovery off: events of the passes %v", strictEvents)
			}
			if valid, _ := passesOf(p, "a;a;"); len(valid) == 0 || !slicesAll(valid, instrument.PassStrict) {
				t.Errorf("valid: events of the passes %v", valid)
			}
			if _, roots := passesOf(p.WithTuning(state.Tuning{PassMut: state.PassSwapped}), "a;a!a;"); len(roots) == 2 && roots[0] == instrument.PassStrict {
				t.Errorf("mutant swapping the passes not caught: %v", roots)
			}
		})
	}
}

// slicesAll reports whether every element of s is v.
func slicesAll[T comparable](s []T, v T) bool {
	for _, x := range s {
		if x != v {
			return false
		}
	}
	return true
}

// TestRecoveryPassesProfilePasses checks the profile of a parse with recovery enabled: the rows of
// each pass count the calls of that pass and add up to the totals, the parse is one parse with
// one call of the start rule in each pass, and a rule evaluated at a position in both passes makes
// no repeat.
func TestRecoveryPassesProfilePasses(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource(observationGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			p := prog.OnBackend(b)
			profile := func(p *engine.Parser, input string, opts ...engine.ParseOption) instrument.ProfileSnapshot {
				var prof instrument.Profile
				p.Parse(input, append(opts, engine.WithProfile(&prof))...)
				return prof.Snapshot()
			}
			strictOnly := profile(p, "a;a!a;", engine.WithoutRecovery())
			s := profile(p, "a;a!a;")
			if len(s.Passes) != 2 || s.Passes[0].Pass != instrument.PassStrict || s.Passes[1].Pass != instrument.PassRecovery {
				t.Fatalf("passes %+v", s.Passes)
			}
			sp, rp := s.Passes[0], s.Passes[1]
			if s.Parses != 1 || sp.Parses != 1 || rp.Parses != 1 {
				t.Errorf("parses: %d, strict pass %d, recovery pass %d", s.Parses, sp.Parses, rp.Parses)
			}
			if sp.Calls != strictOnly.Calls || sp.Evals != strictOnly.Evals || rp.Calls == 0 {
				t.Errorf("strict pass %d calls %d evaluations, the strict parse %d and %d; recovery pass %d calls", sp.Calls, sp.Evals, strictOnly.Calls, strictOnly.Evals, rp.Calls)
			}
			if s.Calls != sp.Calls+rp.Calls || s.Entered != sp.Entered+rp.Entered || s.Evals != sp.Evals+rp.Evals || s.Skipped != sp.Skipped+rp.Skipped {
				t.Errorf("totals %+v are not the sums of the passes", s)
			}
			rows := func(ps instrument.ProfileSnapshot) map[string]instrument.RuleProfile {
				m := map[string]instrument.RuleProfile{}
				for _, r := range ps.Rules {
					m[r.Rule] = r
				}
				return m
			}
			strictRows, recoveryRows := rows(sp.ProfileSnapshot), rows(rp.ProfileSnapshot)
			for _, r := range s.Rules {
				if r.Calls != strictRows[r.Rule].Calls+recoveryRows[r.Rule].Calls || r.Repeats != strictRows[r.Rule].Repeats+recoveryRows[r.Rule].Repeats {
					t.Errorf("rule %s: %+v, strict pass %+v, recovery pass %+v", r.Rule, r, strictRows[r.Rule], recoveryRows[r.Rule])
				}
				if r.Rule == "main" && (r.Repeats != 0 || r.MaxEvals != 1) {
					t.Errorf("the start rule, evaluated at 0 in each pass, repeats: %+v", r)
				}
			}
			valid := profile(p, "a;a;")
			if valid.Passes[0].Calls != valid.Calls || valid.Passes[1].Calls != 0 || valid.Passes[1].Parses != 0 {
				t.Errorf("valid: passes %+v", valid.Passes)
			}
			if swapped := profile(p.WithTuning(state.Tuning{PassMut: state.PassSwapped}), "a;a!a;"); swapped.Passes[0].Calls == sp.Calls {
				t.Errorf("mutant swapping the passes not caught: %+v", swapped.Passes)
			}
		})
	}
}

// TestRecoveryPassesLimitPass checks the pass that a limit stop of a parse with recovery enabled
// names: a compute limit below the units of the strict pass stops the strict pass, and one between
// them and the units of both passes stops the recovery pass, which its message says.
func TestRecoveryPassesLimitPass(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource(observationGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			p := prog.OnBackend(b)
			both, _ := reportOf(p, "a;a!a;", engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited}))
			stop := func(p *engine.Parser, limit uint64) (*runtime.LimitError, runtime.ComputeReport) {
				t.Helper()
				r, err := reportOf(p, "a;a!a;", engine.WithLimits(runtime.Limits{Compute: limit}))
				var le *runtime.LimitError
				if !errors.As(err, &le) || le.Kind != runtime.LimitCompute {
					t.Fatalf("limit %d: %v", limit, err)
				}
				return le, r
			}
			le, r := stop(p, both.StrictUnits-1)
			if le.Pass != instrument.PassStrict || strings.Contains(le.Error(), "recovery") || r.RecoveryUnits != 0 {
				t.Errorf("a stop in the strict pass: %v (pass %v), report %+v", le, le.Pass, r)
			}
			le, r = stop(p, both.Units-1)
			if le.Pass != instrument.PassRecovery || !strings.HasSuffix(le.Error(), ", in the recovery pass") || r.StrictUnits != both.StrictUnits || r.RecoveryUnits == 0 {
				t.Errorf("a stop in the recovery pass: %v (pass %v), report %+v", le, le.Pass, r)
			}
			if le, _ := stop(p.WithTuning(state.Tuning{PassMut: state.PassSwapped}), both.Units-1); le.Pass == instrument.PassRecovery {
				t.Errorf("mutant swapping the passes not caught: %v", le)
			}
		})
	}
}

// TestRecoveryPreparationStop checks that a memory stop that follows a strict pass names the recovery
// pass, the stops of the preparation of the recovery program included: under a limit under which the
// strict parse ends with its syntax error, the parse with recovery enabled can stop only after its
// strict pass.
func TestRecoveryPreparationStop(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource(observationGrammar, "main")
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Repeat("a;", 50) + "a!a;"
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			p := prog.OnBackend(b)
			parse := func(memory uint64, opts ...engine.ParseOption) error {
				_, err := p.Parse(input, append(opts, engine.WithLimits(runtime.Limits{Memory: memory}))...)
				return err
			}
			strictFails := func(memory uint64) bool {
				var se *value.SyntaxError
				return errors.As(parse(memory, engine.WithoutRecovery()), &se)
			}
			lo, hi := uint64(1), uint64(1<<30)
			for lo < hi {
				if mid := lo + (hi-lo)/2; strictFails(mid) {
					hi = mid
				} else {
					lo = mid + 1
				}
			}
			stops := 0
			for limit := lo; limit < lo+1<<16; limit += 64 {
				var le *runtime.LimitError
				if !errors.As(parse(limit), &le) || !strictFails(limit) {
					continue
				}
				stops++
				if le.Pass != instrument.PassRecovery {
					t.Fatalf("limit %d: %v names the %s pass", limit, le, le.Pass)
				}
			}
			if stops == 0 {
				t.Fatalf("no memory stop follows the strict pass under a limit from %d", lo)
			}
		})
	}
}
