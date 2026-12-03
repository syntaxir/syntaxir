//go:build !sxir_budget_controls_reference

package document_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

func TestBudgetDocumentReuseCancellationAndFreshRetry(t *testing.T) {
	prog := mustCompile(t, `rule main = line* $$

rule line = [a-z] #repeat(2) #atomic "\n"`)
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		for _, phase := range []string{"prefix", "shifted-tail"} {
			t.Run(phase, func(t *testing.T) {
				// A reused span is one step of the parse, at which a cancellation is observed after an interval of
				// steps (state.BudgetCheckInterval): the prefix is one step, and the tail is a step for each
				// ReplayBlock elements that the edit moves. The text is long enough for the tail to take more
				// steps than an interval, and the edit of the prefix evaluates more elements than that.
				lines := 600
				if phase == "shifted-tail" {
					lines = int(state.BudgetCheckInterval+64) * exec.ReplayBlock
				}
				text := strings.Repeat("ab\n", lines)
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
				start, end, replacement := 1500, 1501, strings.Repeat("ab\n", int(state.BudgetCheckInterval)+64)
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
				if n != nil || !errors.Is(err, context.Canceled) {
					t.Fatalf("node=%v error=%v", n, err)
				}
				if stoppedAt < 32 || stoppedAt >= lines-1 {
					t.Fatalf("canceled outside partial reuse: %d", stoppedAt)
				}
				if phase == "prefix" && stoppedAt != 500 {
					t.Fatalf("prefix was not replayed as one step before the cancellation: %d", stoppedAt)
				}
				if phase == "shifted-tail" && stoppedAt%exec.ReplayBlock != 0 {
					t.Fatalf("tail was not replayed in blocks: %d", stoppedAt)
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
