package document_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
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
