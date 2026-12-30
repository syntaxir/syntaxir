package document_test

import (
	"context"
	"errors"
	"fmt"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the passes of a Document with recovery enabled (spec/runtime/documents.md#recovery):
// a parse runs the strict pass on the strict memo and, when it fails with a syntax error, the
// recovery pass on the recovery memo, which reads the strict memo for the pass-independent rules.
// Each parse returns what a parse from scratch of the text with the same options returns (R1 to R3
// of spec/runtime/parsing.md#strict-first-recovery), and the mutants of the two memos
// (state.Tuning.DocPassMut) are caught.

var docBackends = []Backend{Closure, Bytecode, BytecodeIterative}

// docRecovering are the options of a Document with recovery enabled.
func docRecovering(b Backend, mut state.Tuning) ParseOptions {
	return ParseOptions{Backend: b, MissingTokens: 8, Expectations: true, Tune: mut}
}

// needsControls skips the test in the reference build, where a parse under a limit, a context or a
// compute report returns state.ErrNoControls.
func needsControls(t *testing.T) {
	t.Helper()
	if !state.BudgetControlsEnabled {
		t.Skip("the reference build has no budget controls")
	}
}

// docCase is a grammar with recovery and the texts that a Document of it is edited through, in order.
type docCase struct {
	name, grammar string
	texts         []string
}

var docCases = []docCase{
	// R1: the reproductions where recovery changed the outcome of a valid input.
	{"leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = &\"(\" \"(\" #missing s / a", []string{"axw", "ax", "a", "(ax", "axw"}},
	{"skip leaders", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = \"(\" #recover(skip=s \"z\") / a", []string{"axw", "ax", "a", "axw"}},
	{"lookahead", `rule s = !("a" #recover(skip="b")) "b" $$`, []string{"b", "a", "b"}},
	{"ordered choice", `rule main = ("x" ";" #missing / "x" "y") $$`, []string{"xy", "x;", "x", "xy"}},
	{"recover takes over", `rule main = (("a" ";") #recover(skip=[^;]* ";") / "b" "c" ";") $$`, []string{"bc;", "a;", "ab;", "bc;"}},
	// R3: invalid texts between valid ones.
	{"both fail", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, []string{"a;!", "bb?", "ac", "a;!"}},
	{"inserts", `rule main = "x" ";" #missing "y" $$`, []string{"xy", "x", "xz", "x;y", "xy"}},
	{"recovers", "rule main = item* $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+", []string{"a;b;a;", "a;b;a;", "a;1;a;", "a;1;a;", "a;b;a;", "x", "a;1;a;"}},
	// An invalid text before which an edit inserts and then deletes text, so that the recovery pass
	// looks its own results up at the positions that the edits moved them to.
	{"recovers shifted", "rule main = item* $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+", []string{"ab;1;cd;", "zz;ab;1;cd;", "zz;ab;1;cd;1;", "ab;1;cd;1;", "ab;1;cd;"}},
	{"lookahead recovers", `rule main = &("a" #recover(skip="b")) "b" $$`, []string{"b", "b", "ab"}},
	{"limit", `rule main = ("x" ";" #missing)* "y" $$`, []string{"x;y", "xxxxxxxxxxy", "x;y"}},
	{"twins", strictLinkDocGrammar, []string{"cd", "xy", "x", "cdd", "xyy", "cd"}},
}

// strictLinkDocGrammar has a rule, a, that is left-recursive only through the skip of its #recover,
// so that the pass-independent rule c has another ID in the strict program than in the recovery
// program (state.Rule.StrictID).
const strictLinkDocGrammar = `
rule main = &a &c (a / c) $$
rule a = "x" #recover(skip=a "y")
rule c = "c" "d"
`

// docDiffs returns the parses of the Documents of c, one per backend, whose results differ from a
// parse from scratch of their text with the same options, and each parse also without an edit: the
// Document is created on the first text, then edited to each next one, and parsed twice after each
// edit. Each edit replaces the whole text, or, when local is set, only the runes between the prefix
// and the suffix that the two texts share, so that the entries outside the edit move with it.
func docDiffs(t *testing.T, c docCase, mut state.Tuning, local bool) []string {
	t.Helper()
	prog := mustCompile(t, c.grammar)
	var diffs []string
	for _, b := range docBackends {
		opts := docRecovering(b, mut)
		fresh := docRecovering(b, state.Tuning{})
		d, err := prog.NewDocumentWith("", c.texts[0], opts)
		if err != nil {
			t.Fatal(err)
		}
		for i, text := range c.texts {
			if i > 0 {
				from, to := []rune(d.Text()), []rune(text)
				start, end := 0, len(from)
				if local {
					for start < len(from) && start < len(to) && from[start] == to[start] {
						start++
					}
					for end > start && len(to)-(len(from)-end) > start && from[end-1] == to[len(to)-(len(from)-end)-1] {
						end--
					}
				}
				if err := d.Edit(start, end, string(to[start:len(to)-(len(from)-end)])); err != nil {
					t.Fatal(err)
				}
			}
			want := resultJSON(prog.ParseWith("", text, fresh))
			for again := 0; again < 2; again++ {
				if got := resultJSON(d.Parse()); got != want {
					diffs = append(diffs, fmt.Sprintf("%s %s text %d %q parse %d: got %s; from scratch %s", c.name, b, i, text, again, got, want))
				}
			}
		}
	}
	return diffs
}

// TestDocumentRecoveryPasses checks R1 to R3 on Documents on every backend: every parse of a Document
// with recovery enabled returns what a parse from scratch of its text returns, through valid,
// invalid and valid texts again. The mutants that run both passes on one memo or apply an edit to the
// strict memo only are caught, and so is a recovery pass that reads the strict memo under its own
// rule IDs instead of those of the strict program.
func TestDocumentRecoveryPasses(t *testing.T) {
	t.Parallel()
	for _, c := range docCases {
		for _, local := range []bool{false, true} {
			for _, diff := range docDiffs(t, c, state.Tuning{}, local) {
				t.Errorf("local edits %v: %s", local, diff)
			}
		}
	}
	for _, mut := range []state.Tuning{{DocPassMut: state.DocPassOneMemo}, {DocPassMut: state.DocPassEditStrictOnly}, {PassMut: state.PassStrictOwnID}, {PassMut: state.PassStrictRecovers}} {
		caught := false
		for _, c := range docCases {
			if len(docDiffs(t, c, mut, false)) > 0 || len(docDiffs(t, c, mut, true)) > 0 {
				caught = true
				break
			}
		}
		if !caught {
			t.Errorf("mutant %+v not caught", mut)
		}
	}
}

// linesGrammar parses lines of words, each of which recovers to the end of its line. word is
// pass-independent; line, which can recover, is not.
const linesGrammar = "rule main = line* $$\nrule line = word #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+ \"\\n\""

// TestDocumentRecoveryMemos checks the reuse on each memo: a parse without an edit reuses the root
// result of each pass, the recovery pass of a first invalid parse reads the results of word from the
// strict memo, and an edit from valid to invalid text and back is local: the strict pass reuses its
// memo and the recovery pass, after its first run, its own. The error is on the last line, since the
// strict pass stops at it and so stores nothing for the lines after it.
func TestDocumentRecoveryMemos(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 1000)
	broken := valid[:2997] + "1" + valid[2998:]
	for _, b := range docBackends {
		t.Run(b.String(), func(t *testing.T) {
			for _, mut := range []int{0, state.DocPassShareNone} {
				d, err := prog.NewDocumentWith("main", broken, docRecovering(b, state.Tuning{DocPassMut: mut}))
				if err != nil {
					t.Fatal(err)
				}
				if !d.HasRecoveryMemo() {
					t.Fatal("a Document with recovery enabled keeps no recovery memo")
				}
				check := func(what string) runtime.ParseStats {
					t.Helper()
					if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), docRecovering(b, state.Tuning{}))); got != want {
						t.Fatalf("%s: got %s; from scratch %s", what, got, want)
					}
					s := d.Stats()
					if s.Evaluated != s.Strict.Evaluated+s.Recovery.Evaluated || s.Reused != s.Strict.Reused+s.Recovery.Reused || s.MemoHits != s.Strict.MemoHits+s.Recovery.MemoHits || s.ResumedElements != s.Strict.ResumedElements+s.Recovery.ResumedElements {
						t.Fatalf("%s: the totals are not the sums of the passes: %+v", what, s)
					}
					return s
				}
				first := check("first invalid parse")
				if first.Recovery.Evaluated == 0 {
					t.Fatalf("no recovery pass: %+v", first)
				}
				if shared := first.Recovery.MemoHits >= 999; shared != (mut == 0) {
					t.Fatalf("mutant %d: the recovery pass reused %d results; a recovery pass reading the strict memo reuses word on each of the 999 lines before the error, where the strict pass stopped", mut, first.Recovery.MemoHits)
				}
				if mut != 0 {
					continue
				}
				if s := check("invalid parse without an edit"); s.Strict.Evaluated != 0 || s.Recovery.Evaluated != 0 || s.Strict.Reused != 1 || s.Recovery.Reused != 1 {
					t.Fatalf("a parse without an edit did not reuse the root result of each pass: %+v", s)
				}
				if err := d.Edit(2997, 2998, "a"); err != nil {
					t.Fatal(err)
				}
				if s := check("valid again"); s.Strict.Evaluated > 20 || s.Recovery != (runtime.PassStats{}) {
					t.Fatalf("the parse of the valid text again is not local: %+v", s)
				}
				if err := d.Edit(2997, 2998, "2"); err != nil {
					t.Fatal(err)
				}
				if s := check("invalid again"); s.Strict.Evaluated > 20 || s.Recovery.Evaluated > 20 {
					t.Fatalf("the parse of an invalid text again is not local: %+v", s)
				}
				if err := d.Edit(2997, 2998, "a"); err != nil {
					t.Fatal(err)
				}
				if s := check("valid at last"); s.Strict.Evaluated > 20 || s.Recovery != (runtime.PassStats{}) {
					t.Fatalf("the parse of the valid text at last is not local: %+v", s)
				}
			}
		})
	}
}

