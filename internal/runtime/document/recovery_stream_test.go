package document_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the recovery pass of a Document whose start rule has a #stream repetition: it resumes
// at the last commit point of the strict pass, as that of a batch parse does
// (spec/runtime/documents.md#recovery, spec/runtime/streaming.md#recovery-in-a-stream).

// streamDocItems are the items of the stream cases: one that recovers by insertion where another
// alternative of the strict pass matches, so that a recovery pass from the beginning takes other
// items than one that resumes, and one that recovers by a skip.
const streamDocItems = `
rule item = "a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")`

// ax is a text of n items that the strict pass matches.
func ax(n int) string { return strings.Repeat("ax", n) }

// streamDocCases are edited so that the commit point stays, moves back, moves forward and disappears,
// and the strict pass reuses elements before it from the run of the parse before.
var streamDocCases = []docCase{
	{"top", "@start\nrule main = xs:item* #stream $$" + streamDocItems,
		[]string{"axb", "ax", "axb", "b", "axb", "q", "axcz;", ax(40) + "b", ax(30) + "b" + ax(10) + "b", ax(40) + "b", ax(41) + "b", ax(41) + "bax", ax(41), ax(20) + "cz;" + ax(21)}},
	{"path", "@start\nrule main = h:(\"h\" / \"g\") \"(\" w:(xs:item* #stream) \")\" $$" + streamDocItems,
		[]string{"h(axb)", "g(axb)", "h()", "h(b)", "h(" + ax(40) + "b)", "g(" + ax(40) + "b)", "h(" + ax(39) + "b)", "h(" + ax(40), "hq", "h(" + ax(40) + ")"}},
	{"bounded", "@start\nrule main = xs:item#repeat(2,30) #stream \"z\" $$" + streamDocItems,
		[]string{"axz", "axbz", ax(30) + "z", ax(30) + "b", ax(29) + "bz", ax(29) + "bbz", ax(30) + "cz", ax(31) + "z", ax(28) + "bz", ax(28) + "z"}},
	{"empty element", "@start\nrule main = xs:item* #stream \"z\" #missing $$\nrule item = \"a\" \";\" #missing / \"a\" \"x\" / \"b\"?",
		[]string{"axz", "ax", ax(30) + "z", ax(30), ax(29) + "a", ax(29) + "q", "z", ""}},
	{"scoped element", "@start\nrule main = xs:(l:item r:\"x\"?)* #stream $$" + streamDocItems,
		[]string{"axxb", ax(40) + "xb", ax(39) + "xaxb", ax(39) + "x"}},
	{"uncaptured", "@start\nrule main = item* #stream $$" + streamDocItems,
		[]string{"axb", ax(40) + "b", ax(40), "q"}},
	{"recursive", "@start\nrule main = xs:item* #stream $$\nrule item = \"(\" main1:main \")\" / \"a\" \";\" #missing / \"a\" \"x\" / \"b\" \";\" #missing",
		[]string{"axb", ax(20) + "b", ax(21) + "b"}},
	// The recovery pass of the first text runs from the start and records the run of the nested call,
	// at the position where the repetition of the start rule's call begins in the second text.
	{"nested run", "@start\nrule main = (\"(\" main \")\" / \"(\")? xs:item* #stream\nrule item = \"a\" \"x\" / \"b\" \";\" #missing",
		[]string{"(axax)b", "(axaxb", "(axaxbax"}},
}

// TestDocumentRecoveryStreamResume checks that every parse of a Document of a start rule with a
// #stream repetition returns what a parse of its text from scratch returns, on every backend, with
// runs of any length recorded and with the default, and that its strict pass, which resumes its run,
// records the commit points of the elements that it reuses. The mutants that keep no checkpoint, keep
// none at a reused element, start the recovery pass at the beginning of the input or take the run of
// the resumed repetition from its start are caught.
func TestDocumentRecoveryStreamResume(t *testing.T) {
	t.Parallel()
	for _, c := range streamDocCases {
		for _, minRec := range []int{0, 1} {
			for _, local := range []bool{false, true} {
				for _, diff := range docDiffs(t, c, state.Tuning{MinRec: minRec}, local) {
					t.Errorf("runs from %d elements, local edits %v: %s", minRec, local, diff)
				}
			}
		}
	}
	for _, m := range []struct {
		mut int
		c   docCase
	}{
		{state.PassNoCheckpoints, streamDocCases[0]},
		{state.PassRestartStream, streamDocCases[0]},
		{state.PassReusedNoCheckpoint, streamDocCases[0]},
		{state.PassRunFromStart, streamDocCases[len(streamDocCases)-1]},
	} {
		if len(docDiffs(t, m.c, state.Tuning{MinRec: 1, PassMut: m.mut}, true)) == 0 {
			t.Errorf("the mutant %d of the resume is not caught on %s", m.mut, m.c.name)
		}
	}
}

