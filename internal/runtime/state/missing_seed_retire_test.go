package state_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMissingSeedRetired requires that a memo entry retired from a seed of left recursion keeps none of
// the seed's insertions. The memo table recycles retired entries, and a lookup that finds an entry
// replays the insertions recorded for it (MissingSeedEvents), so an ordinary result stored in a
// recycled seed would replay insertions that its own evaluation never made. Each way of retiring an
// entry is checked: retiring it directly, as a growth does with the seed it replaces, replacing it in
// the table with a result of the same key, and pruning the positions before a stream's commit point.
func TestMissingSeedRetired(t *testing.T) {
	t.Parallel()
	seedKey := state.MemoKey{Rule: 1, Pos: 0}
	for _, tc := range []struct {
		name   string
		retire func(p *state.Parser, seed *state.MemoEntry)
	}{
		{"retired directly", func(p *state.Parser, seed *state.MemoEntry) { p.Memo.Retire(seed) }},
		{"replaced in the table", func(p *state.Parser, seed *state.MemoEntry) {
			p.MemoPut(seedKey, seed)
			p.MemoPut(seedKey, &state.MemoEntry{Ok: true, End: 1})
		}},
		{"pruned", func(p *state.Parser, seed *state.MemoEntry) {
			p.MemoPut(seedKey, seed)
			p.Memo.Prune(1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := &state.Parser{Memo: state.NewMemoTable()}
			p.StartMissing(8)
			p.InsertMissing(state.MissingTokenEvent{Site: state.MissingTokenSite{ID: 1, Pos: 0}, Err: &value.SyntaxError{Pos: 0}})
			seed := p.Memo.Alloc()
			p.RecordMissingSeed(seed, 0)
			if len(p.MissingSeedEvents(seed)) != 1 {
				t.Fatal("the seed did not record its insertion")
			}
			p.ResetMissing(0)
			tc.retire(p, seed)
			reused := p.Memo.Alloc()
			if reused != seed {
				t.Fatal("the memo table did not recycle the retired seed")
			}
			reused.Ok, reused.End = true, 2
			key := state.MemoKey{Rule: 2, Pos: 2}
			p.MemoPut(key, reused)
			e, ok := p.MemoGet(key)
			if !ok || e != reused {
				t.Fatal("the ordinary result was not stored")
			}
			if events := p.MissingSeedEvents(e); len(events) != 0 {
				t.Fatalf("an ordinary result stored in a recycled seed replays the seed's insertions %v", events)
			}
		})
	}
}
