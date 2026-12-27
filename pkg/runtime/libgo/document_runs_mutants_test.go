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
	{"the memory count leaves the list of a resumed run out", "run_list.go", "listOfRun", "p.chargeNodes(c.Len())\n", ""},
	{"the memory count counts the values that the record keeps", "document_runs.go", "ResumeList", "r.rec.setValues(vals)\n", "p.chargeNodes(len(vals))\n\t\t\tr.rec.setValues(vals)\n"},
	{"a long run keeps its values outside the form that a run searches", "document_runs.go", "setValues", "rec.spans.list = newRunList(vals)", "rec.vals = vals"},
	{"every search makes the list of the values", "document_runs.go", "taken", "return rec.spans\n", "return &runSpans{parts: rec.spans.parts, list: newRunList(rec.spans.list.AppendTo(nil, new(Parser).placeAt))}\n"},
	{"the memory count leaves the elements of a run out", "document_runs.go", "runAdd", "p.runBytes += runElemBytes", "p.runBytes += 0"},
	{"the memory count leaves a stored record out", "document_runs.go", "chargeRun", "n := runRecordBytes", "n := uint64(0)"},
	{"the memory count leaves the map entry of a new record out", "document_runs.go", "chargeRun", "n += runEntryBytes", "n += 0"},
	{"the summary of a span is that of another of its length", "document_runs.go", "spanSummary", "o.sumN != n || o.sumAt != i", "o.sumN != n"},
}

// runMutantHeads are the heads of the functions of runMutants that are not methods of the Parser.
var runMutantHeads = map[string]string{
	"setValues": "func (rec *runRecord) ", "taken": "func (rec *runRecord) ", "spanSummary": "func (r *RunState) ",
}

// TestDocumentRunMutants is the proof that the run tests of document_runs_test.go, with the step
// test of a shift (TestDocumentShiftIsOneStep), hold the run resumption of the Go library: with the
// source of each mutant, one of them fails.
func TestDocumentRunMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "Test(RunListCountsAsFlatList|RunSpanSummary|RunRecordsCharged|DocumentRunsChargedCoverRetained|Document(ResumesRuns|ResumedRunObservesCancellation|RunResyncsOnlyAtElementStarts|RecordsRunsInTextOrder|ShiftIsOneStep|RunWorkBetweenObservations|RecordTakenOverOnce|CanceledTakeOverKeepsNoRecord))")
	for _, m := range runMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			head := runMutantHeads[m.fn]
			if head == "" {
				head = "func (p *Parser) "
			}
			overlay := mutatedLib(t, m.file, head, m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the run tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %q fails no run test:\n%s", m.name, out)
			}
		})
	}
}