// TestDocumentRecoveryValidAgainCost pins what an edit from invalid text back to valid text costs
// when the error is in the middle of the text. The strict pass stops at the first error, so the
// strict memo holds nothing for the lines from it on, and the strict pass reads no other memo: the
// parse of the valid text evaluates line and word again on each of those lines, as a parse from
// scratch of them does, while it reuses the lines before the error. The recovery pass, which holds
// results for those lines, does not run on valid text. This is the cost that the design allows today;
// a design in which the strict pass reuses those results lowers it to the bound of a local edit.
func TestDocumentRecoveryValidAgainCost(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 1000)
	broken := valid[:1500] + "1" + valid[1501:]
	for _, b := range docBackends {
		d, err := prog.NewDocumentWith("main", broken, docRecovering(b, state.Tuning{}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); !isRecovered(err) {
			t.Fatalf("%s: %v", b, err)
		}
		if err := d.Edit(1500, 1501, "a"); err != nil {
			t.Fatal(err)
		}
		if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", valid, docRecovering(b, state.Tuning{}))); got != want {
			t.Fatalf("%s: got %s; from scratch %s", b, got, want)
		}
		s := d.Stats()
		if s.Recovery != (runtime.PassStats{}) {
			t.Fatalf("%s: a recovery pass ran on valid text: %+v", b, s)
		}
		// 500 lines from the error on, two rules each; a local edit evaluates at most 20.
		if s.Strict.Evaluated < 2*500 || s.Strict.Evaluated > 2*500+20 || s.Strict.ResumedElements < 499 {
			t.Fatalf("%s: the parse of the valid text again counted %+v; want the 500 lines from the error evaluated and the 500 before it resumed", b, s.Strict)
		}
	}
}

// TestDocumentRecoveryStatsMutant checks that a Document that reports the counts of its last pass as
// those of the parse is caught.
func TestDocumentRecoveryStatsMutant(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	d, err := prog.NewDocumentWith("main", "ab\n1\n", docRecovering(Closure, state.Tuning{DocPassMut: state.DocPassStatsLast}))
	if err != nil {
		t.Fatal(err)
	}
	d.Parse()
	if s := d.Stats(); s.Evaluated == s.Strict.Evaluated+s.Recovery.Evaluated {
		t.Fatalf("mutant not caught: %+v", s)
	}
}

// TestDocumentMissingReuse checks that on valid text a Document with insertion enabled reuses the
// rules that contain #missing, which its strict pass memoizes as any other rule.
func TestDocumentMissingReuse(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = line* $$\nrule line = [a-z]+ \";\" #missing \"\\n\"")
	text := strings.Repeat("ab;\n", 1000)
	for _, b := range docBackends {
		d, err := prog.NewDocumentWith("main", text, docRecovering(b, state.Tuning{}))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(2000, 2001, "c"); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if s := d.Stats(); s.Evaluated > 20 || s.Recovery != (runtime.PassStats{}) {
			t.Fatalf("%s: the parse after an edit evaluated %+v; the strict pass reuses the lines", b, s)
		}
	}
}