// TestDocumentRecoveryStreamResumeFlow is the negative control of TestDocumentRecoveryStreamResume for
// the Flow lowering, whose code the VMs run: a lowering that keeps no checkpoint at a reused element
// and one that takes the run of the resumed repetition from its start are caught on both VMs, and
// leave the closure backend as it is. It is serial, since the mutation is one of the process.
func TestDocumentRecoveryStreamResumeFlow(t *testing.T) {
	defer func() { flowlower.ResumeMutation = 0 }()
	for _, m := range []struct {
		mut int
		c   docCase
	}{
		{flowlower.ResumeReusedNoCheckpoint, streamDocCases[0]},
		{flowlower.ResumeRunFromStart, streamDocCases[len(streamDocCases)-1]},
	} {
		flowlower.ResumeMutation = m.mut
		diffs := docDiffs(t, m.c, state.Tuning{MinRec: 1}, true)
		for _, b := range docBackends {
			caught := slices.ContainsFunc(diffs, func(diff string) bool {
				return strings.HasPrefix(diff, fmt.Sprintf("%s %s text ", m.c.name, b))
			})
			if caught != (b != Closure) {
				t.Errorf("%s: the mutant %d of the Flow lowering is caught on %s: %v", b, m.mut, m.c.name, caught)
			}
		}
	}
}

// TestDocumentRecoveryStreamInsertion checks the value of the text that a recovery pass from the
// beginning rejects: it takes the "a" of the first item with an inserted ";" and fails at "x", while
// the pass that resumes keeps the item and inserts ";" after "b".
func TestDocumentRecoveryStreamInsertion(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, streamDocCases[0].grammar)
	for _, b := range docBackends {
		d, err := prog.NewDocumentWith("", "axb", docRecovering(b, state.Tuning{}))
		if err != nil {
			t.Fatal(err)
		}
		n, err := d.Parse()
		if _, recovered := err.(value.SyntaxErrors); !recovered || !n.IsValid() {
			t.Fatalf("%s: got %s; want a value with recovered errors", b, resultJSON(n, err))
		}
		if got := n.Field("xs").Len(); got != 2 {
			t.Errorf("%s: %d items; want 2: %s", b, got, resultJSON(n, err))
		}
	}
}

// TestDocumentRecoveryStreamCost checks that the resume keeps the reuse of both passes: after an edit
// near the end of a long text, whose commit point then lies behind the edit, the strict pass reuses
// the elements before the edit from its run and evaluates a bounded number of calls, and the recovery
// pass evaluates the items after the commit point alone. The mutant that starts at the beginning
// evaluates the items before it too.
func TestDocumentRecoveryStreamCost(t *testing.T) {
	t.Parallel()
	const items = 400
	prog := mustCompile(t, "@start\nrule main = xs:item* #stream $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+")
	text := strings.Repeat("ab;", items) + "1;" + strings.Repeat("ab;", 3)
	for _, b := range docBackends {
		var evaluated [2]int
		for i, mut := range []int{0, state.PassRestartStream} {
			o := docRecovering(b, state.Tuning{PassMut: mut})
			d, err := prog.NewDocumentWith("", text, o)
			if err != nil {
				t.Fatal(err)
			}
			d.Parse()
			evaluated[i] = int(d.Stats().Recovery.Evaluated)
			at := 3 * (items - 10)
			if err := d.Edit(at, at+1, "c"); err != nil {
				t.Fatal(err)
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("", d.Text(), docRecovering(b, state.Tuning{}))); got != want {
				t.Fatalf("%s mutant %d: got %s; from scratch %s", b, mut, got, want)
			}
			if s := d.Stats().Strict; s.ResumedElements < items-12 || s.Evaluated > 20 {
				t.Errorf("%s mutant %d: the strict pass after the edit counted %+v; want its run resumed", b, mut, s)
			}
		}
		if evaluated[0] > 20 || evaluated[1] < items {
			t.Errorf("%s: the recovery pass of the first parse evaluated %d calls, that of the mutant %d; want the items after the commit point alone", b, evaluated[0], evaluated[1])
		}
	}
}

