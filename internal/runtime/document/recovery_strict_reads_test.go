//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The tests of what the recovery pass of a Document takes from the strict memo, and of what the
// units of the two passes then keep (spec/runtime/documents.md#recovery).

// passUnits are the compute units of the passes of the last parse of a Document.
type passUnits struct{ strict, recovery uint64 }

// watch returns o with the units of each parse recorded in u.
func (u *passUnits) watch(o ParseOptions) ParseOptions {
	o.ComputeReport = new(runtime.ComputeReport) // the parse counts its units
	o.Tune.PassEnd = func(p *state.Parser, _ error) {
		n := p.Control.Used - p.Control.Doc
		if p.RecoveryPass {
			u.recovery = n - u.strict
		} else {
			*u = passUnits{strict: n}
		}
	}
	return o
}

// recoveryPair is a Document with recovery enabled beside one with recovery off, which get the same
// edits and parses.
type recoveryPair struct {
	prog              *Program
	fresh             ParseOptions // the options of a parse from scratch
	on, off           *document.Document
	onUnits, offUnits passUnits
	// evals counts, in the recovery pass of the last parse, the evaluations of each rule body by
	// rule, position and lookahead state.
	evals map[string]int
}

// newRecoveryPair returns the pair on the text, with the options o and the mutant mut for the Document
// with recovery enabled.
func newRecoveryPair(t *testing.T, prog *Program, text string, o ParseOptions, mut int) *recoveryPair {
	t.Helper()
	c := &recoveryPair{prog: prog, fresh: o}
	onOpts, offOpts := c.onUnits.watch(o), c.offUnits.watch(o)
	onOpts.Tune.DocPassMut = mut
	onOpts.Trace = func(e TraceEvent) {
		if e.Kind == TraceExit && e.Evals > 0 && state.TraceParser(e).RecoveryPass {
			c.evals[evalKey(e.Rule, e.Pos, e.Lookahead)] += e.Evals
		}
	}
	offOpts.NoRecovery = true
	var err error
	if c.on, err = prog.NewDocumentWith("", text, onOpts); err != nil {
		t.Fatal(err)
	}
	if c.off, err = prog.NewDocumentWith("", text, offOpts); err != nil {
		t.Fatal(err)
	}
	return c
}

// evalKey is a key of recoveryPair.evals.
func evalKey(rule string, pos int, lookahead bool) string {
	return fmt.Sprintf("%s@%d lookahead %v", rule, pos, lookahead)
}

// edit applies an edit to both Documents.
func (c *recoveryPair) edit(t *testing.T, start, end int, text string) {
	t.Helper()
	for _, d := range []*document.Document{c.on, c.off} {
		if err := d.Edit(start, end, text); err != nil {
			t.Fatal(err)
		}
	}
}

// parse parses both Documents and checks the results of the one with recovery against a parse from
// scratch of its text.
func (c *recoveryPair) parse(t *testing.T) {
	t.Helper()
	c.evals = map[string]int{}
	if got, want := resultJSON(c.on.Parse()), resultJSON(c.prog.ParseWith("", c.on.Text(), c.fresh)); got != want {
		t.Fatalf("after %d edits: got %s; from scratch %s", c.on.PendingEdits(), got, want)
	}
	c.off.Parse()
}

// checkBound checks what the Document with recovery promises of its last parse beside the result: its
// strict pass counts what the Document with recovery off counts, and its recovery pass evaluates a rule
// at a position at most once in each lookahead state. A rule and its value-free twin share a name in the
// trace, so a name has at most two evaluations.
func (c *recoveryPair) checkBound(t *testing.T) {
	t.Helper()
	if c.onUnits.strict != c.offUnits.strict {
		t.Errorf("the strict pass counted %d units; with recovery off %d", c.onUnits.strict, c.offUnits.strict)
	}
	for k, n := range c.evals {
		if n > 2 {
			t.Errorf("the recovery pass evaluated %s %d times", k, n)
		}
	}
}

// foundStrict lists the entries of the strict memo of d that a lookup can find, those that do not lag,
// with what a later strict pass depends on and the parse that last found them. A read by a recovery
// pass may unlink the others.
func foundStrict(d *document.Document) []string {
	var out []string
	d.Memo().EachAt(func(pos int, e *state.MemoEntry) {
		if uint32(d.PendingEdits())-e.Vgen() <= state.PendingEditLimit {
			out = append(out, fmt.Sprintf("%d rule %d ok %v end %d from %d examined %d vgen %d seen %d", pos, e.Rule, e.Ok, e.End, e.From, e.Examined, e.Vgen(), e.Seen()))
		}
	})
	slices.Sort(out)
	return out
}