// TestDocumentRecoveryDropsTogether checks that whatever drops the strict memo of a Document drops the
// recovery memo with it (spec/runtime/documents.md#recovery): a reset, a batch, the edit that finds the log
// full, a memory limit that the strict memo alone passes, and an interruption of the strict pass or right
// after it. Each but the memory limit catches the mutant that leaves the recovery memo in place where the
// strict memo goes. Under a memory limit the recovery memo has gone by itself before the strict memo
// does, so the mutant changes nothing there, and only the drop is checked. The memos are compared right
// after the drop, or after the parse that made it.
func TestDocumentRecoveryDropsTogether(t *testing.T) {
	needsControls(t)
	t.Parallel()
	const grammar = "rule main = line* $$\nrule line = (word \";\" #missing \"\\n\") #recover(skip=[^\\n]* \"\\n\")\nrule word = [a-z]+"
	prog := mustCompile(t, grammar)
	text := strings.Repeat("ab;\n", 50) + "1\n" + strings.Repeat("ab;\n", 50)
	keeps := []int{state.DocPassDropKeepsRecovery}
	for _, c := range []struct {
		name string
		muts []int // the mutants that the case tells from the rule
		drop func(t *testing.T, d *document.Document, o ParseOptions)
	}{
		{"reset", keeps, func(t *testing.T, d *document.Document, o ParseOptions) { d.ResetHistory() }},
		{"batch", keeps, func(t *testing.T, d *document.Document, o ParseOptions) {
			if err := d.EditBatch(d.Version(), input.TextEdit{Start: 0, End: 1, Text: "b"}, input.TextEdit{Start: 4, End: 5, Text: "b"}); err != nil {
				t.Fatal(err)
			}
		}},
		{"full log", keeps, func(t *testing.T, d *document.Document, o ParseOptions) {
			for range 1<<16 + 1 {
				if err := d.Edit(0, 1, "a"); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{"memory limit", nil, func(t *testing.T, d *document.Document, o ParseOptions) {
			o.Limits.Memory = d.RetainedBytes() / 4
			d.ParseWith(o)
		}},
		{"interruption", keeps, func(t *testing.T, d *document.Document, o ParseOptions) {
			if err := d.Edit(0, 1, "b"); err != nil {
				t.Fatal(err)
			}
			o.Limits.Compute = 1
			if _, err := d.ParseWith(o); !isLimit(err, runtime.LimitCompute) {
				t.Fatalf("got %v; want a compute limit", err)
			}
		}},
		{"interruption before the recovery pass", keeps, func(t *testing.T, d *document.Document, o ParseOptions) {
			if err := d.Edit(0, 1, "b"); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o.Context = ctx
			o.Tune.PassEnd = func(*state.Parser, error) { cancel() }
			if _, err := d.ParseWith(o); !errors.Is(err, context.Canceled) {
				t.Fatalf("got %v; want the cancellation", err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, b := range docBackends {
				for _, mut := range append([]int{0}, c.muts...) {
					o := docRecovering(b, state.Tuning{DocPassMut: mut})
					d, err := prog.NewDocumentWith("main", text, o)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := d.Parse(); !isRecovered(err) {
						t.Fatalf("%s: %v", b, err)
					}
					strict, recovery := d.Memo(), d.RecoveryMemo()
					if cs := d.CacheStats(); cs.Strict.LiveMemoEntries == 0 || cs.Recovery.LiveMemoEntries == 0 {
						t.Fatalf("%s: before the drop the cache is %+v", b, cs)
					}
					c.drop(t, d, o)
					if d.Memo() == strict {
						t.Fatalf("%s mutant %d: the strict memo stayed", b, mut)
					}
					if dropped := d.RecoveryMemo() != recovery; dropped != (mut == 0) {
						t.Errorf("%s mutant %d: the recovery memo went with the strict memo: %v", b, mut, dropped)
					}
					if mut != 0 {
						continue
					}
					if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), docRecovering(b, state.Tuning{}))); got != want {
						t.Errorf("%s: after the drop got %s; from scratch %s", b, got, want)
					}
				}
			}
		})
	}
}

// TestDocumentRecoveryDropsAlone checks that a drop of the recovery memo alone keeps the strict memo with
// its entries and the edit log (spec/runtime/documents.md#recovery), where the missing-token limit stops
// a recovery pass and where the memory limit needs the room before a parse. In both, edits before the
// kept entries change their positions and no pass has moved the entries by those edits when the
// recovery memo goes. The lengths of the inserted lines differ from those of the others, so an entry that
// missed an edit is at no line. The next strict pass reuses the entries all the same and returns what a
// parse from scratch returns. The mutant that clears the edit log with the recovery memo is caught.
func TestDocumentRecoveryDropsAlone(t *testing.T) {
	needsControls(t)
	t.Parallel()
	edit := func(t *testing.T, d *document.Document, start, end int, text string) {
		t.Helper()
		if err := d.Edit(start, end, text); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, grammar, text string
		// drop makes the drop of the recovery memo alone and leaves a valid text that the strict pass
		// of the last parse, whose options it returns, has to parse.
		drop func(t *testing.T, d *document.Document, o ParseOptions) ParseOptions
	}{
		// The strict pass of the second parse fails in the first line, so it moves none of the entries
		// after the lines that the edit inserts.
		{"missing-token limit", "rule main = line* $$\nrule line = word \";\" #missing \"\\n\"\nrule word = [a-z]+", strings.Repeat("ab;\n", 300), func(t *testing.T, d *document.Document, o ParseOptions) ParseOptions {
			edit(t, d, 0, 0, strings.Repeat("abcd\n", 10)) // ten insertions, more than the limit of 8
			if _, err := d.ParseWith(o); isRecovered(err) || err == nil {
				t.Fatalf("got %v; want the error of the strict pass", err)
			}
			edit(t, d, 0, 50, strings.Repeat("abcd;\n", 10))
			return o
		}},
		{"memory limit", linesGrammar, strings.Repeat("ab\n", 299) + "1b\n", func(t *testing.T, d *document.Document, o ParseOptions) ParseOptions {
			edit(t, d, 897, 898, "a")
			edit(t, d, 0, 0, "abc\n")
			o.Limits.Memory = d.RetainedBytes() - 1
			return o
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, c.grammar)
			for _, b := range docBackends {
				for _, mut := range []int{0, state.DocPassRecoveryDropsLog} {
					o := docRecovering(b, state.Tuning{DocPassMut: mut})
					d, err := prog.NewDocumentWith("main", c.text, o)
					if err != nil {
						t.Fatal(err)
					}
					d.Parse()
					strict, recovery := d.Memo(), d.RecoveryMemo()
					got := func() (got string) {
						defer func() {
							if x := recover(); x != nil {
								got = fmt.Sprintf("panic: %v", x)
							}
						}()
						return resultJSON(d.ParseWith(c.drop(t, d, o)))
					}()
					want := resultJSON(prog.ParseWith("main", d.Text(), docRecovering(b, state.Tuning{})))
					if mut != 0 {
						if got == want && d.Stats().Strict.Evaluated < 100 {
							t.Errorf("%s: the mutant that clears the edit log is not caught", b)
						}
						continue
					}
					if got != want {
						t.Errorf("%s: after the drop got %s; from scratch %s", b, got, want)
					}
					if d.Memo() != strict || d.RecoveryMemo() == recovery {
						t.Errorf("%s: strict memo kept %v, recovery memo dropped %v", b, d.Memo() == strict, d.RecoveryMemo() != recovery)
					}
					if s := d.Stats().Strict; s.Evaluated >= 100 || s.Reused == 0 {
						t.Errorf("%s: the strict pass after the drop counted %+v; want its entries reused", b, s)
					}
				}
			}
		})
	}
}

// TestDocumentRecoveryDropsGatherNothing checks that recovery passes which start from an empty recovery
// memo beside a strict memo that stays keep no storage of one another
// (spec/runtime/documents.md#retained-storage). Each round changes one line, lets the missing-token limit
// stop a recovery pass, which drops the recovery memo alone, and then completes one, which builds its
// values in chunks from an empty memo and from results of the strict memo. Once each line has been changed,
// the live heap stays where it is over as many rounds again, but for the edit log, which grows by 24 bytes an
// edit up to its bound. By then the Document also holds at most a few times what a new Document of its text
// holds after one parse. A whole text kept for each changed line, about 2 MB in all, passes that limit: the
// text stays shorter than state.DocumentPieceMinSize, so the text of a word is a part of the whole text and
// not of a piece. The control, a Document whose passes with entries take their values from chunks too, passes
// both limits.
func TestDocumentRecoveryDropsGatherNothing(t *testing.T) {
	const lines, rounds = 500, 1000
	const line = "abcdef;\n"
	prog := mustCompile(t, "rule main = line* $$\nrule line = word \";\" #missing \"\\n\"\nrule word = [a-z]+ #atomic")
	live := func() uint64 {
		goruntime.GC()
		goruntime.GC()
		var m goruntime.MemStats
		goruntime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	for _, b := range []Backend{Closure, Bytecode} {
		run := func(share bool) (first, last, fresh uint64) {
			base := live()
			d, err := prog.NewDocumentWith("main", strings.Repeat(line, lines)+"ab\n", docRecovering(b, state.Tuning{ShareChunks: share}))
			if err != nil {
				t.Fatal(err)
			}
			end := len(line) * lines // of the valid lines
			if n := end + 30; n >= state.DocumentPieceMinSize {
				t.Fatalf("the text has up to %d positions; want a text that is not held in pieces", n)
			}
			edit := func(start, end int, text string) {
				if err := d.Edit(start, end, text); err != nil {
					t.Fatal(err)
				}
			}
			for i := range rounds {
				at := len(line) * (i * 7 % lines)
				edit(at, at+1, "z")
				edit(end, end+3, strings.Repeat("ab\n", 10))
				if _, err := d.Parse(); isRecovered(err) || err == nil {
					t.Fatalf("%s round %d: got %v; want the error of the strict pass", b, i, err)
				}
				edit(end, end+30, "ab\n")
				if _, err := d.Parse(); !isRecovered(err) {
					t.Fatalf("%s round %d: got %v; want a recovered error", b, i, err)
				}
				if s := d.Stats(); i > 0 && s.Strict.Evaluated >= lines {
					t.Fatalf("%s round %d: the strict pass evaluated %+v; the strict memo is gone", b, i, s.Strict)
				}
				if i == lines-1 {
					first = live()
					first -= min(base, first)
				}
			}
			last = live()
			last -= min(base, last)
			text := d.Text()
			goruntime.KeepAlive(d)
			d = nil
			base = live()
			if d, err = prog.NewDocumentWith("main", text, docRecovering(b, state.Tuning{ShareChunks: share})); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); !isRecovered(err) {
				t.Fatalf("%s: a new Document: got %v; want a recovered error", b, err)
			}
			fresh = live()
			fresh -= min(base, fresh)
			goruntime.KeepAlive(d)
			return first, last, fresh
		}
		const slack = 256 << 10 // the edit log grows by 36 KB, and its array may have room for more
		first, last, fresh := run(false)
		t.Logf("%s: %d KB after %d rounds, %d KB after %d, %d KB in a new Document", b, first>>10, lines, last>>10, rounds, fresh>>10)
		if last > first+slack {
			t.Errorf("%s: %d KB after %d rounds, %d KB after %d", b, last>>10, rounds, first>>10, lines)
		}
		if last > 3*fresh+slack {
			t.Errorf("%s: %d KB after %d rounds, %d KB in a new Document of the same text; want at most 3 times that", b, last>>10, rounds, fresh>>10)
		}
		_, control, _ := run(true)
		t.Logf("%s, control: %d KB after %d rounds", b, control>>10, rounds)
		if control <= last+slack || control <= 3*fresh+slack {
			t.Errorf("%s: the control holds %d KB after %d rounds, the Document %d KB, a new Document %d KB; want more than both limits", b, control>>10, rounds, last>>10, fresh>>10)
		}
	}
}

// TestDocumentRecoverySnapshotsGatherNothing checks that snapshots do not keep the texts of the revisions
// that recovery passes from scratch parsed (Document.newPassParser). Each round changes one line without
// moving another and takes a snapshot of a text that recovers. In the first two cases no rule keeps a result
// for a later recovery pass, so each starts from an empty memo and the text of the changed line is a part of
// the text of that revision; with drops, the missing-token limit also stops a recovery pass in each round. In
// the last case a line keeps its result, and a parse between the drop and the snapshot is the pass from
// scratch: the pass of the snapshot takes the lines from the memo which that parse filled. The strict pass
// fails on the first line there and holds none of the others. The caller keeps the last snapshot alone, whose
// records the next one could take over. The mutant that lets it do so passes the limit.
func TestDocumentRecoverySnapshotsGatherNothing(t *testing.T) {
	const lines, rounds = 1000, 600
	inserting := mustCompile(t, "rule main = line* $$\nrule line = [a-z]+ #atomic \";\" #missing \"\\n\"")
	keeping := mustCompile(t, "rule main = line* stop* $$\nrule line = ([a-z]+ #atomic \";\" \"\\n\") #recover(skip=[^\\n]* \"\\n\")\nrule stop = \".\" \"!\" #missing")
	type sequence struct {
		name       string
		prog       *Program
		head, tail string // the text before and after the lines
		stopped    string // the tail with which the missing-token limit stops the recovery pass, if any
		parse      bool   // a parse comes before the snapshot
	}
	sequences := []sequence{
		{"drops", inserting, "", "ab\n", strings.Repeat("ab\n", 10), false},
		{"no drops", inserting, "", "ab\n", "", false},
		{"drops and a parse", keeping, "1;\n", ".", strings.Repeat(".", 10), true},
	}
	live := func() uint64 {
		goruntime.GC()
		goruntime.GC()
		var m goruntime.MemStats
		goruntime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	for _, b := range []Backend{Closure, Bytecode} {
		run := func(s sequence, mut int) (first, last uint64) {
			base := live()
			d, err := s.prog.NewDocumentWith("main", s.head+strings.Repeat("ab;\n", lines)+s.tail, docRecovering(b, state.Tuning{DocPassMut: mut}))
			if err != nil {
				t.Fatal(err)
			}
			end := len(s.head) + 4*lines // of the lines
			edit := func(start, end int, text string) {
				if err := d.Edit(start, end, text); err != nil {
					t.Fatal(err)
				}
			}
			var kept *document.Snapshot
			for i := range rounds {
				at := len(s.head) + 4*(i*7%lines)
				edit(at, at+1, "z")
				if s.stopped != "" {
					edit(end, end+len(s.tail), s.stopped)
					if _, err := d.Parse(); isRecovered(err) || err == nil {
						t.Fatalf("%s, %s, round %d: got %v; want the error of the strict pass", b, s.name, i, err)
					}
					edit(end, end+len(s.stopped), s.tail)
				}
				if s.parse {
					if _, err := d.Parse(); !isRecovered(err) {
						t.Fatalf("%s, %s, round %d: got %v; want a recovered error", b, s.name, i, err)
					}
					if n := d.Stats().Recovery.Evaluated; n < lines {
						t.Fatalf("%s, %s, round %d: the recovery pass of the parse evaluated %d rules; want every line", b, s.name, i, n)
					}
				}
				previous := kept // alive until the next one is taken, as change notifications keep it
				if kept, err = d.SnapshotWith(docRecovering(b, state.Tuning{DocPassMut: mut})); !isRecovered(err) || kept == nil {
					t.Fatalf("%s, %s, round %d: got %v; want a snapshot with a recovered error", b, s.name, i, err)
				}
				if n := d.Stats().Recovery.Evaluated; s.parse && n >= lines {
					t.Fatalf("%s, %s, round %d: the recovery pass of the snapshot evaluated %d rules; want the lines from the memo", b, s.name, i, n)
				}
				goruntime.KeepAlive(previous)
				if i == 0 {
					first = live()
					first -= min(base, first)
				}
			}
			last = live()
			last -= min(base, last)
			goruntime.KeepAlive(d)
			goruntime.KeepAlive(kept)
			return first, last
		}
		limit := func(first uint64) uint64 { return first + first/2 + 256<<10 }
		for _, s := range sequences {
			first, last := run(s, 0)
			t.Logf("%s, %s: %d KB after the first round, %d KB after %d", b, s.name, first>>10, last>>10, rounds)
			if last > limit(first) {
				t.Errorf("%s, %s: %d KB after %d rounds, %d KB after the first", b, s.name, last>>10, rounds, first>>10)
			}
			first, last = run(s, state.DocPassScratchShares)
			t.Logf("%s, %s, mutant: %d KB after the first round, %d KB after %d", b, s.name, first>>10, last>>10, rounds)
			if document.SnapshotSharingEnabled && last <= limit(first) {
				t.Errorf("%s, %s: the mutant holds %d KB after %d rounds, %d KB after the first; want more than the limit", b, s.name, last>>10, rounds, first>>10)
			}
		}
	}
}

// TestDocumentRecoveryInterruption checks that an interruption in either pass drops both memos, which
// the mutant that drops only the memo of the interrupted pass does not.
func TestDocumentRecoveryInterruption(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 200)
	broken := valid[:300] + "1" + valid[301:]
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassAbortKeepsOther} {
			opts := docRecovering(b, state.Tuning{DocPassMut: mut})
			d, err := prog.NewDocumentWith("main", broken, opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); !isRecovered(err) {
				t.Fatalf("%s: %v", b, err)
			}
			// Interrupt the recovery pass: the strict pass reuses its root result and the recovery
			// pass, after an edit inside a recovered line, evaluates more than the limit lets it.
			if err := d.Edit(300, 301, "2"); err != nil {
				t.Fatal(err)
			}
			strict := d.Memo()
			o := opts
			o.Limits.Compute = 1
			if _, err := d.ParseWith(o); !isLimit(err, runtime.LimitCompute) {
				t.Fatalf("%s: got %v; want a compute limit", b, err)
			}
			dropped := d.Memo() != strict && d.CacheStats().LiveMemoEntries == 0
			if dropped != (mut == 0) {
				t.Errorf("%s mutant %d: both memos dropped %v, cache %+v", b, mut, dropped, d.CacheStats())
			}
			if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), docRecovering(b, state.Tuning{}))); got != want {
				t.Fatalf("%s: after the interruption got %s; from scratch %s", b, got, want)
			}
		}
	}
}

