package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// documentScanGrammars are grammars whose rule ws is a value-free * or + repetition of one class, a scan,
// where it is called without its value: inside and outside a stream, and called for its value and
// discarded or through its value-free twin.
var documentScanGrammars = []string{
	"rule main = (ws \"a\" / ws \"b\")* $$\nrule ws = [ ]*\n",
	"rule main = (-ws \"a\" / -ws \"b\")* $$\nrule ws = [ ]*\n",
	"rule main = (ws \"a\" / ws \"b\")* $$\nrule ws = [ ]* #stream\n",
	"rule main = (-ws \"a\" / -ws \"b\")* $$\nrule ws = [ ]* #stream\n",
	"rule main = (ws \"a\" / ws \"b\")* $$\nrule ws = [ ]+\n",
	"rule main = (ws \"a\" / ws \"b\")* $$\nrule ws = [ ]+ #stream\n",
}

// documentUnits parses text in a new Document of prog on the backend b, applies the edit [a, e) to
// ins and parses again. It returns the results and the units of both parses.
func documentUnits(t *testing.T, prog *engine.Program, b engine.Backend, text string, a, e int, ins string) (first, edited string, u0, u1 uint64) {
	t.Helper()
	var units uint64
	d, err := prog.NewDocumentWith("main", text, engine.ParseOptions{Backend: b, ComputeReport: &units})
	if err != nil {
		t.Fatal(err)
	}
	n, err := d.Parse()
	first, u0 = codegentest.ResultJSON(n, err), units
	if err := d.Edit(a, e, ins); err != nil {
		t.Fatal(err)
	}
	n, err = d.Parse()
	return first, codegentest.ResultJSON(n, err), u0, units
}

// TestDocumentsResumeScans checks that a Document resumes the run of a scan as it resumes the
// repetition the scan replaced (spec/runtime/documents.md, Runs): after an edit at the end of a long
// run, the parse counts fewer units than the first parse, which walked the run, and gives the result
// of a fresh parse of the edited text. With a run too short to be recorded, the parse after the
// same edit counts no fewer units than the first: what the long run saves is the resumption. An
// edit across the start of the run gives the result of a fresh parse too. The closure engine and
// both VMs count the same units in every parse.
func TestDocumentsResumeScans(t *testing.T) {
	t.Parallel()
	type edit struct {
		name string
		size int
		a, b int
		ins  string
		// less is whether the parse after the edit must count fewer units than the first (1), no
		// fewer (-1), or either (0).
		less int
	}
	edits := []edit{
		{"at the end of a long run", 3000, 3000, 3001, "b", 1},
		{"at the end of a short run", 4, 4, 5, "b", -1},
		{"inside a long run", 3000, 1500, 1500, " ", 0},
		{"across the start of the run", 3000, 0, 2, "b ", 0},
	}
	for _, src := range documentScanGrammars {
		g, err := compiletest.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range edits {
			text := strings.Repeat(" ", e.size) + "a"
			edited := text[:e.a] + e.ins + text[e.b:]
			var want string
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				_, got, u0, u1 := documentUnits(t, prog, b, text, e.a, e.b, e.ins)
				fresh, _, _, _ := documentUnits(t, prog, b, edited, 0, 0, "")
				if got != fresh {
					t.Errorf("%q, an edit %s, %s: the parse after the edit gave %s, a fresh parse %s", src, e.name, b, got, fresh)
				}
				switch {
				case e.less > 0 && u1 >= u0:
					t.Errorf("%q, an edit %s, %s: the parse after the edit counted %d units, the first %d: the run was not resumed", src, e.name, b, u1, u0)
				case e.less < 0 && u1 < u0:
					t.Errorf("%q, an edit %s, %s: the parse after the edit counted %d units, fewer than the first %d", src, e.name, b, u1, u0)
				}
				units := fmt.Sprintf("units %d, then %d", u0, u1)
				if b == engine.Closure {
					want = units
				} else if units != want {
					t.Errorf("%q, an edit %s: %s counted %s, the closure engine %s", src, e.name, b, units, want)
				}
			}
		}
	}
}

// TestScansKeepDocumentResumption checks the setting scans on the repetitions that a Document
// resumes: with scans on and off, a Document on each engine gives the same results and counts the
// same units in its first parse and in the parse after each edit.
func TestScansKeepDocumentResumption(t *testing.T) {
	t.Parallel()
	off, err := pass.Settings{}.With(corepass.PassScans, 0)
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat(" ", 3000)
	edits := []struct {
		name string
		a, b int
		ins  string
	}{
		{"at the end of the run", 3000, 3001, "b"},
		{"inside the run", 1500, 1500, " "},
		{"inside the first iterations", 3, 3, "  "},
	}
	for _, src := range documentScanGrammars {
		g, err := compiletest.Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		var progs [2]*engine.Program
		for k, s := range []pass.Settings{{}, off} {
			if progs[k], err = entry.Compile(g, entry.Options{Settings: s}); err != nil {
				t.Fatal(err)
			}
		}
		for _, e := range edits {
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				var got [2]string
				for k, prog := range progs {
					first, edited, u0, u1 := documentUnits(t, prog, b, run+"a", e.a, e.b, e.ins)
					got[k] = fmt.Sprintf("%s units=%d; %s units=%d", first, u0, edited, u1)
				}
				if got[0] != got[1] {
					t.Errorf("%q, an edit %s, %s: scans changes the Document\n on  %s\n off %s", src, e.name, b, got[0], got[1])
				}
			}
		}
	}
}
