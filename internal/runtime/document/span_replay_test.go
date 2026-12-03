//go:build !sxir_budget_controls_reference

package document_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// spanReplayGrammar ends in a literal that the text lacks, so that every parse fails at the end with the
// expectations of its farthest failure: the expectations of the replayed elements reach the error.
const spanReplayGrammar = `rule main = line* "!" $$
rule line = [a-z]+ #atomic "\n"`

// spanReplayUnits returns the compute units that the parse of d counts beyond the Document's own.
func spanReplayUnits(t *testing.T, d interface {
	ParseWithCapture(state.ParseOptions, func(*state.Parser, *value.Node, error) error) (*value.Node, error)
	ParseDefaults() state.ParseOptions
}) (units uint64, n *value.Node, err error) {
	t.Helper()
	o := d.ParseDefaults()
	o.Limits = runtime.Limits{Compute: 1 << 40}
	n, err = d.ParseWithCapture(o, func(p *state.Parser, n *value.Node, err error) error {
		if p.Control != nil {
			units = p.Control.Used - p.Control.Doc
		}
		return err
	})
	return units, n, err
}

// TestSpanReplayMatchesFreshParse holds the replay of the spans of an old run to what evaluating each
// element does: after an edit that changes the length by zero (the elements after it are shared) and by
// other amounts (they are moved), in runs shorter than, longer than and many times longer than a block of
// ReplayBlock moved elements, the Document's tree, its error and the expectations in it equal those of a parse from
// scratch; the units that its parse counts do not depend on the number of elements that it replays; and
// the elements that it replays are the ones that no new element stands for.
func TestSpanReplayMatchesFreshParse(t *testing.T) {
	edits := []struct {
		name string
		at   func(lines int) int // the offset of the edit; every line is "ab\n"
		del  int
		ins  string
		// extra is how many more elements the new text has than the old: the statistics of the parse count
		// every element of the new run that the old run supplied, whatever the replay takes in a step.
		extra int
	}{
		{"same length, middle", func(n int) int { return 3 * (n / 2) }, 1, "x", 0},
		{"longer, middle", func(n int) int { return 3 * (n / 2) }, 1, "xyz", 0},
		{"shorter, middle", func(n int) int { return 3*(n/2) + 1 }, 1, "", 0},
		{"new line, middle", func(n int) int { return 3 * (n / 2) }, 0, "zz\n", 1},
		{"line removed, middle", func(n int) int { return 3 * (n / 2) }, 3, "", 0},
		{"same length, start", func(int) int { return 0 }, 1, "x", 0},
		{"longer, start", func(int) int { return 0 }, 0, "qq\n", 1},
		{"shorter, near end", func(n int) int { return 3*n - 2 }, 1, "", 0},
		{"longer, end", func(n int) int { return 3 * n }, 0, "end\n", 1},
	}
	counts := []int{30, exec.ReplayBlock + 17, 3*exec.ReplayBlock + 5}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			prog := mustCompile(t, spanReplayGrammar)
			for _, e := range edits {
				t.Run(fmt.Sprintf("%s/%s/%s", backend, unit, e.name), func(t *testing.T) {
					var units []uint64
					for _, lines := range counts {
						o := ParseOptions{Backend: backend, Unit: unit, Expectations: true}
						d, err := prog.NewDocumentWith("main", strings.Repeat("ab\n", lines), o)
						if err != nil {
							t.Fatal(err)
						}
						d.Parse()
						old := d.Runs()
						if len(old) == 0 {
							t.Fatal("no run recorded")
						}
						at := e.at(lines)
						if err := d.Edit(at, at+e.del, e.ins); err != nil {
							t.Fatal(err)
						}
						u, n, err := spanReplayUnits(t, d)
						want, werr := prog.ParseWith("main", d.Text(), o)
						if got, w := resultJSON(n, err), resultJSON(want, werr); got != w {
							t.Fatalf("%d lines: got %s; fresh %s", lines, got, w)
						}
						if err == nil || werr == nil {
							t.Fatalf("%d lines: the parse should fail at the end: %v / %v", lines, err, werr)
						}
						st := d.Stats()
						// The totals are those of the element-wise replay, which they were before spans: two evaluations
						// (the line of the edit and the one that ends the repetition; one when a line is removed), one reuse for each other
						// element of the run and the one of the root, and one resumed element less than reused.
						evals := 2
						if e.del == 3 {
							evals = 1 // the removal of a whole line evaluates nothing before the repetition ends
						}
						if st.Evaluated != evals || st.Reused != lines+e.extra || d.Resumed() != lines+e.extra-1 {
							t.Fatalf("%d lines: %+v, resumed %d; want %d evaluated, %d reused, %d resumed", lines, st, d.Resumed(), evals, lines+e.extra, lines+e.extra-1)
						}
						units = append(units, u)
						// The record that the parse leaves is the run of the new text: its starts increase and the
						// parse that follows without an edit is the root memo.
						assertRunStarts(t, d)
					}
					for _, u := range units[1:] {
						if u != units[0] {
							t.Fatalf("the units of a reparse depend on the length of the replayed run: %v", units)
						}
					}
				})
			}
		}
	}
}

// assertRunStarts checks that no element of a recorded run but the last is empty: an empty element ends the
// repetition, evaluated or reused, so it is the last. Starts that increase strictly say it, since an empty
// element followed by another would have the same start.
func assertRunStarts(t *testing.T, d interface {
	Runs() map[state.RunKey]*state.RunRecord
}) {
	t.Helper()
	for key, rec := range d.Runs() {
		prev := -1
		for i, el := range rec.Elems.All() {
			if el.Start <= prev {
				t.Fatalf("run %v: element %d starts at %d, not after the element before it (%d)", key, i, el.Start, prev)
			}
			prev = el.Start
		}
	}
}