func isLimit(err error, kind runtime.LimitKind) bool {
	var e *runtime.LimitError
	return errors.As(err, &e) && e.Kind == kind
}

func isRecovered(err error) bool {
	var errs value.SyntaxErrors
	return errors.As(err, &errs)
}

// TestDocumentRecoveryMemory checks the memory of a Document with recovery enabled: the memos are
// counted apart in CacheStats, the bytes it retains are the sum of both memos, and the strict pass of
// a parse under a memory limit counts the recovery memo, which it releases before a memory stop, and
// which the mutant that leaves the other memo out does not count.
func TestDocumentRecoveryMemory(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:450] + "1" + valid[451:]
	d, err := prog.NewDocumentWith("main", broken, docRecovering(Closure, state.Tuning{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(); !isRecovered(err) {
		t.Fatal(err)
	}
	cs := d.CacheStats()
	if cs.Strict.LiveMemoEntries == 0 || cs.Recovery.LiveMemoEntries == 0 || cs.LiveMemoEntries != cs.Strict.LiveMemoEntries+cs.Recovery.LiveMemoEntries || cs.EstimatedBytes < cs.Strict.EstimatedBytes+cs.Recovery.EstimatedBytes {
		t.Fatalf("cache stats %+v", cs)
	}
	if r := d.RetainedBytes(); r < d.Memo().ChargedBytes()+d.RecoveryMemo().ChargedBytes() {
		t.Fatalf("retained %d < strict %d + recovery %d", r, d.Memo().ChargedBytes(), d.RecoveryMemo().ChargedBytes())
	}
	// Under a memory limit, the strict pass after an edit that makes the text valid counts the
	// recovery memo too, and releases it rather than stop: some limit makes it release that memo,
	// which the mutant that leaves the memo out never counts, and so keeps.
	outcome := func(mut int, limit uint64) (error, int) {
		d, err := prog.NewDocumentWith("main", broken, docRecovering(Closure, state.Tuning{DocPassMut: mut}))
		if err != nil {
			t.Fatal(err)
		}
		d.Parse()
		if err := d.Edit(450, 451, "a"); err != nil {
			t.Fatal(err)
		}
		o := docRecovering(Closure, state.Tuning{DocPassMut: mut})
		o.Limits.Memory = limit
		_, err = d.ParseWith(o)
		return err, d.CacheStats().Recovery.LiveMemoEntries
	}
	base := d.RetainedBytes()
	caught := false
	for limit := base; limit < 4*base && !caught; limit += base / 256 {
		got, released := outcome(0, limit)
		mutant, kept := outcome(state.DocPassMemoryOwnOnly, limit)
		caught = got == nil && released == 0 && mutant == nil && kept > 0
	}
	if !caught {
		t.Error("the mutant that leaves the other memo out of the memory of a pass is not caught")
	}
}

// TestDocumentWithoutRecovery checks that a strict-only Document (WithoutRecovery, fixed at
// construction) and one without recovery enabled keep only one memo, and that a strict-only one
// returns the strict error and rejects a parse that turns recovery on.
func TestDocumentWithoutRecovery(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	o := docRecovering(Closure, state.Tuning{})
	o.NoRecovery = true
	d, err := prog.NewDocumentWith("main", "ab\n1\n", o)
	if err != nil {
		t.Fatal(err)
	}
	if d.HasRecoveryMemo() {
		t.Fatal("a strict-only Document keeps a recovery memo")
	}
	want := resultJSON(prog.ParseWith("main", "ab\n1\n", o))
	if got := resultJSON(d.Parse()); got != want {
		t.Fatalf("got %s; want %s", got, want)
	}
	if _, err := d.ParseWith(docRecovering(Closure, state.Tuning{})); err == nil {
		t.Fatal("a strict-only Document turned recovery on")
	}
	plain := mustCompile(t, `rule main = "a"+ $$`)
	pd, err := plain.NewDocumentWith("main", "aa", docRecovering(Closure, state.Tuning{}))
	if err != nil {
		t.Fatal(err)
	}
	if pd.HasRecoveryMemo() {
		t.Fatal("a Document without recovery enabled keeps a recovery memo")
	}
	if _, err := pd.Parse(); err != nil {
		t.Fatal(err)
	}
	if s := pd.Stats(); s.Strict.Evaluated != s.Evaluated || s.Recovery != (runtime.PassStats{}) {
		t.Fatalf("the one pass of a Document without recovery is not its strict pass: %+v", s)
	}
}

// TestDocumentRecoveryLimitKeepsStrict checks that a recovery pass that the missing-token limit stops
// returns the strict error and drops the recovery memo alone: a later edit reuses the strict memo,
// which the mutant that drops both memos does not.
func TestDocumentRecoveryLimitKeepsStrict(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = line* $$\nrule line = [a-z]+ \";\" #missing \"\\n\"")
	valid := strings.Repeat("ab;\n", 1000)
	text := valid + strings.Repeat("ab\n", 10) // ten insertions, more than the limit of 8
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassLimitDropsBoth} {
			d, err := prog.NewDocumentWith("main", text, docRecovering(b, state.Tuning{DocPassMut: mut}))
			if err != nil {
				t.Fatal(err)
			}
			strict := resultJSON(prog.ParseWith("main", text, ParseOptions{Backend: b, Expectations: true, NoRecovery: true}))
			if got := resultJSON(d.Parse()); got != strict {
				t.Fatalf("%s: a recovery pass stopped at the limit returned %s; want the strict error %s", b, got, strict)
			}
			if cs := d.CacheStats(); (cs.Strict.LiveMemoEntries > 0) != (mut == 0) || cs.Recovery.LiveMemoEntries != 0 {
				t.Fatalf("%s mutant %d: after the stop the cache is %+v", b, mut, d.CacheStats())
			}
			if err := d.Edit(len(valid), len(text), strings.Repeat("ab;\n", 10)); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err != nil {
				t.Fatal(err)
			}
			if local := d.Stats().Strict.Evaluated < 200; local != (mut == 0) {
				t.Errorf("%s mutant %d: the parse after the edit evaluated %+v", b, mut, d.Stats())
			}
		}
	}
}

