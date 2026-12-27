package document_test

import (
	"errors"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestDocumentRecoveryObservation checks that a parse of a Document with recovery enabled names the
// pass of its trace events and of a compute stop and splits its compute report by pass, on every
// backend, and that the mutant that swaps the passes is caught by each.
func TestDocumentRecoveryObservation(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 20)
	broken := valid[:30] + "1" + valid[31:]
	for _, b := range docBackends {
		for _, mut := range []int{0, state.PassSwapped} {
			opts := docRecovering(b, state.Tuning{PassMut: mut})
			strictPass, recoveryPass := instrument.PassStrict, instrument.PassRecovery
			if mut == state.PassSwapped {
				strictPass, recoveryPass = recoveryPass, strictPass
			}
			parse := func(text string, limit uint64, trace func(instrument.TraceEvent)) (runtime.ComputeReport, error) {
				d, err := prog.NewDocumentWith("main", text, opts)
				if err != nil {
					t.Fatal(err)
				}
				var report runtime.ComputeReport
				o := opts
				Apply(&o, runtime.WithComputeReport(&report), runtime.WithTrace(trace), runtime.WithLimits(runtime.Limits{Compute: limit}))
				_, err = d.ParseWith(o)
				return report, err
			}
			var passes []instrument.Pass
			report, err := parse(broken, runtime.Unlimited, func(e instrument.TraceEvent) {
				if len(passes) == 0 || passes[len(passes)-1] != e.Pass {
					passes = append(passes, e.Pass)
				}
			})
			if !isRecovered(err) {
				t.Fatalf("%s: %v", b, err)
			}
			if len(passes) != 2 || passes[0] != strictPass || passes[1] != recoveryPass {
				t.Errorf("%s mutant %d: trace passes %v", b, mut, passes)
			}
			first, second := report.StrictUnits, report.RecoveryUnits
			if mut == state.PassSwapped {
				first, second = second, first
			}
			if first == 0 || second == 0 || first+second != report.Units {
				t.Fatalf("%s mutant %d: report %+v", b, mut, report)
			}
			for _, stop := range []struct {
				limit uint64
				pass  instrument.Pass
			}{{1, strictPass}, {first + 1, recoveryPass}} {
				var le *runtime.LimitError
				if _, err := parse(broken, stop.limit, nil); !errors.As(err, &le) || le.Kind != runtime.LimitCompute || le.Pass != stop.pass {
					t.Errorf("%s mutant %d limit %d: got %v, want a compute stop in the %s pass", b, mut, stop.limit, err, stop.pass)
				}
			}
			if mut == 0 {
				if report, err := parse(valid, runtime.Unlimited, nil); err != nil || report.Units == 0 || report.StrictUnits != report.Units || report.RecoveryUnits != 0 {
					t.Errorf("%s: valid text: %+v, %v", b, report, err)
				}
			}
		}
	}
}