// TestDocumentRecoveryStreamUnits checks that keeping and resuming from the checkpoint counts no
// units: the first parse of a Document counts at most the units of a parse from scratch, and its
// strict pass counts what a Document without recovery counts.
func TestDocumentRecoveryStreamUnits(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no units")
	}
	t.Parallel()
	for _, c := range streamDocCases {
		prog := mustCompile(t, c.grammar)
		for _, b := range docBackends {
			for _, text := range c.texts {
				units := func(document, noRecovery bool) (n uint64) {
					o := docRecovering(b, state.Tuning{})
					o.NoRecovery, o.ComputeReport = noRecovery, &n
					if !document {
						prog.ParseWith("", text, o)
						return n
					}
					d, err := prog.NewDocumentWith("", text, o)
					if err != nil {
						t.Fatal(err)
					}
					d.Parse()
					return n
				}
				at := fmt.Sprintf("%s %s %q", c.name, b, text)
				if got, want := units(true, false), units(false, false); got > want {
					t.Errorf("%s: the first parse counted %d units; from scratch %d", at, got, want)
				}
				if _, err := prog.ParseWith("", text, docRecovering(b, state.Tuning{PassMut: state.PassNoCheckpoints})); err == nil {
					if got, want := units(true, false), units(true, true); got != want {
						t.Errorf("%s: the strict pass counted %d units; without recovery %d", at, got, want)
					}
				}
			}
		}
	}
}

// memoryStopOf returns the memory stop that a parse ended with, nil if it ended otherwise.
func memoryStopOf(err error) *runtime.LimitError {
	var stop *runtime.LimitError
	if errors.As(err, &stop) && stop.Kind == runtime.LimitMemory {
		return stop
	}
	return nil
}