// TestDocumentRecoveryStreamTop checks that the strict pass of a Document with recovery enabled
// evaluates the top call of a start rule with #stream when the strict memo holds a failure for it,
// while the calls inside it reuse the memo, and reuses a success, which the mutant that reuses the
// failure too does not.
func TestDocumentRecoveryStreamTop(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = item* #stream $$\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+")
	valid := strings.Repeat("ab;", 100)
	broken := valid[:150] + "1" + valid[151:]
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassStreamTopHit} {
			for _, text := range []string{valid, broken} {
				d, err := prog.NewDocumentWith("main", text, docRecovering(b, state.Tuning{DocPassMut: mut}))
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 2; i++ {
					if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", text, docRecovering(b, state.Tuning{}))); got != want {
						t.Fatalf("%s mutant %d: got %s; from scratch %s", b, mut, got, want)
					}
				}
				s := d.Stats().Strict
				if text == valid {
					if s.Evaluated != 0 || s.Reused != 1 {
						t.Errorf("%s mutant %d: the parse of the valid text without an edit counted %+v; want the success of the top call reused", b, mut, s)
					}
					continue
				}
				if evaluated := s.Evaluated >= 1 && s.Evaluated < 10 && s.Reused > 0; evaluated != (mut == 0) {
					t.Errorf("%s mutant %d: the parse of the invalid text without an edit counted %+v; want the top call evaluated and its items reused", b, mut, s)
				}
			}
		}
	}
}

// TestDocumentRecoveryMemoryRelease checks that a Document whose caches pass its memory limit
// releases its recovery memo first: after an edit that makes the text valid, a parse under a limit
// just below what the Document retains keeps its strict memo and recovery on, and a later recovery
// pass reads the strict memo. The mutant that drops both memos is caught. The error is on the last
// line, so that the strict memo already holds the lines before it and the parse of the valid text
// adds few entries to it.
func TestDocumentRecoveryMemoryRelease(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:897] + "1" + valid[898:]
	for _, mut := range []int{0, state.DocPassReleaseBoth} {
		opts := docRecovering(Closure, state.Tuning{DocPassMut: mut})
		d, err := prog.NewDocumentWith("main", broken, opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); !isRecovered(err) {
			t.Fatal(err)
		}
		if err := d.Edit(897, 898, "a"); err != nil {
			t.Fatal(err)
		}
		strict := d.Memo()
		o := opts
		o.Limits.Memory = d.RetainedBytes() - 1
		if _, err := d.ParseWith(o); err != nil && (mut == 0 || !isLimit(err, runtime.LimitMemory)) {
			t.Fatalf("mutant %d: the valid text under the limit: %v", mut, err)
		}
		cs := d.CacheStats()
		if kept := d.Memo() == strict && cs.Strict.LiveMemoEntries > 0 && cs.Recovery.LiveMemoEntries == 0; kept != (mut == 0) {
			t.Fatalf("mutant %d: strict memo kept and recovery memo released %v, cache %+v", mut, kept, cs)
		}
		if !d.HasRecoveryMemo() {
			t.Fatal("releasing the recovery memo turned recovery off")
		}
		if err := d.Edit(897, 898, "1"); err != nil {
			t.Fatal(err)
		}
		if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", broken, docRecovering(Closure, state.Tuning{}))); got != want {
			t.Fatalf("mutant %d: after the release got %s; from scratch %s", mut, got, want)
		}
		if mut == 0 && d.Stats().Recovery.MemoHits == 0 {
			t.Fatalf("the recovery pass after the release read nothing from the strict memo: %+v", d.Stats())
		}
	}
}

// TestDocumentRecoveryMemoryReleaseOrder checks which memos a Document drops when its caches pass the
// memory limit before a parse (spec/runtime/parsing.md#memory-limit): the recovery memo first, and
// the strict memo only when it alone still passes the limit, as a Document without recovery drops
// its one memo. After an edit that makes the text valid, under the limit that the caches without the
// recovery memo just fit and under one byte less, the parse has the outcome and the strict pass
// the counts of the parse without recovery, which keeps its memo under the first limit alone and so
// counts fewer units there. The mutant that drops both memos at once is caught.
func TestDocumentRecoveryMemoryReleaseOrder(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:897] + "1" + valid[898:]
	for _, b := range docBackends {
		var units uint64 // of the last parse
		// parse returns the outcome and the strict counts of the parse of the valid text, after a
		// parse of the invalid one, under the limit limit(retained), and the bytes retained before it.
		parse := func(noRecovery bool, mut int, limit func(retained uint64) uint64) (outcome string, strict runtime.PassStats, retained uint64) {
			o := docRecovering(b, state.Tuning{DocPassMut: mut})
			o.NoRecovery = noRecovery
			d, err := prog.NewDocumentWith("main", broken, o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err == nil {
				t.Fatal("the invalid text parsed")
			}
			if err := d.Edit(897, 898, "a"); err != nil {
				t.Fatal(err)
			}
			retained = d.RetainedBytes()
			o.Limits.Memory, o.ComputeReport = limit(retained), &units
			outcome = resultJSON(d.ParseWith(o))
			return outcome, d.Stats().Strict, retained
		}
		var counted [2]uint64
		for less := range uint64(2) {
			want, counts, alone := parse(true, 0, func(retained uint64) uint64 { return retained - less })
			counted[less] = units
			for _, mut := range []int{0, state.DocPassReleaseBoth} {
				got, strict, both := parse(false, mut, func(uint64) uint64 { return alone - less })
				if both <= alone {
					t.Fatalf("%s: the caches of both memos hold %d bytes, those of the strict memo %d", b, both, alone)
				}
				// Under the smaller limit the mutant drops what the rule drops.
				if same := got == want && strict == counts; same != (mut == 0 || less == 1) {
					t.Errorf("%s mutant %d, %d bytes less than the strict caches: got %s, strict pass %+v; without recovery %s, %+v", b, mut, less, got, strict, want, counts)
				}
			}
		}
		if counted[0] >= counted[1] {
			t.Errorf("%s: without recovery the parse counted %d units with its memo and %d after the drop; want fewer with it", b, counted[0], counted[1])
		}
	}
}

// TestDocumentRecoveryReleaseKeepsStrictCount checks that a strict pass which releases the recovery memo
// counts its own caches as a Document without recovery does, also after it took the record of the run
// of lines that it resumes: from the limit that the strict caches just fit upwards, the two Documents
// stop at the same check with the same count, or both parse the valid text.
func TestDocumentRecoveryReleaseKeepsStrictCount(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:897] + "1" + valid[898:]
	running, parsed := 0, 0 // the stops after the pass counted units, and the parses that ended
	for _, b := range docBackends {
		var units uint64
		parse := func(noRecovery bool, limit func(retained uint64) uint64) (string, runtime.PassStats, uint64) {
			o := docRecovering(b, state.Tuning{})
			o.NoRecovery = noRecovery
			d, err := prog.NewDocumentWith("main", broken, o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); err == nil {
				t.Fatal("the invalid text parsed")
			}
			if err := d.Edit(897, 898, "a"); err != nil {
				t.Fatal(err)
			}
			retained := d.RetainedBytes()
			o.Limits.Memory, o.ComputeReport = limit(retained), &units
			n, err := d.ParseWith(o)
			switch {
			case err == nil:
				parsed++
			case units > 0:
				running++
			}
			return resultJSON(n, err), d.Stats().Strict, retained
		}
		for more := uint64(0); more <= 48<<10; more += 1 << 10 {
			want, counts, alone := parse(true, func(retained uint64) uint64 { return retained + more })
			wantUnits := units
			got, strict, _ := parse(false, func(uint64) uint64 { return alone + more })
			if got != want || strict != counts || units != wantUnits {
				t.Errorf("%s, %d bytes more than the strict caches: got %s, strict pass %+v, %d units; without recovery %s, %+v, %d", b, more, got, strict, units, want, counts, wantUnits)
			}
		}
	}
	if running == 0 || parsed == 0 {
		t.Errorf("%d parses stopped while they ran and %d ended; want some of each", running, parsed)
	}
}

