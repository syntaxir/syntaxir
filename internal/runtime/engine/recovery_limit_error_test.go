//go:build !sxir_budget_controls_reference

package engine_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// limitErrorForms are the forms of a parse whose limit errors TestRecoveryPassLimitError reads.
var limitErrorForms = []struct {
	name string
	run  func(p *engine.Parser, in string, opts ...engine.ParseOption) error
}{
	{"parse", func(p *engine.Parser, in string, opts ...engine.ParseOption) error {
		_, err := p.Parse(in, opts...)
		return err
	}},
	{"recognize", func(p *engine.Parser, in string, opts ...engine.ParseOption) error {
		return p.Recognize(in, opts...)
	}},
	{"reader", func(p *engine.Parser, in string, opts ...engine.ParseOption) error {
		_, err := p.ParseReader(&smallReads{s: in}, opts...)
		return err
	}},
	{"stream", func(p *engine.Parser, in string, opts ...engine.ParseOption) error {
		return p.ParseStream(&smallReads{s: in}, func(value.Node) error { return nil }, opts...)
	}},
}

// TestRecoveryPassLimitError checks what the LimitError of a compute limit that stops the recovery pass
// reports, in every form of a parse (spec/runtime/parsing.md#default-limits): under the default limit
// the default budget of the pass and the units of the pass alone, and under an explicit limit that
// limit and the units of both passes. The strict pass spends more than 100,000 units within its default
// and fails, and the recovery pass exceeds the default after the input that it skips.
func TestRecoveryPassLimitError(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`rule main = c* end d* #stream $$
rule c = `+strings.Repeat("&[a-z] ", 600)+`[a-z]
rule end = "." #recover(skip="!")
rule d = `+strings.Repeat("&[a-z] ", 4000)+`[a-z]`, "main")
	if err != nil {
		t.Fatal(err)
	}
	in := strings.Repeat("a", 300) + "!" + strings.Repeat("a", 700)
	one := limits.DefaultBudget(uint64(len(in)))
	for _, b := range sharingBackends {
		q := p.OnBackend(b)
		for _, e := range limitErrorForms {
			t.Run(fmt.Sprintf("%v/%s", b, e.name), func(t *testing.T) {
				var strict, total runtime.ComputeReport
				unlimited := engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited})
				if err := e.run(q, in, unlimited, engine.WithoutRecovery(), engine.Use(runtime.WithComputeReport(&strict))); err == nil || isSyntaxErrors(err) {
					t.Fatal("the strict parse", err)
				}
				if err := e.run(q, in, unlimited, engine.Use(runtime.WithComputeReport(&total))); !isSyntaxErrors(err) {
					t.Fatal("no recovery", err)
				}
				if strict.Units < 100_000 || strict.Units > one || total.Units-strict.Units <= one+strict.Units {
					t.Fatalf("units: strict %d, total %d, the default of a pass %d", strict.Units, total.Units, one)
				}
				// A stop overshoots the limit by the units between two checks, far fewer than those of
				// the strict pass.
				check := func(name string, err error, limit uint64) {
					var le *runtime.LimitError
					if !errors.As(err, &le) || le.Kind != runtime.LimitCompute {
						t.Errorf("%s: %v, want a compute limit", name, err)
					} else if le.Limit != limit || le.Used <= limit || le.Used-limit >= strict.Units/2 || le.Requested != 0 || le.Pass != instrument.PassRecovery {
						t.Errorf("%s: limit %d, used %d, requested %d, %v pass, want the limit %d and a use just past it in the recovery pass; the strict pass spent %d", name, le.Limit, le.Used, le.Requested, le.Pass, limit, strict.Units)
					}
				}
				check("default", e.run(q, in), one)
				check("explicit", e.run(q, in, engine.WithLimits(runtime.Limits{Compute: total.Units - 1})), total.Units-1)
			})
		}
	}
}
