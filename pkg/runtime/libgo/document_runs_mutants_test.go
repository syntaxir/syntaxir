package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// runMutants change the resumption of repetition runs in a Document parse in one way each: in the
// compositions printed into call_exec.go (runReplay, runPrefix, runResync, runTail) or in the run
// records of document_runs.go.
var runMutants = []goMutant{
	{"a reused span observes no context", "call_exec.go", "runReplay", "p.poll()\n\t\tat := i + taken", "at := i + taken"},
	{"a resumed element counts only as a memo hit", "call_exec.go", "runReplay", "p.Document.stats.Resumed += step\n", ""},
	{"a reused span replays an unbounded block of moved values", "call_exec.go", "runReplay", "if shift != 0 && step > 256 {", "if false {"},
	{"a reused span examines no input", "call_exec.go", "runReplay", "p.documentTouch(r.spanSummary(at, step).Examined + shift)\n", ""},
	{"a reused span keeps no start of the input examined", "call_exec.go", "runReplay", "p.documentTouchFrom(r.spanSummary(at, step).From + shift)\n", ""},
	{"a reused span merges no expectations", "call_exec.go", "runReplay", "if len(k) > 0 && far >= p.farthest {", "if false {"},
	{"a reused span ends at the end of its first element", "call_exec.go", "runReplay", "p.Pos = r.oldAt(last).end + shift", "p.Pos = r.oldAt(i).end + shift"},
	{"a reused empty element does not end the run", "call_exec.go", "runReplay", "r.Done = r.oldAt(last).end == r.oldAt(last).start ||", "r.Done = "},
	{"the reused prefix ignores the edit", "call_exec.go", "runPrefix", "n = r.oldPast(r.K, r.EditStart) - r.K", "n = r.old.Len() - r.K"},
	{"the reused prefix exceeds the maximum", "call_exec.go", "runPrefix", "if r.Max >= 0 && n > r.Max-r.Count {", "if false {"},
	{"the reused tail does not move", "call_exec.go", "runTail", "p.runReplay(r, i, n, r.EditDelta,", "p.runReplay(r, i, n, 0,"},
	{"a run resyncs at an old element that starts elsewhere", "call_exec.go", "runResync", "r.Seek == n || r.oldAt(r.Seek).start != at", "r.Seek == n"},
	{"a moved element keeps the positions of its value", "document_runs.go", "", "nv := p.moveValue(v, shift, uint32(gen))", "nv := v"},
	{"a moved element keeps its positions", "document_runs.go", "", "tail = tail.Shift(r.EditDelta)", "_ = tail"},
	{"a moved element is handed out from the old run", "document_runs.go", "", "j < len(r.moved) && r.moved[j].at == r.out {", "j < len(r.moved) && r.moved[j].at != r.out {"},
	{"the record loses the elements that the edit moved", "document_runs.go", "", "valueimpl.JoinParts(elems, movedTailOf(r))", "valueimpl.JoinParts(elems, valueimpl.NewParts[runElemOf[V], ExpID](nil))"},
	{"the record keeps the old values of the elements that moving changed", "document_runs.go", "", "if len(r.moved) == 0 {", "if true {"},
	{"the record keeps no old elements before the edit", "document_runs.go", "", "prefix, _ := r.old.Split(r.K)", "prefix, _ := r.old.Split(0)"},
	{"a take of a moved span moves no value", "document_runs.go", "", "	if shift != 0 {\n		for x := i; x < i+n; x++ {", "	if shift == 0 {\n		for x := i; x < i+n; x++ {"},
	{"the elements after the edit are recorded before the old ones", "document_runs.go", "runAdd", "r.add(after,", "r.add(false,"},
}

// TestDocumentRunMutants is the proof that the run tests of document_runs_test.go hold the run
// resumption of the Go library: with the source of each mutant, one of them fails.
func TestDocumentRunMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range runMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var overlay string
			if m.fn == "" {
				// A mutant of a generic function, which a function name does not find: it replaces the
				// text in the whole file, which holds it once.
				done := false
				overlay = libOverlay(t, func(name, src string) string {
					if name != m.file || strings.Count(src, m.old) != 1 {
						return src
					}
					done = true
					return strings.Replace(src, m.old, m.new, 1)
				})
				if !done {
					t.Fatalf("%s holds %q not once", m.file, m.old)
				}
			} else {
				overlay = mutatedLib(t, m.file, "func (p *Parser) ", m.fn, m.old, m.new)
			}
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^(TestDocument(ResumesRuns|ResumedRunObservesCancellation|RunResyncsOnlyAtElementStarts|RecordsRunsInTextOrder)|TestRunReplayOfASpanMatchesItsElements|TestTypedMoveSharing|TestRunPrefixAndTailReplayAtMostTheMaximum)$").CombinedOutput()
			if err == nil {
				t.Fatalf("the run tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: Test") {
				t.Fatalf("the mutant %q fails no run test:\n%s", m.name, out)
			}
		})
	}
}