// leastMemoryOf returns the least memory limit under which parse ends without a memory stop.
func leastMemoryOf(parse func(limit uint64) error) uint64 {
	lo, hi := uint64(1), uint64(1<<30)
	for lo < hi {
		if mid := lo + (hi-lo)/2; memoryStopOf(parse(mid)) != nil {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return hi
}

// TestDocumentRecoveryStreamMemory checks the memory of the checkpoint in a Document
// (spec/runtime/parsing.md#memory-limit, spec/runtime/documents.md#recovery), under the least limit
// at which the parse with recovery off ends, which only the checkpoint passes:
//   - a valid text still parses: the strict pass drops the checkpoint;
//   - a text whose strict pass then fails returns the memory stop of the recovery pass, without
//     starting that pass and without a snapshot, and drops both memos, so that the next parse
//     evaluates what the first parse of a Document does, which the mutant that keeps them does not;
//   - the mutant that leaves the checkpoint uncounted releases nothing: its recovery pass, which counts
//     the records of the strict pass's runs from its start, stops with Requested 0.
//
// The value of the repetition is built after its last element, so the count passes the limit at the
// check at the end of the strict pass.
//
// The recovery pass counts the checkpoint too: the least limit at which the parse recovers is larger,
// by at least the list of its elements, than with the checkpoint uncounted.
func TestDocumentRecoveryStreamMemory(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no memory")
	}
	t.Parallel()
	const items = 2000
	c := streamDocCases[1]
	prog := mustCompile(t, c.grammar)
	valid, invalid := "h("+ax(items)+")", "h("+ax(items)+"b"+strings.Repeat("a;", 5)+")"
	for _, b := range docBackends {
		t.Run(b.String(), func(t *testing.T) {
			t.Parallel()
			passes := 0
			options := func(limit uint64, noRecovery bool, mut state.Tuning) ParseOptions {
				mut.PassEnd = func(*state.Parser, error) { passes++ }
				o := docRecovering(b, mut)
				o.NoRecovery, o.Limits.Memory = noRecovery, limit
				return o
			}
			// first parses text as the first parse of a Document.
			first := func(text string, limit uint64, noRecovery bool, mut state.Tuning) (*document.Document, error) {
				d, err := prog.NewDocumentWith("", text, options(0, noRecovery, mut))
				if err != nil {
					t.Fatal(err)
				}
				passes = 0
				_, err = d.ParseWith(options(limit, noRecovery, mut))
				return d, err
			}
			least := func(text string, noRecovery bool, mut state.Tuning) uint64 {
				return leastMemoryOf(func(limit uint64) error {
					_, err := first(text, limit, noRecovery, mut)
					return err
				})
			}

			limit := least(valid, true, state.Tuning{})
			if _, err := first(valid, limit, false, state.Tuning{}); err != nil || passes != 1 {
				t.Errorf("valid text at limit %d: %v in %d passes, want the strict parse", limit, err, passes)
			}

			limit = least(invalid, true, state.Tuning{})
			fresh, _ := first(invalid, 0, false, state.Tuning{})
			for _, mut := range []int{0, state.DocPassStopKeepsMemos} {
				tune := state.Tuning{DocPassMut: mut}
				d, err := first(invalid, limit, false, tune)
				stop := memoryStopOf(err)
				if stop == nil || passes != 1 {
					t.Fatalf("mutant %d: invalid text at limit %d: %v in %d passes, want the memory stop after the strict pass", mut, limit, err, passes)
				}
				if stop.Limit != limit || stop.Used <= limit || stop.Requested == 0 || stop.Requested > stop.Used || stop.Used-stop.Requested > limit {
					t.Errorf("mutant %d: memory stop %+v at limit %d", mut, stop, limit)
				}
				if s := d.Stats(); s.Strict.Evaluated < items || s.Recovery != (runtime.PassStats{}) {
					t.Errorf("mutant %d: the stopped parse counted %+v, want its strict pass alone", mut, s)
				}
				d.ParseWith(options(0, false, tune))
				if dropped := d.Stats() == fresh.Stats(); dropped != (mut == 0) {
					t.Errorf("mutant %d: the parse after the stop counted %+v, the first parse of a Document %+v", mut, d.Stats(), fresh.Stats())
				}
			}
			d, err := prog.NewDocumentWith("", invalid, options(0, false, state.Tuning{}))
			if err != nil {
				t.Fatal(err)
			}
			if s, err := d.SnapshotWith(options(limit, false, state.Tuning{})); s != nil || memoryStopOf(err) == nil {
				t.Errorf("snapshot at limit %d: %v, %v; want the memory stop alone", limit, s != nil, err)
			}

			uncounted := state.Tuning{PassMut: state.PassUncountedCheckpoint}
			_, err = first(invalid, limit, false, uncounted)
			if stop := memoryStopOf(err); stop == nil || stop.Requested != 0 {
				t.Errorf("the mutant that leaves the checkpoint uncounted is not caught: %v in %d passes", err, passes)
			}
			both, without := least(invalid, false, state.Tuning{}), least(invalid, false, uncounted)
			if _, err := first(invalid, both, false, state.Tuning{}); !isRecovered(err) || passes != 2 {
				t.Errorf("at limit %d: %v in %d passes, want the recovered parse", both, err, passes)
			}
			if both < without+8*items {
				t.Errorf("least memory %d with the checkpoint, %d without", both, without)
			}
		})
	}
}

// TestDocumentRecoveryStreamUnboundVariable checks that a variable that is never rebound adds nothing to
// the memory count of a Document whose recovery pass resumes at a commit point
// (spec/runtime/parsing.md#memory-limit): the least limit at which the first parse recovers is that of
// the grammar without the variable. The recovery pass inserts tokens, so it runs another program than
// the strict pass, with an initial environment of its own; the mutant that resumes in that of the
// strict pass counts the variable.
func TestDocumentRecoveryStreamUnboundVariable(t *testing.T) {
	needsControls(t)
	t.Parallel()
	grammar := streamDocCases[0].grammar
	with, without := mustCompile(t, "var v string\n"+grammar), mustCompile(t, grammar)
	// The recovery pass needs more memory than the strict pass, as it holds the longer rest.
	text := ax(100) + "b" + strings.Repeat("a;", 3000)
	for _, b := range docBackends {
		least := func(prog *Program, mut int) uint64 {
			return leastMemoryOf(func(limit uint64) error {
				o := docRecovering(b, state.Tuning{PassMut: mut})
				o.Limits.Memory = limit
				d, err := prog.NewDocumentWith("", text, o)
				if err != nil {
					t.Fatal(err)
				}
				_, err = d.Parse()
				return err
			})
		}
		got, want := least(with, 0), least(without, 0)
		if got != want {
			t.Errorf("%s: least memory %d with a variable that is never rebound, %d without it", b, got, want)
		}
		if mut := least(with, state.PassForeignInitEnv); mut <= got {
			t.Errorf("%s: the mutant that resumes in the strict pass's environment is not caught: least memory %d, want more than %d", b, mut, got)
		}
	}
}

// strictStopOf parses d with the options o under the memory limit and returns what the strict pass
// ended with, or the memory stop of the recovery pass when the strict pass dropped the checkpoint. It
// ends without a memory stop when the strict pass fits and keeps what the recovery pass needs.
func strictStopOf(d *document.Document, o ParseOptions, limit uint64) (stop error) {
	o.Limits.Memory = limit
	ended := false
	o.Tune.PassEnd = func(p *state.Parser, err error) {
		if ended {
			return
		}
		ended, stop = true, err
		if s := p.RecoveryStop(); s != nil {
			stop = s
		}
	}
	if _, err := d.ParseWith(o); !ended {
		return err
	}
	return stop
}

// TestDocumentRecoveryStreamMemoryOrder checks that a Document whose strict pass passes the memory
// limit releases its recovery memo before the checkpoint: the least limit under which the strict pass
// keeps the checkpoint is above that of the parse with recovery off by less than the recovery memo,
// both as the parse counts them. Under that limit the mutant that keeps this memo during the strict
// pass stops.
func TestDocumentRecoveryStreamMemoryOrder(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no memory")
	}
	t.Parallel()
	const items = 1000
	// The memo keeps no result of a rule that can insert, so the items recover by a skip.
	prog := mustCompile(t, "@start\nrule main = xs:item* #stream $$\nrule item = \"a\" \";\" / (\"c\" \";\") #recover(skip=[^;]* \";\")")
	const wrong = "cz;"
	for _, b := range docBackends {
		// edited returns a Document whose recovery memo holds the items, since the error of its first
		// text is at the start, and whose text now has its error at the end.
		edited := func(noRecovery bool, mut int) (*document.Document, ParseOptions) {
			o := docRecovering(b, state.Tuning{DocPassMut: mut})
			o.NoRecovery = noRecovery
			d, err := prog.NewDocumentWith("", wrong+strings.Repeat("a;", items), o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); isRecovered(err) == noRecovery {
				t.Fatalf("%s: without recovery %v the first text returned %v", b, noRecovery, err)
			}
			if err := d.Edit(0, len(wrong), ""); err != nil {
				t.Fatal(err)
			}
			if err := d.Edit(2*items, 2*items, wrong); err != nil {
				t.Fatal(err)
			}
			return d, o
		}
		least := func(noRecovery bool) uint64 {
			return leastMemoryOf(func(limit uint64) error {
				d, o := edited(noRecovery, 0)
				return strictStopOf(d, o, limit)
			})
		}
		d, o := edited(false, state.DocPassStrictKeepsRecovery)
		memo := d.RecoveryHeldBytes()
		off, kept := least(true), least(false)
		if kept <= off || kept-off >= memo {
			t.Errorf("%s: the strict pass keeps the checkpoint from %d bytes on, with recovery off it ends from %d on; the recovery memo counts %d", b, kept, off, memo)
		}
		if held := d.RetainedBytes(); held > kept {
			t.Fatalf("%s: the caches count %d bytes, over the limit %d, so the Document drops the recovery memo before the parse", b, held, kept)
		}
		if err := strictStopOf(d, o, kept); memoryStopOf(err) == nil {
			t.Errorf("%s: the mutant that keeps the recovery memo is not caught: %v", b, err)
		}
	}
}

