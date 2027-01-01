package document_test

import (
	"runtime"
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
	for _, c := range listreads.Reads() {
		prog := mustCompile(t, c.Src)
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			o := ParseOptions{Backend: backend}
			problems, report := listreads.Problems(c.Name+", "+backend.String(), func(e listreads.Edit, n, reads int) (rows [2]listreads.Row) {
				text := listreads.Text(n, reads)
				d, err := prog.NewDocumentWith("main", text, o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatalf("%s: %v", c.Name, err)
				}
				for k := range rows {
					start, end := e.Span(0, n)
					if err := d.Edit(start, end, e.Text); err != nil {
						t.Fatal(err)
					}
					text = text[:start] + e.Text + text[end:]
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
						t.Fatalf("%s, %s, %d elements: the Document gives %s, a parse from scratch %s", c.Name, e.Name, n, rows[k].Result, w)
					}
				}
				return rows
			})
			for _, p := range problems {
				t.Error(p)
			}
			t.Log(strings.Join(report, "\n"))
		}
	}
}
