//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// readerThresholdForms are grammars whose first alternative stores a threshold entry at the start of
// the choice, passes commit points and fails. The second alternative then calls, below the commit
// point, the threshold rule tail, which counts its key at a marked start because it reads a variable. Its
// repetition has a minimum of 1 and builds a list, so tail is not covered by records.
var readerThresholdForms = []struct {
	name, src string
	inputs    []string
}{
	// The entry is stored before the commit points, which drop the bit of its start from the table.
	{"stored before the commit", `
var k string
rule main = head items:item* "!" / tail
rule head = d:("x" [a-z]*) => text($d)
rule item = "," [a-z]
rule tail = "y" { k != "z" } ([a-m] / [n-z])+
`, []string{
		"x" + strings.Repeat("a", 20) + strings.Repeat(",b", 80) + "?",
		"x" + strings.Repeat("a", 20) + strings.Repeat(",b", 700) + "?",
		"x" + strings.Repeat("a", 20) + strings.Repeat(",b", 5) + "?",
		"x" + strings.Repeat("a", 20) + strings.Repeat(",b", 80) + "!",
		"x" + strings.Repeat("a", 4) + strings.Repeat(",b", 80) + "?",
	}},
	// The evaluation that stores the entry commits past its own start, so the store comes after the
	// table dropped the position.
	{"stored after the commit", `
var k string
rule main = head "!" / tail
rule head string = "x" ("a" @error("an a"))* => "w"
rule tail = "y" { k != "z" } ([a-m] / [n-z])+
`, []string{
		"x" + strings.Repeat("a", 40) + "?",
		"x" + strings.Repeat("a", 200) + "?",
		"x" + strings.Repeat("a", 1500) + "?",
		"x" + strings.Repeat("a", 200) + "!",
		"x" + strings.Repeat("a", 4) + "?",
	}},
}

// TestReaderThresholdBelowCommit checks that the starts below a commit point that the anchors keep
// stay marked: a reader parse that drops its input gives the result and the compute units of the
// string parse, on every backend and unit.
func TestReaderThresholdBelowCommit(t *testing.T) {
	t.Parallel()
	for _, c := range readerThresholdForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, o)
					checkReaderMatchesStringRecording(t, prog, in, o, false)
				}
			})
		})
	}
}

// TestReaderThresholdBelowCommitMutant checks that the first input of each form tells a parse that
// loses the marks at its anchors (state.CommitDropAnchorMark) from the string parse, on both VMs, so
// that the forms do reach a marked start below a commit point.
func TestReaderThresholdBelowCommitMutant(t *testing.T) {
	t.Parallel()
	for _, c := range readerThresholdForms {
		prog, _ := compileReaderCommits(t, c.src, 1)
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
				t.Run(fmt.Sprintf("%s/%s/%s", c.name, b, u), func(t *testing.T) {
					var want, got uint64
					o := ParseOptions{Backend: b, Unit: u, ComputeReport: &want}
					if _, err := prog.ParseWith("main", c.inputs[0], o); err == nil {
						t.Fatal("the string parse succeeds, want a syntax error")
					}
					o.ComputeReport, o.Tune.CommitMut = &got, state.CommitDropAnchorMark
					if _, err := prog.parseShape(readerShapes[2], c.inputs[0], o); err == nil {
						t.Fatal("the reader parse succeeds, want a syntax error")
					}
					if got == want {
						t.Errorf("the parse without the marks counts %d units, as the string parse does", got)
					}
				})
			}
		}
	}
}

// TestReaderThresholdMemoForm checks that an entry stored below a commit point goes to a memo kept by
// entry, as it does in a string parse: its start is marked, by its anchor.
func TestReaderThresholdMemoForm(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, readerThresholdForms[1].src, 1)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		stats := new(state.HotStats)
		o := ParseOptions{Backend: b}
		o.Tune.Stats = stats
		if _, err := prog.parseShape(readerShapes[2], readerThresholdForms[1].inputs[1], o); err == nil {
			t.Fatalf("%s: the parse succeeds, want a syntax error", b)
		}
		if s, e, d := stats.ThresholdStores.Load(), stats.MemoByEntry.Load(), stats.MemoTurnedDense.Load(); s != 1 || e != 1 || d != 0 {
			t.Errorf("%s: %d threshold entries, %d memos kept by entry and %d turned dense, want 1, 1 and 0", b, s, e, d)
		}
	}
}