// skipGrammar has a rule, k, that a recovery pass reads in the skip of item where the strict pass finds
// the entry of a, which calls k, and so does not look k up.
const skipGrammar = `rule prog = (pre / item)* $$
rule pre = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ";"
rule a = ("+" k / "-") => 1
rule k = w "_"?
rule w = [a-z]+`

// skipText recovers in its third statement, at 6, whose k is at 7 and whose ";" is at 16.
const skipText = "zz;-?;+abcdefgh%;"

// TestDocumentRecoveryReadsKeepStrictLag checks that the reads of a recovery pass do not keep a strict
// entry from lagging. Every parse but the last follows an edit of the ";" at 16, after which the strict
// pass finds item at 6 and only the recovery pass reads k at 7. After more than 128 such edits an edit of
// the "+" drops a, and the strict pass evaluates k again, as a Document with recovery off does: the
// strict passes of the two count the same units, and their memos hold the same entries, seen at the
// same parses, in no more memory with recovery on. The mutant whose reads apply the edits in place finds
// k in the last strict pass, which counts fewer units; the one whose reads stamp the entry marks it as
// seen where no strict pass found it.
func TestDocumentRecoveryReadsKeepStrictLag(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, skipGrammar)
	const edits = state.PendingEditLimit + 1
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassStrictStamps, state.DocPassStrictAdvances, state.DocPassStrictReadWrites} {
			c := newRecoveryPair(t, prog, skipText, docRecovering(b, state.Tuning{}), mut)
			units, memo := "", ""
			for i := 0; i <= edits+1; i++ {
				switch {
				case i > edits:
					c.edit(t, 6, 7, "+")
				case i > 0:
					c.edit(t, 16, 17, ";")
				}
				c.parse(t)
				if c.onUnits.strict != c.offUnits.strict && units == "" {
					units = fmt.Sprintf("parse %d: %d units; with recovery off %d", i, c.onUnits.strict, c.offUnits.strict)
				}
				got, want := foundStrict(c.on), foundStrict(c.off)
				if !slices.Equal(got, want) && memo == "" {
					memo = fmt.Sprintf("parse %d: %q; with recovery off %q", i, firstDiff(got, want), firstDiff(want, got))
				}
				if on, off := c.on.Memo().ChargedBytes(), c.off.Memo().ChargedBytes(); on > off && mut == 0 {
					t.Fatalf("%s parse %d: the strict memo counts %d bytes; with recovery off %d", b, i, on, off)
				}
			}
			if advances := mut == state.DocPassStrictAdvances || mut == state.DocPassStrictReadWrites; (units != "") != advances {
				t.Errorf("%s mutant %d: the units of the strict pass differ: %q", b, mut, units)
			}
			if (memo != "") != (mut != 0) {
				t.Errorf("%s mutant %d: the strict memos differ: %q", b, mut, memo)
			}
		}
	}
}

// TestDocumentRecoveryReadsKeepStrictMemory checks that the strict memo of a Document counts the same
// memory with recovery on and off when a recovery pass reads a strict entry on each of many lines, after
// an edit that every one of them has pending. The mutants whose reads write to the entries give each a
// record of edits, which the count shows.
func TestDocumentRecoveryReadsKeepStrictMemory(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, linesGrammar)
	text := strings.Repeat("ab\n", 1000)
	for _, b := range docBackends {
		for _, mut := range []int{0, state.DocPassStrictStamps, state.DocPassStrictAdvances} {
			c := newRecoveryPair(t, prog, text, docRecovering(b, state.Tuning{}), mut)
			c.parse(t)
			c.edit(t, 2997, 2998, "1")
			c.parse(t)
			if hits := c.on.Stats().Recovery.MemoHits; hits < 999 {
				t.Fatalf("%s mutant %d: the recovery pass read %d results", b, mut, hits)
			}
			if on, off := c.on.Memo().ChargedBytes(), c.off.Memo().ChargedBytes(); (on != off) != (mut != 0) {
				t.Errorf("%s mutant %d: the strict memo counts %d bytes; with recovery off %d", b, mut, on, off)
			}
		}
	}
}