// TestDocumentRecoveryStreamTopShort checks that the strict pass of a Document with recovery enabled
// evaluates the top call of a start rule with #stream whose stored success ends before the end of the
// input, which the parse then expects, rather than reusing it, which the mutant does.
func TestDocumentRecoveryStreamTopShort(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = item* #stream\nrule item = (word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+")
	text := strings.Repeat("ab;", 100) + "1"
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassStreamTopShort} {
			d, err := prog.NewDocumentWith("main", text, docRecovering(b, state.Tuning{DocPassMut: mut}))
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", text, docRecovering(b, state.Tuning{}))); got != want {
					t.Fatalf("%s mutant %d: got %s; from scratch %s", b, mut, got, want)
				}
			}
			s := d.Stats().Strict
			if evaluated := s.Evaluated >= 1 && s.Evaluated < 10 && s.Reused > 0; evaluated != (mut == 0) {
				t.Errorf("%s mutant %d: the parse without an edit counted %+v; want the top call evaluated and its items reused", b, mut, s)
			}
		}
	}
}

// docUnitDiffs returns the first parses of Documents of the texts of the docCases, on every backend,
// with the Tuning mut, that count more units than a parse from scratch of their text
// (spec/runtime/documents.md#recovery).
func docUnitDiffs(t *testing.T, mut state.Tuning) []string {
	t.Helper()
	var diffs []string
	for _, c := range docCases {
		prog := mustCompile(t, c.grammar)
		for _, b := range docBackends {
			for _, text := range c.texts {
				var got, want uint64
				o := docRecovering(b, mut)
				o.ComputeReport = &got
				d, err := prog.NewDocumentWith("", text, o)
				if err != nil {
					t.Fatal(err)
				}
				_, derr := d.Parse()
				f := docRecovering(b, state.Tuning{})
				f.ComputeReport = &want
				_, err = prog.ParseWith("", text, f)
				if got > want {
					diffs = append(diffs, fmt.Sprintf("%s %s %q: the first parse counted %d units (%v); from scratch %d (%v)", c.name, b, text, got, derr, want, err))
				}
			}
		}
	}
	return diffs
}

// TestDocumentRecoveryUnits checks that the first parse of a Document with recovery enabled counts at
// most the units of a parse from scratch of each text of the docCases, on every backend: its recovery
// pass, when it fails, builds and counts no final error. The mutant that builds it is caught. The
// specification promises the comparison of the strict pass alone; that of the recovery pass holds for
// these texts, and TestDocumentRecoveryHiddenWalks has one where it is not promised.
func TestDocumentRecoveryUnits(t *testing.T) {
	needsControls(t)
	t.Parallel()
	for _, diff := range docUnitDiffs(t, state.Tuning{}) {
		t.Error(diff)
	}
	if len(docUnitDiffs(t, state.Tuning{PassMut: state.PassRecoveryErrorBuilt})) == 0 {
		t.Error("the mutant that builds the error of a failed recovery pass is not caught")
	}
}

// TestDocumentRecoveryStrictRelease checks that the strict pass of a Document with recovery enabled
// releases the recovery memo before it reports a memory stop: on a valid text that a strict-only
// Document parses under a memory limit, below which it stops, a Document with recovery enabled
// completes too, although its strict memo grown by the parse and its recovery memo together pass the
// limit, and keeps recovery on. The mutant that keeps the recovery memo and stops is caught.
func TestDocumentRecoveryStrictRelease(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 300)
	broken := valid[:450] + "1" + valid[451:]
	// doc returns a Document parsed on the invalid text, so that both memos hold entries, then edited
	// to a valid text twice as long, and its options.
	doc := func(noRecovery bool, mut int) (*document.Document, ParseOptions) {
		o := docRecovering(Closure, state.Tuning{DocPassMut: mut})
		o.NoRecovery = noRecovery
		d, err := prog.NewDocumentWith("main", broken, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err == nil {
			t.Fatal("the invalid text parsed")
		}
		if err := d.Edit(450, 451, "a"); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(900, 900, valid); err != nil {
			t.Fatal(err)
		}
		return d, o
	}
	parse := func(noRecovery bool, mut int, limit uint64) (*document.Document, error) {
		d, o := doc(noRecovery, mut)
		o.Limits.Memory = limit
		_, err := d.ParseWith(o)
		return d, err
	}
	// The least limit under which the strict-only Document completes.
	lo, hi := uint64(1), uint64(1<<30)
	for lo < hi {
		if mid := lo + (hi-lo)/2; func() bool { _, err := parse(true, 0, mid); return err == nil }() {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if d, _ := doc(false, 0); d.RetainedBytes() > lo {
		t.Fatalf("the caches, %d bytes, pass the limit %d before the parse; the test needs them within it", d.RetainedBytes(), lo)
	}
	d, err := parse(false, 0, lo)
	if err != nil {
		t.Fatalf("under the limit %d of the strict-only Document: %v", lo, err)
	}
	if !d.HasRecoveryMemo() || d.CacheStats().Recovery.LiveMemoEntries != 0 || d.CacheStats().Strict.LiveMemoEntries == 0 {
		t.Fatalf("after the release: recovery memo %v, cache %+v", d.HasRecoveryMemo(), d.CacheStats())
	}
	if _, err := parse(false, state.DocPassStrictKeepsRecovery, lo); !isLimit(err, runtime.LimitMemory) {
		t.Errorf("the mutant that keeps the recovery memo in the strict pass is not caught: %v", err)
	}
	// Recovery stays on: an invalid text after the release recovers as a parse from scratch does.
	if err := d.Edit(450, 451, "1"); err != nil {
		t.Fatal(err)
	}
	if got, want := resultJSON(d.Parse()), resultJSON(prog.ParseWith("main", d.Text(), docRecovering(Closure, state.Tuning{}))); got != want {
		t.Fatalf("after the release got %s; from scratch %s", got, want)
	}
}

// TestDocumentRecoveryDefaultBudget checks that the default compute limit caps each pass of a Document
// with recovery enabled on its own, as it does in a batch parse: on an invalid text whose strict and
// recovery passes each spend less than the default and together more, the first parse of a Document
// returns what the parse from scratch returns. The mutant that gives both passes one default is
// caught.
func TestDocumentRecoveryDefaultBudget(t *testing.T) {
	needsControls(t)
	t.Parallel()
	text := strings.Repeat("a\n", 599) + "1\n"
	budget := max(uint64(1<<20), uint64(1024*len(text))) // the default of the text
	for k := 300; k <= 1500; k += 100 {
		g := "rule main = line* $$\nrule line = (" + strings.Repeat("&[a-z] ", k) + "[a-z] \"\\n\") #recover(skip=[^\\n]* \"\\n\")"
		prog := mustCompile(t, g)
		var strict, total uint64
		so := docRecovering(Closure, state.Tuning{})
		so.NoRecovery, so.ComputeReport = true, &strict
		prog.ParseWith("main", text, so)
		fo := docRecovering(Closure, state.Tuning{})
		fo.ComputeReport = &total
		want := resultJSON(prog.ParseWith("main", text, fo))
		if strict > budget || total-strict > budget || total <= budget {
			continue
		}
		t.Logf("%d lookaheads: strict pass %d units, both %d, default %d", k, strict, total, budget)
		for _, mut := range []int{0, state.PassRecoveryOneBudget} {
			d, err := prog.NewDocumentWith("main", text, docRecovering(Closure, state.Tuning{PassMut: mut}))
			if err != nil {
				t.Fatal(err)
			}
			n, err := d.Parse()
			if mut == 0 {
				if got := resultJSON(n, err); got != want {
					t.Errorf("got %s; from scratch %s", got, want)
				}
			} else if !isLimit(err, runtime.LimitCompute) {
				t.Errorf("the mutant that gives both passes one default is not caught: %v", err)
			}
		}
		return
	}
	t.Fatal("no grammar has passes that each fit the default and together pass it")
}

// TestDocumentRecoveryLimitError checks that a default compute limit that stops the recovery pass of a
// Document reports the default budget and the units of that pass alone, as in a batch parse, in its first
// parse and in one after an edit, whose passes also do work that only a Document does and that counts
// in neither, and that an explicit limit reports the units of both passes.
func TestDocumentRecoveryLimitError(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, "rule main = c* end d* $$\nrule c = "+strings.Repeat("&[a-z] ", 600)+"[a-z]\n"+
		"rule end = \".\" #recover(skip=\"!\")\nrule d = "+strings.Repeat("&[a-z] ", 4000)+"[a-z]")
	text := strings.Repeat("a", 300) + "!" + strings.Repeat("a", 700)
	const small = "ab.c"
	budget := max(uint64(1<<20), uint64(1024*len(text))) // the default of the text
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		var strict uint64
		so := docRecovering(b, state.Tuning{})
		so.NoRecovery, so.ComputeReport = true, &strict
		prog.ParseWith("main", text, so)
		if strict < 100_000 || strict > budget {
			t.Fatalf("%v: the strict pass spends %d units, the default is %d", b, strict, budget)
		}
		for _, first := range []string{text, small} {
			for _, explicit := range []uint64{0, strict + budget/2} {
				o := docRecovering(b, state.Tuning{})
				o.Limits.Compute = explicit
				d, err := prog.NewDocumentWith("main", first, o)
				if err != nil {
					t.Fatal(err)
				}
				if first != text {
					if _, err := d.Parse(); err != nil {
						t.Fatal(err)
					}
					if err := d.Edit(0, len(first), text); err != nil {
						t.Fatal(err)
					}
				}
				limit := budget
				if explicit != 0 {
					limit = explicit
				}
				_, err = d.Parse()
				var le *runtime.LimitError
				if !errors.As(err, &le) || le.Kind != runtime.LimitCompute {
					t.Errorf("%v, limit %d: %v, want a compute limit", b, explicit, err)
				} else if le.Limit != limit || le.Used <= limit || le.Used-limit >= strict/2 {
					t.Errorf("%v, edited %v: limit %d, used %d, want the limit %d and a use just past it; the strict pass spent %d", b, first != text, le.Limit, le.Used, limit, strict)
				}
			}
		}
	}
}

