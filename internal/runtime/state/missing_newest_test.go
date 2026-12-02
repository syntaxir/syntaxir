package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMissingNewestFollowsThePath pins the copies of the path of insertions that the parser keeps
// (MissingLen and the newest event that NewestMissing reads, which the carry of an Operators Rule
// compares at every iteration) to the path itself after every change: an insertion, a reset to a
// mark, a replay of the events of a reused result or attempt (ReplayMissing, also the path of a
// #recover that reuses one), and the end of the parse.
func TestMissingNewestFollowsThePath(t *testing.T) {
	p := &Parser{}
	same := func(step string) {
		t.Helper()
		n, newest := 0, 0
		if p.Missing != nil {
			if path := p.Missing.Path; len(path) > 0 {
				n, newest = len(path), path[len(path)-1].id
			}
		}
		if p.MissingLen != n || p.NewestMissing() != newest {
			t.Fatalf("%s: the path has %d events, newest %d; the parser keeps %d and %d", step, n, newest, p.MissingLen, p.NewestMissing())
		}
	}
	same("without the mode")
	p.StartMissing(16)
	same("start")
	event := func(id int) MissingTokenEvent {
		return MissingTokenEvent{Site: MissingTokenSite{ID: id, Pos: id}, Err: &value.SyntaxError{Pos: id}}
	}
	for i := range 3 {
		if !p.InsertMissing(event(i)) {
			t.Fatalf("insertion %d refused", i)
		}
		same("insertion")
	}
	if p.NewestMissing() != 3 {
		t.Fatalf("the third insertion is event %d", p.NewestMissing())
	}
	kept := p.MissingEvents(1)
	p.ResetMissing(1)
	same("reset to a mark")
	if p.NewestMissing() != 1 {
		t.Fatalf("after the reset the newest event is %d, want 1", p.NewestMissing())
	}
	p.ReplayMissing(kept, RecEntry{})
	same("replay")
	if p.NewestMissing() != 5 {
		t.Fatalf("the replayed events are recorded again with new ids: newest %d, want 5", p.NewestMissing())
	}
	p.ResetMissing(0)
	same("reset to the start")
	p.InsertMissing(event(7))
	p.ReleaseBatchScratch()
	same("end of the parse")
	if p.NewestMissing() != 0 || p.MissingLen != 0 {
		t.Fatalf("the end of the parse keeps %d and %d", p.MissingLen, p.NewestMissing())
	}
}
