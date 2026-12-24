package document_test

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// shiftedEdits are the edits of the sessions over "b" and then the elements: insertions before the
// list, which shift it by 1 and then by 3, and a deletion that brings it back to 2.
var shiftedEdits = []struct {
	start, end int
	text       string
}{{0, 0, "b"}, {0, 0, "bb"}, {0, 1, ""}}

// TestDocumentShiftedReadsMatchFromScratch checks that the reads of a list that a Document reuses under
// a shift give the values of a parse from scratch of the edited text, on every backend of the engine:
// each element read stands at the distance of the list.
func TestDocumentShiftedReadsMatchFromScratch(t *testing.T) {
	prog := mustCompile(t, codegentest.ShiftedReadsGrammar)
	text := "b" + strings.Repeat("x", 40)
	var first []string
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			got := shiftedSession(t, prog, backend, text)
			if first == nil {
				first = got
			}
			for i, g := range got {
				if g != first[i] {
					t.Errorf("parse %d differs from the closure engine's:\n%s\nwant\n%s", i, g, first[i])
				}
			}
		})
	}
}

// shiftedSession parses text in a Document, applies shiftedEdits with a parse after each, and returns
// the values of the parses as JSON. Each parse after an edit must reuse ws and agree with a parse from
// scratch of its text.
func shiftedSession(t *testing.T, prog *Program, backend Backend, text string) []string {
	t.Helper()
	opts := ParseOptions{Backend: backend}
	d, err := prog.NewDocumentWith("main", text, opts)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := 0; ; i++ {
		v, err := d.Parse()
		if err != nil {
			t.Fatalf("parse %d: %v", i, err)
		}
		got, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := prog.ParseWith("main", d.Text(), opts)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(fresh)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("parse %d of %q: the Document gives\n%s\nwant the parse from scratch\n%s", i, d.Text(), got, want)
		}
		if i > 0 && d.Stats().Reused == 0 {
			t.Fatalf("parse %d reused nothing, so no read is under a shift", i)
		}
		out = append(out, string(got))
		if i == len(shiftedEdits) {
			return out
		}
		e := shiftedEdits[i]
		if err := d.Edit(e.start, e.end, e.text); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDocumentShiftedReadsBounded checks the work of the reads of a list that a Document reuses under
// a shift: an element, a member of it, the length and a cast that takes every element allocate what
// they allocate for a list of 1,000 elements also for one of 32,000, where materializing the elements
// under the shift allocates a slice and a shift object for each of them.
func TestDocumentShiftedReadsBounded(t *testing.T) {
	prog := mustCompile(t, codegentest.ShiftedBoundGrammar)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			small := shiftedParseBytes(t, prog, backend, 1000)
			large := shiftedParseBytes(t, prog, backend, 32000)
			// Materializing the 32,000 elements allocates at least their slice, 256 KB.
			if large > small+64<<10 {
				t.Errorf("the parse after the shift allocates %d bytes for 32,000 elements, %d for 1,000", large, small)
			}
		})
	}
}

// shiftedParseBytes returns the bytes that the parse of a Document of k elements allocates after an
// insertion before them, the least of three sessions.
func shiftedParseBytes(t *testing.T, prog *Program, backend Backend, k int) uint64 {
	t.Helper()
	best := ^uint64(0)
	for range 3 {
		d, err := prog.NewDocumentWith("main", "b"+strings.Repeat("x", k), ParseOptions{Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(0, 0, "b"); err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		v, err := d.Parse()
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		if d.Stats().Reused == 0 {
			t.Fatal("the parse after the insertion reused nothing")
		}
		if n := v.Field("Count").Value(); n != k {
			t.Fatalf("Count = %v, want %d", n, k)
		}
		best = min(best, after.TotalAlloc-before.TotalAlloc)
	}
	return best
}