// pollCtx is a context that is canceled from its at-th poll on, which counts the polls in n.
type pollCtx struct{ n, at int }

var pollDone = make(chan struct{})

func (c *pollCtx) Deadline() (time.Time, bool) { return time.Time{}, false }
func (c *pollCtx) Done() <-chan struct{}       { return pollDone }
func (c *pollCtx) Value(any) any               { return nil }
func (c *pollCtx) Err() error {
	if c.n++; c.n >= c.at {
		return context.Canceled
	}
	return nil
}

// statsLosses returns the cancellations at each poll of a parse without an edit of a Document with
// recovery enabled, with the Tuning mut, that stop the parse before its execution, so that it keeps
// its memos, and lose the statistics of the last parse. It fails the test if no cancellation stops
// a parse after its first poll and before its execution.
func statsLosses(t *testing.T, mut state.Tuning) []string {
	t.Helper()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 50)
	broken := valid[:75] + "1" + valid[76:]
	var losses []string
	setup := 0 // cancellations after the first poll and before the execution
	for at := 1; ; at++ {
		o := docRecovering(Closure, mut)
		d, err := prog.NewDocumentWith("main", broken, o)
		if err != nil {
			t.Fatal(err)
		}
		d.Parse()
		stats, cache := d.Stats(), d.CacheStats()
		o.Context = &pollCtx{at: at}
		if _, err := d.ParseWith(o); !errors.Is(err, context.Canceled) {
			break
		}
		if d.CacheStats() != cache {
			continue // the execution started
		}
		if at > 1 {
			setup++
		}
		if d.Stats() != stats {
			losses = append(losses, fmt.Sprintf("canceled at poll %d before the execution: statistics %+v; before %+v", at, d.Stats(), stats))
		}
	}
	if setup == 0 {
		t.Fatal("no cancellation stops a parse in its setup")
	}
	return losses
}

// TestDocumentRecoveryStatsBeforeExecution checks that a cancellation of a Document parse before its
// execution starts, in its setup, keeps the last statistics with the memos
// (spec/runtime/documents.md#interruption). The mutant that clears them before the setup is caught.
func TestDocumentRecoveryStatsBeforeExecution(t *testing.T) {
	needsControls(t)
	t.Parallel()
	for _, loss := range statsLosses(t, state.Tuning{}) {
		t.Error(loss)
	}
	if len(statsLosses(t, state.Tuning{DocPassMut: state.DocPassStatsBeforeSetup})) == 0 {
		t.Error("the mutant that clears the statistics before the setup is not caught")
	}
}

// betweenKeeps returns the cancellations at each poll of the first parse of a Document with recovery
// enabled on an invalid text, with the Tuning mut, that leave memo entries. It fails the test if no
// cancellation stops the parse between its strict and its recovery pass: after a strict pass that
// counted what the strict pass of the parse without a cancellation counts, and before any count of
// its recovery pass.
func betweenKeeps(t *testing.T, mut state.Tuning) []string {
	t.Helper()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 50)
	broken := valid[:75] + "1" + valid[76:]
	ref, err := prog.NewDocumentWith("main", broken, docRecovering(Closure, mut))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ref.Parse(); !isRecovered(err) {
		t.Fatal(err)
	}
	strict := ref.Stats().Strict // the counts of a complete strict pass
	var kept []string
	between := 0
	for at := 1; ; at++ {
		o := docRecovering(Closure, mut)
		d, err := prog.NewDocumentWith("main", broken, o)
		if err != nil {
			t.Fatal(err)
		}
		o.Context = &pollCtx{at: at}
		if _, err := d.ParseWith(o); !errors.Is(err, context.Canceled) {
			break
		}
		if s := d.Stats(); s.Strict == strict && s.Recovery == (runtime.PassStats{}) {
			between++
		}
		if cs := d.CacheStats(); cs.LiveMemoEntries != 0 || cs.RepetitionElements != 0 {
			kept = append(kept, fmt.Sprintf("canceled at poll %d: cache %+v, statistics %+v", at, cs, d.Stats()))
		}
	}
	if between == 0 {
		t.Fatal("no cancellation stops the parse between its passes")
	}
	return kept
}

// TestDocumentRecoveryInterruptionBetween checks that a cancellation between the strict pass of a
// Document parse and the execution of its recovery pass, in the setup of that pass, clears both
// memos, as an interruption in either pass does (spec/runtime/documents.md#recovery). The mutant
// that keeps them is caught.
func TestDocumentRecoveryInterruptionBetween(t *testing.T) {
	needsControls(t)
	t.Parallel()
	for _, k := range betweenKeeps(t, state.Tuning{}) {
		t.Error(k)
	}
	if len(betweenKeeps(t, state.Tuning{DocPassMut: state.DocPassBetweenKeeps})) == 0 {
		t.Error("the mutant that keeps the memos between the passes is not caught")
	}
}

