package libgo

import (
	"math"
	"os"
	"strconv"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// streamVisitsEnv holds the positions and whether to commit, "n" or "n commit", for TestStreamVisitsWorkload.
const streamVisitsEnv = "SXIR_STREAM_VISITS"

// TestStreamVisitsWorkload is the stream whose statements TestStreamCommitVisits counts: each structure that a
// commit prunes holds a record at every position of n, and with "commit" the stream then commits each 1024
// positions, so that most records stay at most commits.
func TestStreamVisitsWorkload(t *testing.T) {
	size, commit := strings.CutSuffix(os.Getenv(streamVisitsEnv), " commit")
	if size == "" {
		size, commit = "4096", true
	}
	n, err := strconv.Atoi(size)
	if err != nil {
		t.Fatal(err)
	}
	p := newPruneParser(0)
	p.unit = sxirinput.Bytes
	p.setFast(math.MaxInt)
	p.Stream.bs, p.Stream.eof = []byte(strings.Repeat("a", n)), true
	var profile sxirinstrument.Profile
	p.Observation = &observation{p: p}
	p.Observation.addProfile(&profile)
	slots, keyed := p.newSkipSlots(), p.newSkipSlots()
	p.skipTables = []*skipSlots{slots, keyed}
	p.Trail = make([]undo, 0, 3*n)
	for pos := range n {
		x := draftAt[*valueimpl.Node](pos, nil, true, pos, false)
		x.recs = recEntry{list: &errList{entries: []recEntry{{err: &sxirvalue.SyntaxError{}}}, n: 1}}
		storeDraft(&p.memo.memoTable, x, memoKey{env: []any{pos}}, 0, 0)
		p.PushRecovered(&sxirvalue.SyntaxError{})
		p.scanStore(0, pos, scanRecord{end: n})
		p.putSkip(slots, pos, walkKey{}, skipRecord{state: skipRecorded})
		p.putSkip(keyed, pos, walkKey{vals: []any{pos}, h: uint64(pos)}, skipRecord{state: skipRecorded})
		p.Control.noteStored(pos)
		p.Control.retire(1)
		for _, kind := range []sxirinstrument.TraceKind{sxirinstrument.TraceEnter, sxirinstrument.TraceExit} {
			p.Observation.profiles[0].Record(sxirinstrument.TraceEvent{Kind: kind, Rule: "a", Depth: 1, Pos: pos, End: pos, Evals: 1})
		}
	}
	p.Control.memoHeld = 1
	if !commit {
		return
	}
	for pos := 1024; pos <= n; pos += 1024 {
		p.streamCommit(pos)
	}
	if p.memo.base != n || len(slots.recs)+len(keyed.recs)+len(p.scanTables[0]) != 0 {
		t.Fatalf("the floor is %d after the last commit, or records stay", p.memo.base)
	}
}