// TestSpanReplayEmptyElementEndsTheRun holds that a run whose element can be empty ends at the first empty
// element, which is the last of its record, and that a Document resumes such a run like a parse from scratch
// matches: the replay of a span takes its end from its last element only.
func TestSpanReplayEmptyElementEndsTheRun(t *testing.T) {
	prog := mustCompile(t, "rule main = item #repeat(20,) $$\nrule item = \"a\" / _")
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			for _, lines := range []int{40, exec.ReplayBlock + 40, 3 * exec.ReplayBlock} {
				t.Run(fmt.Sprintf("%s/%s/%d", backend, unit, lines), func(t *testing.T) {
					o := ParseOptions{Backend: backend, Unit: unit}
					d, err := prog.NewDocumentWith("main", strings.Repeat("a", lines), o)
					if err != nil {
						t.Fatal(err)
					}
					check := func() {
						t.Helper()
						got, err := d.Parse()
						want, werr := prog.ParseWith("main", d.Text(), o)
						if resultJSON(got, err) != resultJSON(want, werr) {
							t.Fatalf("got %v %v; fresh %v %v", got, err, want, werr)
						}
						assertRunStarts(t, d)
					}
					check()
					for _, ed := range []struct {
						at, del int
						ins     string
					}{{lines / 2, 0, "a"}, {lines / 3, 1, ""}, {0, 0, "aa"}, {lines - 5, 3, "a"}} {
						if err := d.Edit(ed.at, ed.at+ed.del, ed.ins); err != nil {
							t.Fatal(err)
						}
						check()
						if d.Resumed() < 10 {
							t.Fatalf("the run was not resumed: %d", d.Resumed())
						}
					}
				})
			}
		}
	}
}

// TestResumedListMatchesFreshParse holds the list that a resumed run builds to the list of a parse from
// scratch: after a chain of edits of every kind (the same length, longer, shorter, a line added, a line
// removed, at the start, the middle and the end), in runs shorter than, longer than and many times longer
// than a block of ReplayBlock, on every backend and in both units, the tree of the Document equals the fresh
// one, element by element and in order, and the lines before and after the edit were reused. The lines
// differ from each other, so a list that is out of order or misses an element is a different tree. The closure
// engine takes the reused spans of the list whole, the other backends one value at a time.
func TestResumedListMatchesFreshParse(t *testing.T) {
	prog := mustCompile(t, "rule main = lines:line* $$\nrule line = [a-z]+ \"\\n\"")
	text := func(lines int) string {
		var b strings.Builder
		for i := range lines {
			b.WriteString(strings.Repeat(string(rune('a'+i%26)), 1+i%3))
			b.WriteByte('\n')
		}
		return b.String()
	}
	type edit struct {
		at       func(text string, lines int) int
		del      int
		ins      string
		resumed  bool // the edit leaves the text valid
		reused   bool // some lines are reused
		whatItIs string
	}
	// The offsets are those of the text before each edit, found from its lines.
	lineStart := func(text string, n int) int {
		at := 0
		for range n {
			at += strings.IndexByte(text[at:], '\n') + 1
		}
		return at
	}
	chain := []edit{
		{func(s string, n int) int { return lineStart(s, n/2) }, 1, "x", true, true, "same length, middle"},
		{func(s string, n int) int { return lineStart(s, n/2) }, 0, "xyz", true, true, "longer, middle"},
		{func(s string, n int) int { return lineStart(s, n/3) + 1 }, 1, "", true, true, "shorter"},
		{func(s string, n int) int { return lineStart(s, n/4) }, 0, "new\n", true, true, "line added"},
		{func(s string, n int) int { return lineStart(s, n/2) }, 2, "", true, true, "bytes removed with the newline"},
		{func(s string, n int) int { return 0 }, 0, "q\n", true, true, "line at the start"},
		{func(s string, n int) int { return len(s) }, 0, "end\n", true, false, "line at the end"},
		{func(s string, n int) int { return lineStart(s, n/2) }, 0, "\n", false, false, "empty line fails the parse"},
	}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			// The short sizes are around the least number of elements that a Document records (16): a shorter run
			// ends as a flat list, a longer one as a chunked list that the next parse takes spans of.
			for _, lines := range []int{1, 3, 15, 16, 17, 31, 40, exec.ReplayBlock + 17, 3*exec.ReplayBlock + 5} {
				t.Run(fmt.Sprintf("%s/%s/%d", backend, unit, lines), func(t *testing.T) {
					o := ParseOptions{Backend: backend, Unit: unit}
					d, err := prog.NewDocumentWith("main", text(lines), o)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := d.Parse(); err != nil {
						t.Fatal(err)
					}
					for _, e := range chain {
						at := e.at(d.Text(), lines)
						if err := d.Edit(at, at+e.del, e.ins); err != nil {
							t.Fatal(err)
						}
						got, err := d.Parse()
						want, werr := prog.ParseWith("main", d.Text(), o)
						if g, w := resultJSON(got, err), resultJSON(want, werr); g != w {
							t.Fatalf("%s: got %.300s\nfresh %.300s", e.whatItIs, g, w)
						}
						if e.reused && lines >= 40 && d.Resumed() < 10 {
							t.Fatalf("%s: only %d lines resumed", e.whatItIs, d.Resumed())
						}
						if !e.resumed {
							// Undo the edit that broke the text, so that the chain goes on from a valid one.
							if err := d.Edit(at, at+len(e.ins), ""); err != nil {
								t.Fatal(err)
							}
						}
						assertRunStarts(t, d)
					}
				})
			}
		}
	}
}
