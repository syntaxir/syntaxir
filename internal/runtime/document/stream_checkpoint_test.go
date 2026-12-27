package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// checkpointDocGrammar has a start rule with a #stream repetition whose elements recover, by insertion
// and by #recover. A strict pass of "ax"*n "cz;" fails at "c", after n elements; a recovery pass that
// resumes after them recovers "cz;" alone, and one that restarts from the beginning of the input
// replaces the first "ax" with "a" and an inserted ";" and recovers differently.
const checkpointDocGrammar = `rule main = item* #stream $$
rule item = ("a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")) #atomic`

// checkpointDocDiffs returns, for each backend, what differs between the parses of a Document of
// checkpointDocGrammar with the tuning mut and parses of their texts from scratch: the first parse of
// "ax"*n "cz;", for n of 1, 2, 3, 8 and 40, and the parse after an edit that appends "b", whose strict
// pass reuses the elements of the run of the first parse when it is long enough to be recorded. It
// fails the test when the strict pass after the edit of the longest text reused no element.
func checkpointDocDiffs(t *testing.T, mut state.Tuning) []string {
	t.Helper()
	prog := mustCompile(t, checkpointDocGrammar)
	var diffs []string
	for _, b := range docBackends {
		for _, n := range []int{1, 2, 3, 8, 40} {
			first := strings.Repeat("ax", n) + "cz;"
			text := first + "b"
			d, err := prog.NewDocumentWith("main", first, docRecovering(b, mut))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", first, docRecovering(b, state.Tuning{}))); got != want {
				diffs = append(diffs, b.String()+" first parse of "+first+": got "+got+"; from scratch "+want)
			}
			if err := d.Edit(len(first), len(first), "b"); err != nil {
				t.Fatal(err)
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", text, docRecovering(b, state.Tuning{}))); got != want {
				diffs = append(diffs, b.String()+" parse of "+text+" after the edit: got "+got+"; from scratch "+want)
			}
			if s := d.Stats().Strict; n == 40 && s.ResumedElements == 0 {
				t.Fatalf("%s: the strict pass after the edit of %s reused no element: %+v", b, first, s)
			}
		}
	}
	return diffs
}

// TestDocumentRecoveryResumesReusedRun checks, on every backend, that the recovery pass of a Document
// parse resumes the #stream repetition of its start rule at the last commit point of its strict pass,
// as a parse from scratch does, on the first parse and after an edit at the end: the strict pass
// records the checkpoint of each element, of an element that it reuses from the run of the parse
// before as of one that it evaluates. The mutants that keep no checkpoint, that restart the recovery
// pass, and that record no checkpoint for a reused element (Closure) are caught.
func TestDocumentRecoveryResumesReusedRun(t *testing.T) {
	t.Parallel()
	for _, d := range checkpointDocDiffs(t, state.Tuning{}) {
		t.Error(d)
	}
	for _, mut := range []int{state.PassNoCheckpoints, state.PassRestartStream, state.PassReusedNoCheckpoint} {
		if len(checkpointDocDiffs(t, state.Tuning{PassMut: mut})) == 0 {
			t.Errorf("mutant %d: every Document parse matched a parse from scratch", mut)
		}
	}
}

// TestDocumentRecoveryCountsCheckpoint checks that the recovery pass of a Document parse that resumes
// from the checkpoint of its strict pass keeps the memory that the checkpoint holds counted under a
// memory limit: the mutant that leaves it uncounted succeeds under a lower limit.
func TestDocumentRecoveryCountsCheckpoint(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, checkpointDocGrammar)
	text := strings.Repeat("ax", 200) + "b"
	least := func(b Backend, mut int) uint64 {
		fits := func(memory uint64) bool {
			o := docRecovering(b, state.Tuning{PassMut: mut})
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			o.Limits.Memory = memory
			_, err = d.ParseWith(o)
			return !isLimit(err, runtime.LimitMemory)
		}
		lo, hi := uint64(1), uint64(1)<<30
		if !fits(hi) {
			t.Fatalf("%s: the parse needs more than %d bytes", b, hi)
		}
		for lo < hi {
			mid := lo + (hi-lo)/2
			if fits(mid) {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return lo
	}
	for _, b := range docBackends {
		if counted, uncounted := least(b, 0), least(b, state.PassUncountedCheckpoint); uncounted >= counted {
			t.Errorf("%s: the parse needs %d bytes, and %d without the checkpoint counted", b, counted, uncounted)
		}
	}
}
