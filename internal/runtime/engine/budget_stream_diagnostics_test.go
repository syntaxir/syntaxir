//go:build !sxir_budget_controls_reference

package engine_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamUnitsIgnoreDiagnosticOptions checks that the compute units of a stream do not depend on
// its diagnostic options: on every backend, a stream counts the same units with no diagnostic option,
// a zero and a small diagnostic limit and a diagnostic callback, as each backend does, on grammars
// whose start rule is memoized and recovers errors (codegentest.StreamTopEntriesCases).
func TestStreamUnitsIgnoreDiagnosticOptions(t *testing.T) {
	diagnostics := map[string][]engine.ParseOption{
		"none":     nil,
		"limit 0":  {engine.WithDiagnosticLimit(0)},
		"limit 1":  {engine.WithDiagnosticLimit(1)},
		"callback": {engine.WithDiagnosticCallback(func(*value.SyntaxError) error { return nil })},
	}
	for _, c := range codegentest.StreamTopEntriesCases() {
		p, err := compileTestSource(c.Src, "main")
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, in := range c.Inputs {
			want, wantFrom := uint64(0), ""
			for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				for name, extra := range diagnostics {
					var n uint64
					opts := append([]engine.ParseOption{engine.WithBackend(backend), engine.Use(runtime.WithComputeReport(&n))}, extra...)
					p.ParseStream(strings.NewReader(in), nil, opts...)
					from := backend.String() + ", " + name
					if wantFrom == "" {
						want, wantFrom = n, from
					} else if n != want {
						t.Errorf("%s, input %q: %d units (%s), %d (%s)", c.Name, in, n, from, want, wantFrom)
					}
				}
			}
		}
	}
}