// TestDocumentRecoveryStreamMemoryRequested checks Requested of the memory stop of a Document whose
// strict pass dropped the checkpoint (spec/runtime/parsing.md#memory-limit): what the count rose by
// since the previous check. The caches of the Document count from the start of the parse, which checks
// the count before the strict pass runs, so they are no part of the increase. The strict memo holds the
// first half of the text.
func TestDocumentRecoveryStreamMemoryRequested(t *testing.T) {
	needsControls(t)
	t.Parallel()
	const items = 1000
	prog := mustCompile(t, streamDocCases[0].grammar)
	for _, b := range docBackends {
		edited := func() (*document.Document, ParseOptions) {
			o := docRecovering(b, state.Tuning{})
			d, err := prog.NewDocumentWith("", ax(items), o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if err := d.Edit(2*items, 2*items, ax(items)+"b"); err != nil {
				t.Fatal(err)
			}
			return d, o
		}
		limit := leastMemoryOf(func(limit uint64) error {
			d, o := edited()
			return strictStopOf(d, o, limit)
		}) - 1
		d, o := edited()
		caches := d.RetainedBytes() - d.RecoveryHeldBytes()
		if caches > limit {
			t.Fatalf("%s: the caches count %d bytes, over the limit %d, so the Document drops them before the parse", b, caches, limit)
		}
		stop := memoryStopOf(strictStopOf(d, o, limit))
		if stop == nil || stop.Requested == 0 || stop.Requested+caches > stop.Used {
			t.Errorf("%s: at limit %d the parse stopped with %+v; want an increase without the %d bytes of the caches", b, limit, stop, caches)
		}
	}
}

// TestDocumentMemoryAtStart checks that the count of a Document parse holds every cache before the
// pass runs: under a limit that the caches alone just
// fit, the parse stops for the text before it executes, so the statistics of the parse before stay.
// The stop clears the caches, here those of a long text of which an edit left one item, so the next
// parse under the limit succeeds (spec/runtime/parsing.md#memory-limit); the mutant that keeps them
// stops again. A Document with recovery stops there as well: every parse before was valid, so its
// recovery memo holds nothing that a release could give back.
func TestDocumentMemoryAtStart(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, streamDocCases[0].grammar)
	const items = 2000
	for _, b := range docBackends {
		for _, noRecovery := range []bool{true, false} {
			for _, mut := range []int{0, state.DocPassStartKeeps} {
				at := fmt.Sprintf("%s, without recovery %v, mutant %d", b, noRecovery, mut)
				o := docRecovering(b, state.Tuning{DocPassMut: mut})
				o.NoRecovery = noRecovery
				d, err := prog.NewDocumentWith("", ax(items), o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatal(err)
				}
				if err := d.Edit(2, 2*items, ""); err != nil {
					t.Fatal(err)
				}
				before, caches := d.Stats(), d.RetainedBytes()
				o.Limits.Memory = caches
				_, err = d.ParseWith(o)
				stop := memoryStopOf(err)
				if stop == nil {
					t.Errorf("%s: with caches of %d bytes the parse returned %v; want a memory stop", at, caches, err)
				}
				if stop != nil && (stop.Used <= caches || d.Stats() != before) {
					t.Errorf("%s: with caches of %d bytes the parse returned %v and counted %+v; want a stop before it executes, after %+v", at, caches, err, d.Stats(), before)
				}
				n, err := d.ParseWith(o)
				if mut != 0 {
					if memoryStopOf(err) == nil {
						t.Errorf("%s: the parse after the stop returned %v; want the mutant to stop again", at, err)
					}
					continue
				}
				if got, want := resultJSON(n, err), resultJSON(prog.ParseWith("", d.Text(), docRecovering(b, state.Tuning{}))); err != nil || got != want {
					t.Errorf("%s: the parse after the stop returned %s; from scratch %s", at, got, want)
				}
			}
		}
	}
}