// TestDocumentRecoveryTransitionCost pins what the edit that makes a valid text invalid costs after
// earlier edits with a parse each. The recovery pass evaluates line on every line and at the end of the
// text, where the repetition ends, and reads word from the strict memo while its entries are within 128
// edits. The strict passes before it resumed the run of lines, which finds no entry of the iterations it
// keeps, and answered the call at the end of the text with the entry of line, so with one more edit the
// entries of word at all these positions but the last line lag and the recovery pass evaluates word
// there too.
func TestDocumentRecoveryTransitionCost(t *testing.T) {
	t.Parallel()
	const lines = 300
	prog := mustCompile(t, linesGrammar)
	last := 3 * (lines - 1)
	for _, b := range docBackends {
		for _, edits := range []int{state.PendingEditLimit, state.PendingEditLimit + 1} {
			c := newRecoveryPair(t, prog, strings.Repeat("ab\n", lines), docRecovering(b, state.Tuning{}), 0)
			c.parse(t)
			for i := 1; i < edits; i++ {
				c.edit(t, last, last+1, string(rune('a'+i%2)))
				c.parse(t)
				if s := c.on.Stats(); s.Strict.ResumedElements != lines-1 || s.Recovery != (runtime.PassStats{}) {
					t.Fatalf("%s edit %d: a parse of valid text counted %+v; want %d lines resumed", b, i, s, lines-1)
				}
			}
			c.edit(t, last, last+1, "1")
			c.parse(t)
			c.checkBound(t)
			const calls = lines + 1           // of line, and of word in it: the last is at the end of the text
			evaluated, hits := 1+calls, calls // main and every line; word from the strict memo
			if edits > state.PendingEditLimit {
				// The strict pass has just stored the failure of word on the last line.
				evaluated, hits = evaluated+calls-1, 1
			}
			if s := c.on.Stats().Recovery; s.Evaluated != evaluated || s.MemoHits != hits {
				t.Errorf("%s: after %d edits the recovery pass counted %+v; want %d evaluations and %d results of the memos", b, edits, s, evaluated, hits)
			}
		}
	}
}

// TestDocumentRecoveryPartlyLaggingEntries checks a recovery pass after a strict pass that found the
// entry of a rule, a at 6, while the entry of the rule that it calls, k at 7, lags: no evaluation of a
// stores k, so the skip evaluates k inside its lookahead and again outside. An edit at 16 before each
// parse drops the results of item and stmt at 6, which read the character there, and not that of a, so
// the strict pass looks a up. The parse keeps its result, the units of its strict pass and the bound of
// one evaluation in each lookahead state.
func TestDocumentRecoveryPartlyLaggingEntries(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, skipGrammar)
	text := "zz;-?;+abcdefgh!%;" + strings.Repeat("yy;", 50)
	far := len(text) - 2
	for _, b := range docBackends {
		c := newRecoveryPair(t, prog, text, docRecovering(b, state.Tuning{}), 0)
		c.parse(t)
		c.checkBound(t)
		for i := 0; i < 99; i++ {
			c.edit(t, far, far+1, string(rune('a'+i%2)))
		}
		c.edit(t, 16, 17, "%")
		c.parse(t)
		c.checkBound(t)
		for i := 0; i < 99; i++ {
			c.edit(t, far, far+1, string(rune('c'+i%2)))
		}
		c.edit(t, 16, 17, "%")
		c.parse(t)
		c.checkBound(t)
		if in, out, a := c.evals[evalKey("k", 7, true)], c.evals[evalKey("k", 7, false)], c.evals[evalKey("a", 6, false)]; in != 1 || out != 1 || a != 0 {
			t.Errorf("%s: the recovery pass evaluated k at 7 %d times in a lookahead and %d outside, and a at 6 %d times; want 1, 1 and 0", b, in, out, a)
		}
		t.Logf("%s: units %+v", b, c.onUnits)
	}
}

