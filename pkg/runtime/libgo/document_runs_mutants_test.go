package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// runMutants change the resumption of repetition runs in a Document parse in one way each: in the
// compositions printed into call_exec.go (runReplay, runPrefix, runResync, runTail), in the run records
// of document_runs.go or in the lists of the runs of run_list.go.
var runMutants = []goMutant{
	{"a reused span observes no context", "call_exec.go", "runReplay", "p.poll()\n\tp.runTakeSpan", "p.runTakeSpan"},
	{"a resumed span counts only as memo hits", "call_exec.go", "runReplay", "p.Document.stats.Resumed += n\n", ""},
	{"a reused span advances the count by one", "call_exec.go", "runReplay", "r.Count = r.Count + n", "r.Count = r.Count + 1"},
	{"the reused prefix ignores the edit", "call_exec.go", "runPrefix", "n = r.oldPast(r.K, r.EditStart) - r.K", "n = r.oldLen() - r.K"},
	{"the reused tail does not move", "call_exec.go", "runTail", "p.runReplay(r, i, n, r.EditDelta,", "p.runReplay(r, i, n, 0,"},
	{"a run resyncs at an old element that starts elsewhere", "call_exec.go", "runResync", "r.Seek == n || r.oldAt(r.Seek).start != at", "r.Seek == n"},
	{"the elements after the edit are recorded before the old ones", "document_runs.go", "runAdd", "if after {", "if false {"},
	{"a run cuts no leaf while it gathers its elements", "document_runs.go", "runAdd", "if len(to.Last) == valueimpl.PartsFull {", "if false {"},
	{"the list drops the reused prefix", "run_list.go", "runListOf", "old.Before(r.K, kids", "old.Before(0, kids"},
	{"the list drops the span taken after the edit", "run_list.go", "runListOf", "l = valueimpl.Join(l, p.shiftedList(tail, r.EditShift), p.placeAt)", "_ = tail"},
	{"the span taken after the edit keeps the positions of its values", "run_list.go", "shiftedList", "return l.Shifted(int32(d))", "return l"},
}

// TestDocumentRunMutants is the proof that the run tests of document_runs_test.go, with the step
// test of a shift (TestDocumentShiftIsOneStep), hold the run resumption of the Go library: with the
// source of each mutant, one of them fails.
func TestDocumentRunMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "TestDocument(ResumesRuns|ResumedRunObservesCancellation|RunResyncsOnlyAtElementStarts|RecordsRunsInTextOrder|ShiftIsOneStep|RunWorkBetweenObservations|RecordTakenOverOnce|CanceledTakeOverKeepsNoRecord)")
	for _, m := range runMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, "func (p *Parser) ", m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the run tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestDocument") {
				t.Fatalf("the mutant %q fails no run test:\n%s", m.name, out)
			}
		})
	}
}