// TestDocumentCancellationAtStart checks that a cancellation before a parse executes, by the check at
// its start among others, keeps the caches of a Document, with recovery enabled and without it: only a
// memory stop at that check clears them (spec/runtime/parsing.md#memory-limit). The statistics of the
// parse before stay too, and tell such a cancellation from one of a pass, which clears both memos.
func TestDocumentCancellationAtStart(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 50)
	broken := valid[:75] + "1" + valid[76:]
	for _, b := range docBackends {
		for _, noRecovery := range []bool{true, false} {
			early := 0
			for at := 1; ; at++ {
				o := docRecovering(b, state.Tuning{})
				o.NoRecovery = noRecovery
				o.Limits.Memory = 1 << 30 // so that the check at the start observes
				d, err := prog.NewDocumentWith("main", broken, o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err == nil {
					t.Fatal("the invalid text parsed")
				}
				if err := d.Edit(0, 1, "b"); err != nil {
					t.Fatal(err)
				}
				strict, before, caches := d.Memo(), d.Stats(), d.CacheStats()
				var recovery *state.MemoTable
				if !noRecovery {
					recovery = d.RecoveryMemo()
				}
				c := o
				c.Context = &pollCtx{at: at}
				if _, err := d.ParseWith(c); !errors.Is(err, context.Canceled) {
					t.Fatalf("%s, without recovery %v: canceled at poll %d the parse returned %v", b, noRecovery, at, err)
				}
				if d.Stats() != before {
					break // the pass executed
				}
				early++
				if d.Memo() != strict || !noRecovery && d.RecoveryMemo() != recovery || d.CacheStats() != caches {
					t.Errorf("%s, without recovery %v: a cancellation at poll %d, before the parse executed, left %+v of the caches %+v", b, noRecovery, at, d.CacheStats(), caches)
				}
				if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), o)); got != want {
					t.Errorf("%s, without recovery %v: after the cancellation got %s; from scratch %s", b, noRecovery, got, want)
				}
			}
			if early < 2 {
				t.Errorf("%s, without recovery %v: %d cancellations before the parse executed; want one at the start check besides the first", b, noRecovery, early)
			}
		}
	}
}

