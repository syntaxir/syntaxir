package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestLimitEndings checks the end check of parses that end early, by the run-time error of an action
// or by the nesting limit, on every backend of the engine and through each entry point: a Compute
// limit below the units of the parse stops it with LimitCompute, and any other limit lets it end as
// it does without one (codegentest.LimitEndings).
func TestLimitEndings(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.LimitEndings {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.Src)
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				entries := map[string]func(ParseOptions) error{
					"parse": func(o ParseOptions) error { _, err := prog.ParseWith("main", c.Input, o); return err },
					"document": func(o ParseOptions) error {
						d, err := prog.NewDocumentWith("main", c.Input, ParseOptions{Backend: b})
						if err != nil {
							return err
						}
						_, err = d.ParseWith(o)
						return err
					},
				}
				if c.Stream {
					entries["stream"] = func(o ParseOptions) error {
						return prog.ParseStreamWith("main", strings.NewReader(c.Input), func(value.Node) error { return nil }, o)
					}
				}
				var runs []codegentest.LimitEndingRun
				for name, parse := range entries {
					once := func(limit uint64) uint64 {
						var units uint64
						o := ParseOptions{Backend: b, ComputeReport: &units}
						o.Limits.Compute, o.Limits.Depth = limit, uint64(c.Depth)
						if limit == 0 {
							o.Limits.Compute = runtime.Unlimited
						}
						outcome := limitEndingOutcome(parse(o))
						runs = append(runs, codegentest.LimitEndingRun{Entry: name, Limit: limit, Units: units, Outcome: outcome})
						return units
					}
					total := once(0)
					for l := uint64(1); l <= total+1; l++ {
						once(l)
					}
				}
				for _, p := range codegentest.LimitEndingProblems(c, runs) {
					t.Errorf("%s: %s", b, p)
				}
			}
		})
	}
}

// limitEndingOutcome is the outcome of a run of codegentest.LimitEndings.
func limitEndingOutcome(err error) string {
	var le *runtime.LimitError
	var ses value.SyntaxErrors
	var se *value.SyntaxError
	switch {
	case err == nil:
		return "ok"
	case errors.As(err, &le) && le.Kind == runtime.LimitCompute:
		return "compute"
	case errors.As(err, &le) && le.Kind == runtime.LimitDepth:
		return "depth"
	case errors.As(err, &ses), errors.As(err, &se):
		return "syntax"
	case strings.HasPrefix(err.Error(), "action in "):
		return "action"
	}
	return fmt.Sprintf("error: %v", err)
}

// TestLimitEndingsObserveMemory checks that the end check of a parse that ends early, by the run-time
// error of an action or by the nesting limit, observes the memory count, as the end of any parse does
// (spec/runtime/parsing.md, Checks and Interruptions): these parses spend too few units to observe it
// before, so under a memory limit of one byte each ends with LimitMemory instead of its own error.
// The same check observes the context first; no test pins that here, since the engine observes the
// context while it admits and builds the parse, so a cancellation cannot be made to arrive between
// the last check of such a parse and its end.
func TestLimitEndingsObserveMemory(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the memory count is unavailable in the reference build")
	}
	t.Parallel()
	for _, c := range codegentest.LimitEndings {
		prog := mustCompile(t, c.Src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			o := ParseOptions{Backend: b}
			o.Limits.Memory, o.Limits.Depth = 1, uint64(c.Depth)
			_, err := prog.ParseWith("main", c.Input, o)
			var le *runtime.LimitError
			if !errors.As(err, &le) || le.Kind != runtime.LimitMemory {
				t.Errorf("%s, %s: %v, want LimitMemory", c.Name, b, err)
			}
		}
	}
}
