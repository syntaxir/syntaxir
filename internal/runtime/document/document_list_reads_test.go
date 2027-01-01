package document_test

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/listreads"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestDocumentListReads checks the work of a read of a list in a parse of the engine's Document (package
// listreads) on every backend, and the result against that of a parse from scratch.
func TestDocumentListReads(t *testing.T) {
	if !state.DocumentShifts {
		t.Skip("this build copies the nodes of a value that an edit moved")
	}
	for _, c := range slices.Concat(listreads.Reads(), listreads.Failures()) {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			o := ParseOptions{Backend: backend}
			problems, report := c.Problems(c.Name+", "+backend.String(), func(e listreads.Edit, n, reads int) (rows [2]listreads.Row) {
				start, end := e.Span(0, n)
				replace := listreads.Replace{Start: start, End: end, Text: e.Text}
				copy(rows[:], listReadRows(t, prog, o, c.Name+", "+e.Name, listreads.Text(n, reads), []listreads.Replace{replace, replace}))
				return rows
			})
			for _, p := range problems {
				t.Error(p)
			}
			t.Log(strings.Join(report, "\n"))
		}
	}
}

// TestDocumentRepeatedFailures checks that the work of the parses of a Document in which an action fails once for each
// result of a left-recursive rule grows as their units do (listreads.RepeatSrc), on every backend.
func TestDocumentRepeatedFailures(t *testing.T) {
	if !state.DocumentShifts {
		t.Skip("this build copies the nodes of a value that an edit moved")
	}
	prog := mustCompile(t, listreads.RepeatSrc)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		problems, report := listreads.RepeatProblems(backend.String(), func(n int) []listreads.Row {
			return listReadRows(t, prog, ParseOptions{Backend: backend}, backend.String(), listreads.RepeatText(n), listreads.RepeatEdits(n))
		})
		for _, p := range problems {
			t.Error(p)
		}
		t.Log(strings.Join(report, "\n"))
	}
}

// listReadRows returns the work of the parses of a Document of text, one after each of edits, and checks the result of
// each against that of a parse from scratch.
func listReadRows(t *testing.T, prog *Program, o ParseOptions, name, text string, edits []listreads.Replace) []listreads.Row {
	t.Helper()
	d, err := prog.NewDocumentWith("main", text, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Parse(); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	rows := make([]listreads.Row, len(edits))
	for k, e := range edits {
		if err := d.Edit(e.Start, e.End, e.Text); err != nil {
			t.Fatal(err)
		}
		text = text[:e.Start] + e.Text + text[e.End:]
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		got, err := d.ParseWithCapture(o, func(p *state.Parser, _ value.Node, err error) error {
			// A parse after the first gives each node storage of its own (state.Parser.OwnValues), a chunk each.
			rows[k].Placed = p.NodeChunks
			return err
		})
		runtime.ReadMemStats(&after)
		rows[k].Bytes = int(after.TotalAlloc - before.TotalAlloc)
		want, wantErr := prog.ParseWith("main", text, o)
		rows[k].Result = resultJSON(got, err)
		if w := resultJSON(want, wantErr); rows[k].Result != w {
			t.Fatalf("%s, %d characters: the Document gives %s, a parse from scratch %s", name, len(text), rows[k].Result, w)
		}
	}
	return rows
}