// TestDocumentStreamTopCallUnits checks that a Document of a valid text counts the same units with
// recovery enabled and without it where nested calls of a recursive start rule turn the run site of
// its #stream repetition hot (spec/runtime/parsing.md#run-sites): the call of the start rule walks a
// repetition that the Document cannot resume outside the site, and resumes the run of the others. It
// checks the first parse and one after an edit, whose values are those of a parse from scratch. The
// mutant that walks the run site without recovery is caught on every backend.
func TestDocumentStreamTopCallUnits(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build counts no units")
	}
	t.Parallel()
	const start = "@start\nrule main = (\"a\" main \"!\")? "
	// An element that could insert a token would make the repetition no run site.
	const item = " #stream $$\nrule item = \"a\" \";\"? / (\"b\" \";\") #recover(skip=[^;]* \";\")"
	for _, c := range []struct {
		name, grammar string
		resumed       bool // whether the Document can resume the repetition
	}{
		{"resumable", start + "xs:item*" + item, true},
		{"predicate in the element", "var k int = 0\n" + start + "xs:(item {k == 0})*" + item, false},
		{"variable read by the element", "var k int = 0\n" + start + "xs:zero*" + item + "\nrule zero = item {k == 0}", false},
	} {
		prog := mustCompile(t, c.grammar)
		for _, b := range docBackends {
			caught := false
			for _, text := range []string{"a", "aa", "aaaaaaaa", "aaa;aaa;b;aa"} {
				var want [2]uint64
				for i, noRecovery := range []bool{true, false, true} {
					mut := 0
					if i == 2 {
						mut = state.DocPassTopRunSite
					}
					var units uint64
					stats := new(state.HotStats)
					o := docRecovering(b, state.Tuning{RunHot: 1, MinRec: 1, Stats: stats, DocPassMut: mut})
					o.NoRecovery, o.ComputeReport = noRecovery, &units
					d, err := prog.NewDocumentWith("", text, o)
					if err != nil {
						t.Fatal(err)
					}
					for j := range want {
						if j == 1 {
							if err := d.Edit(len(text), len(text), "a;"); err != nil {
								t.Fatal(err)
							}
						}
						n, err := d.Parse()
						if err != nil {
							t.Fatalf("%s, %s, %q: %v", c.name, b, d.Text(), err)
						}
						if got, want := resultJSON(n, err), resultJSON(prog.ParseWith("", d.Text(), docRecovering(b, state.Tuning{}))); got != want {
							t.Errorf("%s, %s, %q, without recovery %v: got %s; from scratch %s", c.name, b, d.Text(), noRecovery, got, want)
						}
						if i == 0 {
							want[j] = units
						} else if mut != 0 {
							caught = caught || units != want[j]
						} else if units != want[j] {
							t.Errorf("%s, %s, %q, parse %d: %d units; without recovery %d", c.name, b, d.Text(), j+1, units, want[j])
						}
					}
					if resumed := d.Stats().ResumedElements > 0; len(text) > 2 && resumed != c.resumed {
						t.Errorf("%s, %s, %q, without recovery %v: elements resumed after the edit %v; want %v", c.name, b, text, noRecovery, resumed, c.resumed)
					}
					if hot := stats.RunHotTurns.Load() > 0; !c.resumed && len(text) > 1 && !hot {
						t.Errorf("%s, %s, %q, without recovery %v: no walk turned the run site hot", c.name, b, text, noRecovery)
					}
				}
			}
			if caught == c.resumed {
				t.Errorf("%s, %s: the mutant that walks the run site without recovery is caught: %v; want %v", c.name, b, caught, !c.resumed)
			}
		}
	}
}