// TestDocumentRecoveryHiddenWalks checks a first parse whose recovery pass answers the first statement
// from the strict memo, and so leaves out the walks that would have made the scan site of w keep
// records. The long word after the error is then walked in full in both lookahead states. The parse keeps
// its result, the units of its strict pass and the bound of one evaluation in each lookahead state, so
// that its recovery pass grows linearly with the word.
func TestDocumentRecoveryHiddenWalks(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule prog = item* $$
rule item = stmt #recover(skip=[^;]* ";")
rule stmt = &probe body => 1
rule probe = w "?" / "a" w "!"
rule body = w "?" ";" / "a" w "!" ";"
rule w = [a-z]+`)
	for _, b := range docBackends {
		o := docRecovering(b, state.Tuning{})
		o.MissingTokens = 0
		var units []uint64
		for _, n := range []int{1000, 2000, 4000} {
			c := newRecoveryPair(t, prog, strings.Repeat("a", 24)+"!;=;"+strings.Repeat("b", n)+"?;", o, 0)
			c.parse(t)
			c.checkBound(t)
			if got := c.evals[evalKey("stmt", 0, false)]; got != 0 {
				t.Errorf("%s: the recovery pass evaluated the first statement %d times; want its strict entry", b, got)
			}
			strictOnly := o
			var scratch runtime.ComputeReport
			strictOnly.NoRecovery, strictOnly.ComputeReport = true, &scratch
			prog.ParseWith("", c.on.Text(), strictOnly)
			if c.onUnits.strict > scratch.Units {
				t.Errorf("%s: the strict pass of the first parse counted %d units; from scratch %d", b, c.onUnits.strict, scratch.Units)
			}
			units = append(units, c.onUnits.recovery)
		}
		if small, large := units[1]-units[0], units[2]-units[1]; units[1] <= units[0] || large > 2*small+64 {
			t.Errorf("%s: the units of the recovery pass at 1000, 2000 and 4000 characters are %v; want linear growth", b, units)
		}
		t.Logf("%s: units of the recovery pass %v", b, units)
	}
}

// growthGrammar has two leaders at one position, s and r: each step of s grows r again, whose steps hold
// the value of big or that of alias, which is the same node. s and r reach a #recover, so the recovery
// pass evaluates them, and reads big and alias from the strict memo. Results of a growth in a Document
// are equal only when they examined the same range, so each step of r first reads the rest of the text.
const growthGrammar = `rule main = head s $$
rule head = ("a"* ":") #recover(skip=[^:]* ":")
rule s = r "!" / s "q" u? / alias
rule r = rest "?" / r ("q" / "r") / s "t" / s / big
rule rest = .+
rule u = "!" #recover(skip="?")
rule alias = big
rule big = item+
rule item = [a-z] ","`

// ownTree returns a tree equal to n that shares no node with it.
func ownTree(n *valueimpl.Node) *valueimpl.Node {
	if n == nil {
		return nil
	}
	stored, dist := valueimpl.Follow(n, 0)
	d := *nodes.D(stored)
	if elems := d.MaterializeElems(valueimpl.ShiftHeap); len(elems) > 0 {
		elems = slices.Clone(elems)
		for i, e := range elems {
			elems[i] = ownTree(e)
		}
		d = d.WithElems(elems)
	}
	if dist == 0 {
		return nodes.Ptr(d)
	}
	return valueimpl.ShiftHeap(nodes.Ptr(d), dist)
}

// TestDocumentRecoveryReadsShareGrownResults checks that every read of a strict entry under a pending
// shift gives one value for the comparison of growing results, though the value has more than 64 nodes:
// the recovery pass counts the same units and evaluations as that of a Document of the same text whose
// edit moved nothing. The control gives each read a value of its own, and the growths of r then cost
// more.
func TestDocumentRecoveryReadsShareGrownResults(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, growthGrammar)
	tail := ":" + strings.Repeat("b,", 100) + strings.Repeat("q", 8)
	for _, b := range docBackends {
		// parse returns the counts of the recovery pass after the edit of a in the text to "1".
		parse := func(text string, end int, tune state.Tuning) (uint64, runtime.PassStats) {
			c := newRecoveryPair(t, prog, text, docRecovering(b, tune), 0)
			c.parse(t)
			if c.onUnits.recovery != 0 {
				t.Fatalf("%s: %q is not valid", b, text)
			}
			shared := map[*valueimpl.Node]int{}
			c.on.Memo().EachAt(func(pos int, e *state.MemoEntry) {
				if pos == strings.Index(text, ":")+1 && e.Node != nil {
					shared[e.Node]++
				}
			})
			if n := slices.Max(append(slices.Collect(maps.Values(shared)), 0)); n < 2 {
				t.Fatalf("%s: no two strict entries share a node", b)
			}
			c.edit(t, 1, end, "1")
			c.parse(t)
			if c.on.Text() != "a1a"+tail {
				t.Fatalf("%s: the text is %q", b, c.on.Text())
			}
			return c.onUnits.recovery, c.on.Stats().Recovery
		}
		reads := 0
		units, stats := parse("aa"+tail, 1, state.Tuning{StrictRead: func(*state.MemoEntry) { reads++ }})
		if reads < 2 {
			t.Fatalf("%s: the recovery pass read %d shifted entries", b, reads)
		}
		if still, stillStats := parse("aaa"+tail, 2, state.Tuning{}); units != still || stats != stillStats {
			t.Errorf("%s: the recovery pass counted %d units and %+v; without a shift %d and %+v", b, units, stats, still, stillStats)
		}
		own, ownStats := parse("aa"+tail, 1, state.Tuning{StrictRead: func(e *state.MemoEntry) { e.Node = ownTree(e.Node) }})
		if own <= units {
			t.Errorf("%s: a value of its own for each read counted %d units, and the shared value %d; want more", b, own, units)
		}
		t.Logf("%s: %d units, %+v; with a value of its own for each read %d units, %+v", b, units, stats, own, ownStats)
	}
}
