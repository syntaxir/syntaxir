//go:build !sxir_budget_controls_reference

package document_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

func TestBudgetDocumentReuseCancellationAndFreshRetry(t *testing.T) {
	prog := mustCompile(t, `rule main = line* $$

rule line = [a-z] #repeat(2) #atomic "\n"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		for _, phase := range []string{"prefix", "shifted-tail"} {
			t.Run(phase, func(t *testing.T) {
				text := strings.Repeat("ab\n", 600)
				d, err := prog.NewDocumentWith("main", text, base)
				if err != nil {
					t.Fatal(err)
				}
				old, err := d.Parse()
				if err != nil {
					t.Fatal(err)
				}
				clone := old.Clone()
				history := resultJSON(clone, nil)
				start, end, replacement := 1500, 1501, "x"
				if phase == "shifted-tail" {
					start, end, replacement = 0, 0, "xy\n"
				}
				if err := d.Edit(start, end, replacement); err != nil {
					t.Fatal(err)
				}
				expectedText := text[:start] + replacement + text[end:]
				var running *state.Parser
				stoppedAt := 0
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				observed := &budgetDocumentReuseContext{Context: ctx, observe: func() {
					if running != nil && running.Resumed >= 32 {
						stoppedAt = running.Resumed
						cancel()
					}
				}}
				o := base
				o.Context = observed
				o.Trace = func(e TraceEvent) {
					if e.Rule == "main" && e.Kind == TraceEnter {
						running = state.TraceParser(e)
					}
				}
				n, err := d.ParseWith(o)
				if n.IsValid() || !errors.Is(err, context.Canceled) {
					t.Fatalf("node=%v error=%v", n, err)
				}
				// A reused span is one step, at which the cancellation is observed after the span: past
				// the whole prefix of 500 lines before the edit, or the whole tail of 600 lines after the
				// inserted line. The reference build of R190 takes a step for each element, so the
				// cancellation falls within the span.
				switch want := map[string]int{"prefix": 500, "shifted-tail": 600}[phase]; {
				case state.FlatDocumentRuns && (stoppedAt < 32 || stoppedAt >= want):
					t.Fatalf("canceled outside partial reuse: %d", stoppedAt)
				case !state.FlatDocumentRuns && stoppedAt != want:
					t.Fatalf("canceled at %d resumed elements, want the whole span of %d", stoppedAt, want)
				}
				budgetDocumentAssertAborted(t, d)
				if d.Text() != expectedText || d.ParseDefaults().Context != nil {
					t.Fatal("interruption changed text or defaults")
				}
				if running.Control != nil || running.Tr != nil || running.Prog != nil {
					t.Fatal("interruption retained trace or invocation references")
				}
				if resultJSON(clone, nil) != history {
					t.Fatal("reuse interruption changed historical Clone")
				}
				budgetDocumentAssertRetry(t, d)
			})
		}
	})
}