// TestDocumentRecoveryResumeReach checks that a recovery pass which resumes with a string variable that the
// strict pass bound finds the results that it stores under it (state.Parser.Reach). The strict pass ends
// at the item without a digit behind it, so only the recovery pass evaluates word at the items after it,
// each of which calls word twice at its start, and three times behind the last: a later call finds the result
// of the first. The parse then
// counts no more than one from scratch, and as much again after its history is dropped. The mutant that
// takes the reach at the start of the recovery pass loses each result and evaluates word again.
func TestDocumentRecoveryResumeReach(t *testing.T) {
	needsControls(t)
	t.Parallel()
	const items = 5
	const again = items + 2 // evaluations; at the end of the text all three calls of word fail
	c := docCase{"bound by the strict pass", `var t string = ""
@start
rule main = h:[a-z] #atomic { t := text($h) } xs:item* #stream $$
rule item = word "1" / word "2" / word ";" #missing
rule word = w:[a-z] #atomic { t != text($w) }`, []string{"ha1b" + strings.Repeat("c2", items), "ka1b" + strings.Repeat("c2", items), "ka1a1b" + strings.Repeat("c2", items+1)}}
	for _, local := range []bool{false, true} {
		for _, diff := range docDiffs(t, c, state.Tuning{}, local) {
			t.Error(diff)
		}
	}
	prog := mustCompile(t, c.grammar)
	for _, b := range docBackends {
		var evaluated, units [2]uint64
		for i, mut := range []int{0, state.DocPassReachPerPass} {
			o := docRecovering(b, state.Tuning{DocPassMut: mut})
			d, err := prog.NewDocumentWith("", c.texts[0], o)
			if err != nil {
				t.Fatal(err)
			}
			for round := range 2 {
				var n uint64
				o.ComputeReport = &n
				if _, err := d.ParseWith(o); !isRecovered(err) {
					t.Fatalf("%s mutant %d: %v", b, mut, err)
				}
				if round > 0 && n != units[i] {
					t.Errorf("%s mutant %d: %d units after a drop of the history, %d in the first parse", b, mut, n, units[i])
				}
				units[i], evaluated[i] = n, uint64(d.Stats().Recovery.Evaluated)
				d.ResetHistory()
			}
		}
		var scratch uint64
		o := docRecovering(b, state.Tuning{})
		o.ComputeReport = &scratch
		if _, err := prog.ParseWith("", c.texts[0], o); !isRecovered(err) {
			t.Fatalf("%s: %v", b, err)
		}
		t.Logf("%s: %d bodies and %d units, with the reach per pass %d and %d, from scratch %d units", b, evaluated[0], units[0], evaluated[1], units[1], scratch)
		if units[0] > scratch {
			t.Errorf("%s: the first parse of a Document counts %d units, one from scratch %d", b, units[0], scratch)
		}
		if evaluated[1] != evaluated[0]+again || units[1] <= units[0] {
			t.Errorf("%s: the recovery pass evaluates %d bodies and the parse counts %d units, with the reach per pass %d and %d; want %d bodies more", b, evaluated[0], units[0], evaluated[1], units[1], again)
		}
	}
}
