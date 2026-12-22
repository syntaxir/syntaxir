//go:build !sxir_budget_controls_reference

package state_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/statetest"
)

// Cancel only after a real grammar has produced a successful LR seed and a
// subsequent call has installed some, but not all, of its missing events. This
// avoids cancelling during setup, initial synthesis, or an enclosing trace call.
type missingReplayCancelContext struct {
	context.Context
	cancel                              context.CancelFunc
	p                                   *state.Parser
	literalCount                        int
	interrupted                         bool
	installedAtCancel, attemptsAtCancel int
}

func (c *missingReplayCancelContext) Err() error {
	if p := c.p; p != nil && p.Missing != nil && p.InnermostSeed() != nil {
		s := p.Missing
		events := p.MissingSeedEvents(p.InnermostSeed())
		if len(events) == c.literalCount && s.Attempts > c.literalCount && len(s.Path) > 0 && len(s.Path) < len(events) {
			c.interrupted = true
			c.installedAtCancel, c.attemptsAtCancel = len(s.Path), s.Attempts
			c.cancel()
		}
	}
	return c.Context.Err()
}

func TestMissingTokensCancellationDuringLRSeedReplay(t *testing.T) {
	t.Parallel()
	// More events than the cancellation polling interval ensure a checkpoint
	// occurs inside replay, without relying on an exact absolute step count.
	literalCount := int(2 * state.BudgetCheckInterval)
	source := `rule main = e $$
rule e = e "x" / (` + strings.Repeat(`";" #missing `, literalCount) + `)`
	prog := enginetest.MustCompile(t, source)
	for _, recognize := range []bool{false, true} {
		base, cancel := context.WithCancel(context.Background())
		ctx := &missingReplayCancelContext{Context: base, cancel: cancel, literalCount: literalCount}
		n, err := prog.ParseWith("main", "", engine.ParseOptions{
			MissingTokens: 8 * literalCount,
			Recognize:     recognize,
			Context:       ctx,
			Trace:         func(e state.TraceEvent) { ctx.p = state.TraceParser(e) },
		})
		cancel()
		if !ctx.interrupted || ctx.installedAtCancel <= 0 || ctx.installedAtCancel >= literalCount || ctx.attemptsAtCancel <= literalCount {
			t.Fatalf("did not reach partial LR replay: interrupted=%v, installed=%d, attempts=%d", ctx.interrupted, ctx.installedAtCancel, ctx.attemptsAtCancel)
		}
		if n.IsValid() || !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupted replay returned tree=%v, error=%v", n, err)
		}
		if ctx.p == nil || !ctx.p.Aborted || ctx.p.Missing != nil || ctx.p.InnermostSeed() != nil {
			t.Fatal("aborted traced invocation retained provisional insertion/seed state")
		}
		// A retry must start with a new ledger and budget rather than import
		// the interrupted candidate, even when pooled scratch is reused.
		retry, recovered := requireInsertions(t, prog, "", engine.ParseOptions{MissingTokens: 8 * literalCount, Recognize: recognize, Context: context.Background()}, literalCount)
		if len(recovered) != literalCount || !recognize && len(statetest.MissingNodes(t, retry)) != literalCount {
			t.Fatal("retry lost or duplicated insertion events after interrupted replay")
		}
		if n, err := prog.ParseWith("main", "", engine.ParseOptions{Recognize: recognize, Context: context.Background()}); n.IsValid() || err == nil {
			t.Fatal("interrupted invocation changed strict retry", n, err)
		}
	}
}