// TestDocumentRecoveryStrictStorage checks that the recovery pass of a Document keeps counted the
// storage of the strict pass's values, which the strict memo that it reads keeps reachable, as the
// hand-off of a batch parse does: the memory count at the start of the recovery pass holds it on
// every backend, and no first parse completes under a limit below what it holds while its recovery
// pass runs. The mutant that leaves that storage out completes under such a limit.
func TestDocumentRecoveryStrictStorage(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	text := strings.Repeat("ab\n", 2000) + "1\n"
	for _, b := range docBackends {
		var on, off state.HandoffStats
		for _, c := range []struct {
			mut   int
			stats *state.HandoffStats
		}{{0, &on}, {state.DocPassStrictUncounted, &off}} {
			o := docRecovering(b, state.Tuning{DocPassMut: c.mut, Handoff: c.stats})
			o.Limits.Memory = 1 << 30
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); !isRecovered(err) {
				t.Fatalf("%s: %v", b, err)
			}
		}
		t.Logf("%s: memory at the end of the strict pass and the start of the recovery pass %d and %d; without the strict storage %d", b, on.Strict, on.Recovery, off.Recovery)
		if on.Recovery <= off.Recovery {
			t.Errorf("%s: the storage of the strict pass is not counted: %d bytes at the start of the recovery pass, %d without it", b, on.Recovery, off.Recovery)
		}
	}
	// least returns the least limit under which the first parse of a Document with the mutant mut
	// completes.
	least := func(mut int) uint64 {
		lo, hi := uint64(1), uint64(1<<30)
		for lo < hi {
			mid := lo + (hi-lo)/2
			o := docRecovering(Closure, state.Tuning{DocPassMut: mut})
			o.Limits.Memory = mid
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Parse(); isRecovered(err) {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return lo
	}
	if got, mutant := least(0), least(state.DocPassStrictUncounted); mutant >= got {
		t.Errorf("the mutant completes from the limit %d, and the parse from %d; the mutant holds the strict storage uncounted, so it completes under a lower limit", mutant, got)
	} else {
		t.Logf("the parse completes from the limit %d; the mutant, which holds more than its limit, from %d", got, mutant)
	}
}

// TestDocumentRecoveryCaptureRelease checks that a Document with recovery enabled releases its
// recovery memo before a memory stop also while it captures the snapshot of a parse that its strict
// pass decides: under the greatest limit at which a Document that never releases the recovery memo
// stops, the snapshot of a valid text completes, as that of a strict-only Document does. The mutant
// that keeps the recovery memo after the strict pass is caught.
//
// The lines are pass-independent, so the recovery memo holds only the few entries of the rules that
// recover, and an edit of the last line leaves the strict pass little to evaluate: the capture of the
// whole tree, not the strict pass, reaches the limit.
func TestDocumentRecoveryCaptureRelease(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, "rule main = (line / bad)* $$\nrule line = [a-z]+ \"\\n\"\nrule bad = \"#\" #recover(skip=[^\\n]* \"\\n\")")
	broken := strings.Repeat("abababab\n", 300) + "1\n"
	// doc returns a Document parsed on the invalid text, so that both memos hold entries, then edited
	// to a valid text, and its options.
	doc := func(noRecovery bool, mut int) (*document.Document, ParseOptions) {
		o := docRecovering(Closure, state.Tuning{DocPassMut: mut})
		o.NoRecovery = noRecovery
		d, err := prog.NewDocumentWith("main", broken, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err == nil {
			t.Fatal("the invalid text parsed")
		}
		if !noRecovery && d.CacheStats().Recovery.LiveMemoEntries == 0 {
			t.Fatal("the recovery memo is empty")
		}
		if err := d.Edit(2700, 2701, "a"); err != nil {
			t.Fatal(err)
		}
		return d, o
	}
	snapshot := func(noRecovery bool, mut int, limit uint64) (*document.Document, error) {
		d, o := doc(noRecovery, mut)
		o.Limits.Memory = limit
		_, err := d.SnapshotWith(o)
		return d, err
	}
	d, _ := doc(false, 0)
	lo, hi := d.RetainedBytes(), uint64(1<<30) // the caches are within every limit tried
	for lo < hi {
		mid := lo + (hi-lo)/2
		if _, err := snapshot(false, state.DocPassStrictKeepsRecovery, mid); err == nil {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	limit := lo - 1
	if limit < d.RetainedBytes() {
		t.Fatalf("the caches, %d bytes, pass the limit %d before the parse; the test needs them within it", d.RetainedBytes(), limit)
	}
	if _, err := snapshot(true, 0, limit); err != nil {
		t.Fatalf("under the limit %d the strict-only Document stops: %v", limit, err)
	}
	d, err := snapshot(false, 0, limit)
	if err != nil {
		t.Fatalf("under the limit %d, which the strict-only Document fits: %v", limit, err)
	}
	if !d.HasRecoveryMemo() || d.CacheStats().Strict.LiveMemoEntries == 0 {
		t.Fatalf("after the snapshot: recovery memo %v, cache %+v", d.HasRecoveryMemo(), d.CacheStats())
	}
	if _, err := snapshot(false, state.DocPassCaptureKeepsRecovery, limit); !isLimit(err, runtime.LimitMemory) {
		t.Errorf("the mutant that keeps the recovery memo after the strict pass is not caught: %v", err)
	}
}

// strictMemoState lists the entries of the strict memo of d with what a later strict pass depends
// on: the position, the result, the examined range, the edits the entry accounts for and the
// parse that last found it.
func strictMemoState(d interface{ Memo() *state.MemoTable }) []string {
	var out []string
	d.Memo().EachAt(func(pos int, e *state.MemoEntry) {
		out = append(out, fmt.Sprintf("%d rule %d ok %v end %d from %d examined %d vgen %d seen %d", pos, e.Rule, e.Ok, e.End, e.From, e.Examined, e.Vgen(), e.Seen()))
	})
	slices.Sort(out)
	return out
}

// TestDocumentRecoveryStrictReadOnly checks that the recovery pass of a Document reads the strict
// memo without changing it: after each parse, the strict memo holds the entries, the lags and the
// seen marks that the memo of a Document with recovery off holds after the same edits and parses,
// and the strict pass counts what that Document counts. The first parse is of valid text, so the
// recovery memo is empty when an edit on the last line makes the text invalid, and the recovery
// pass reads the strict entries of word on every line, each with the edit pending, which the strict
// pass does not look up. The mutants whose reads stamp those entries, apply the edit to them in place,
// or both, are caught.
func TestDocumentRecoveryStrictReadOnly(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	valid := strings.Repeat("ab\n", 100)
	edits := []string{"1", "2", "a", "1"}
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassStrictReadWrites, state.DocPassStrictStamps, state.DocPassStrictAdvances} {
			on, err := prog.NewDocumentWith("main", valid, docRecovering(b, state.Tuning{DocPassMut: mut}))
			if err != nil {
				t.Fatal(err)
			}
			offOpts := docRecovering(b, state.Tuning{})
			offOpts.NoRecovery = true
			off, err := prog.NewDocumentWith("main", valid, offOpts)
			if err != nil {
				t.Fatal(err)
			}
			differs := ""
			for i := 0; i <= len(edits) && differs == ""; i++ {
				if i > 0 {
					if err := on.Edit(297, 298, edits[i-1]); err != nil {
						t.Fatal(err)
					}
					if err := off.Edit(297, 298, edits[i-1]); err != nil {
						t.Fatal(err)
					}
				}
				if got, want := resultJSON(on.Parse()), resultJSON(prog.ParseWith("main", on.Text(), docRecovering(b, state.Tuning{}))); got != want {
					t.Fatalf("%s mutant %d parse %d: got %s; from scratch %s", b, mut, i, got, want)
				}
				off.Parse()
				s, o := on.Stats().Strict, off.Stats()
				if s.Evaluated != o.Evaluated || s.Reused != o.Reused || s.MemoHits != o.MemoHits || s.ResumedElements != o.ResumedElements {
					differs = fmt.Sprintf("parse %d: the strict pass counted %+v; with recovery off %+v", i, s, o)
				} else if got, want := strictMemoState(on), strictMemoState(off); !slices.Equal(got, want) {
					differs = fmt.Sprintf("parse %d: the strict memo holds %d entries %v; with recovery off %d %v", i, len(got), firstDiff(got, want), len(want), firstDiff(want, got))
				}
			}
			if (differs != "") != (mut != 0) {
				t.Errorf("%s mutant %d: the strict memo differs from that of a Document with recovery off: %q", b, mut, differs)
			}
		}
	}
}

// firstDiff returns the first element of a that b does not hold at the same index, or "" if none.
func firstDiff(a, b []string) string {
	for i, x := range a {
		if i >= len(b) || b[i] != x {
			return x
		}
	}
	return ""
}

// TestDocumentRecoveryAssignments checks that an assignment of the recovery pass is never one of the
// strict pass: after an edit that changes the string that name binds, the recovery pass does not take
// the strict result of body under the string bound before, which the mutant that numbers the
// assignments of each pass apart takes.
func TestDocumentRecoveryAssignments(t *testing.T) {
	t.Parallel()
	c := docCase{"assignments", `var t string = ""
rule main = line* $$
rule line = (n:name { t := text($n) } "=" body ";") #recover(skip=[^;]* ";")
rule name = [a-z]
rule body = w:[a-z] { text($w) == t }`, []string{"b=b;", "a=b;", "b=b;", "a=b;c=c;", "a=a;c=b;"}}
	for _, diff := range docDiffs(t, c, state.Tuning{}, true) {
		t.Error(diff)
	}
	// The strict pass ends in the first line, so that the strict memo still holds the result of the
	// second body under the string that the first parse bound, by its second assignment as the recovery
	// pass of the second parse binds another.
	c.name, c.texts = "assignments after the error", []string{"a=a;b=b;", "a=1;c=b;"}
	for _, diff := range docDiffs(t, c, state.Tuning{}, true) {
		t.Error(diff)
	}
	if len(docDiffs(t, c, state.Tuning{DocPassMut: state.DocPassStampsApart}, true)) == 0 {
		t.Error("the mutant that numbers the assignments of each pass apart is not caught")
	}
}

// TestDocumentRecoveryStackApart checks that a strict pass does not count the stack of repetition
// values that a recovery pass grew. The first text is long and fails on its first line, so only the
// recovery pass gathers its lines; the text after the edit is short and valid. Under the least limit at
// which a Document with recovery off parses it and keeps its memo, one with recovery on does too.
func TestDocumentRecoveryStackApart(t *testing.T) {
	needsControls(t)
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	broken := "1\n" + strings.Repeat("ab\n", 5000)
	parse := func(noRecovery bool, limit uint64) (kept bool, err error) {
		o := docRecovering(Closure, state.Tuning{})
		o.NoRecovery = noRecovery
		d, err := prog.NewDocumentWith("main", broken, o)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err == nil {
			t.Fatal("the invalid text parsed")
		}
		if err := d.Edit(0, len(broken), "ab\n"); err != nil {
			t.Fatal(err)
		}
		memo := d.Memo()
		o.Limits.Memory = limit
		_, err = d.ParseWith(o)
		return d.Memo() == memo, err
	}
	lo, hi := uint64(1), uint64(1<<30)
	for lo < hi {
		mid := lo + (hi-lo)/2
		if kept, err := parse(true, mid); err == nil && kept {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	if kept, err := parse(false, lo); err != nil || !kept {
		t.Errorf("under the limit %d of the Document with recovery off: error %v, strict memo kept %v", lo, err, kept)
	}
}
