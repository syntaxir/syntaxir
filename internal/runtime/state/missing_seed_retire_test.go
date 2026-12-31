package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMissingSeedRetired requires that a result used for another seed of left recursion keeps none of the
// insertions of the seed that it was. A growth outside contexts gives its result back for the growths
// after it, and a call that reads a seed replays the insertions recorded for it (MissingSeedEvents), so a
// seed in a reused result would replay insertions that its own steps never made. Each way to use a result
// again is checked: giving it back at the end of the growth, and adopting a step that inserted nothing in
// the place of the seed.
func TestMissingSeedRetired(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		reuse func(p *Parser, seed *CtxResult) *CtxResult
	}{
		{"given back", func(p *Parser, seed *CtxResult) *CtxResult {
			p.grown = seed
			p.releaseGrown(false)
			return p.result(false)
		}},
		{"adopted anew", func(p *Parser, seed *CtxResult) *CtxResult {
			p.gamma = append(p.gamma, growRec{seed: seed})
			g := GrowState{Best: seed}
			p.growAdopt(&g, nil, RecEntry{})
			return g.Best
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &Parser{Memo: NewMemoTable()}
			p.StartMissing(8)
			p.InsertMissing(MissingTokenEvent{Site: MissingTokenSite{ID: 1, Pos: 0}, Err: &value.SyntaxError{Pos: 0}})
			seed := p.result(false)
			p.RecordMissingSeed(seed, 0)
			if len(p.MissingSeedEvents(seed)) != 1 {
				t.Fatal("the seed did not record its insertion")
			}
			p.ResetMissing(0)
			reused := tc.reuse(p, seed)
			if reused != seed {
				t.Fatal("the result was not used again")
			}
			if events := p.MissingSeedEvents(reused); len(events) != 0 {
				t.Fatalf("a seed in a reused result replays the insertions %v of an earlier seed", events)
			}
		})
	}
}
