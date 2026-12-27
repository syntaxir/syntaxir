//go:build !sxir_budget_controls_reference

package engine_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestStreamRecoveryObservation checks that a stream of a grammar with recovery whose input is invalid
// names the passes of its trace events, splits its compute report by pass, its strict units those of the
// stream without recovery, and names the pass that a compute limit stops.
func TestStreamRecoveryObservation(t *testing.T) {
	t.Parallel()
	prog, err := compileTestSource("rule main = item+ #stream $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+", "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range observationBackends {
		t.Run(b.String(), func(t *testing.T) {
			var passes []instrument.Pass
			var report runtime.ComputeReport
			err := prog.OnBackend(b).ParseStream(strings.NewReader("a;1;b;"), nil,
				engine.Use(runtime.WithComputeReport(&report)),
				engine.WithTrace(func(e engine.TraceEvent) { passes = append(passes, e.Pass) }))
			if !isSyntaxErrors(err) {
				t.Fatalf("no recovery: %v", err)
			}
			if got := slices.Compact(passes); !slices.Equal(got, []instrument.Pass{instrument.PassStrict, instrument.PassRecovery}) {
				t.Errorf("trace passes %v", got)
			}
			var strict runtime.ComputeReport
			err = prog.OnBackend(b).ParseStream(strings.NewReader("a;1;b;"), nil, engine.WithoutRecovery(),
				engine.Use(runtime.WithComputeReport(&strict)))
			if err == nil || isSyntaxErrors(err) {
				t.Fatalf("the strict stream: %v", err)
			}
			if report.StrictUnits != strict.Units || report.RecoveryUnits == 0 || report.StrictUnits+report.RecoveryUnits != report.Units {
				t.Fatalf("report %+v, the strict stream %d units", report, strict.Units)
			}
			for _, stop := range []struct {
				limit uint64
				pass  instrument.Pass
			}{{strict.Units - 1, instrument.PassStrict}, {report.Units - 1, instrument.PassRecovery}} {
				err := prog.OnBackend(b).ParseStream(strings.NewReader("a;1;b;"), nil,
					engine.WithLimits(runtime.Limits{Compute: stop.limit}))
				var le *runtime.LimitError
				if !errors.As(err, &le) || le.Kind != runtime.LimitCompute || le.Pass != stop.pass {
					t.Errorf("limit %d: %v, want a compute stop of the %s pass", stop.limit, err, stop.pass)
				}
			}
		})
	}
}
