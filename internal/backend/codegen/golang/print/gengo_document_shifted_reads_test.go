package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedDocumentShiftedReads checks the reads of a list that a generated Go Document reuses
// under a shift after an insertion before it (record 082, Action Values): every way an action reads
// the elements (codegentest.ShiftedReadsGrammar) gives the values of the engine's Document, and the
// reads whose work does not depend on the length (codegentest.ShiftedBoundGrammar) allocate what
// they allocate for 1,000 elements also for 32,000, where materializing the elements under the
// shift allocates a slice and a shift object for each of them.
func TestGeneratedDocumentShiftedReads(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	for _, c := range []struct {
		name, src string
		sizes     []int
		bound     bool
	}{
		{"every read", codegentest.ShiftedReadsGrammar, []int{40}, false},
		{"bounded reads", codegentest.ShiftedBoundGrammar, []int{1000, 32000}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := runShiftedReads(t, goBin, c.src, c.sizes)
			// The generated parser keeps no source information, which the JSON of a value would show.
			prog := compileBare(t, c.src, check.Options{})
			for i, k := range c.sizes {
				for j, want := range engineShiftedValues(t, prog, k) {
					if got[i].Values[j] != want {
						t.Errorf("%d elements, parse %d: the generated Document gives\n%s\nthe engine's\n%s", k, j, got[i].Values[j], want)
					}
				}
			}
			if c.bound {
				small, large := got[0].Bytes, got[1].Bytes
				if large > small+64<<10 {
					t.Errorf("the parse after the shift allocates %d bytes for 32,000 elements, %d for 1,000", large, small)
				}
			}
		})
	}
}

// shiftedRun is what the program of runShiftedReads reports for a Document of k elements: the values
// of its parses as JSON, and the least bytes that the parse after an insertion before the elements
// allocates.
type shiftedRun struct {
	Values []string
	Bytes  uint64
}

// shiftedSteps are the edits after the first parse, each followed by a parse: insertions before the
// elements, which shift them by 1 and then by 3, and a deletion that brings them back to 2.
var shiftedSteps = []struct {
	Start, End int
	Text       string
}{{0, 0, "b"}, {0, 0, "bb"}, {0, 1, ""}}

// engineShiftedValues runs shiftedSteps on the engine's Document of "b" and k elements and returns the
// values of its parses as JSON.
func engineShiftedValues(t *testing.T, prog *engine.Program, k int) []string {
	t.Helper()
	d, err := prog.NewDocumentWith("main", "b"+strings.Repeat("x", k), engine.ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i := 0; ; i++ {
		v, err := d.Parse()
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
		if i == len(shiftedSteps) {
			return out
		}
		e := shiftedSteps[i]
		if err := d.Edit(e.Start, e.End, e.Text); err != nil {
			t.Fatal(err)
		}
	}
}

// runShiftedReads generates the Go Document of src, runs shiftedSteps on it for each size and returns
// what it reports.
func runShiftedReads(t *testing.T, goBin, src string, sizes []int) []shiftedRun {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, content []byte) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("shiftreads")))
	files, err := codegentest.Generate(t, g, common.GenOptions{Module: "shiftreads/g", Package: "g", Start: "main", Lib: common.LibEmbed, Document: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		write("g/"+f.Path, f.Content)
	}
	input, err := json.Marshal(map[string]any{"Sizes": sizes, "Steps": shiftedSteps})
	if err != nil {
		t.Fatal(err)
	}
	write("input.json", input)
	write("main.go", []byte(`package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"shiftreads/g"
)

func main() {
	data, err := os.ReadFile("input.json")
	if err != nil {
		panic(err)
	}
	var in struct {
		Sizes []int
		Steps []struct {
			Start, End int
			Text       string
		}
	}
	if err := json.Unmarshal(data, &in); err != nil {
		panic(err)
	}
	type run struct {
		Values []string
		Bytes  uint64
	}
	var out []run
	for _, k := range in.Sizes {
		var r run
		r.Bytes = ^uint64(0)
		for session := range 3 {
			d, err := g.NewDocument("b" + strings.Repeat("x", k))
			if err != nil {
				panic(err)
			}
			for i := 0; ; i++ {
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				v, err := d.Parse()
				runtime.ReadMemStats(&after)
				if err != nil {
					panic(err)
				}
				if i == 1 {
					if d.Stats().Reused == 0 {
						panic("the parse after the insertion reused nothing")
					}
					r.Bytes = min(r.Bytes, after.TotalAlloc-before.TotalAlloc)
				}
				if session == 0 {
					b, err := json.Marshal(v)
					if err != nil {
						panic(err)
					}
					r.Values = append(r.Values, string(b))
				}
				if i == len(in.Steps) {
					break
				}
				e := in.Steps[i]
				if err := d.Edit(e.Start, e.End, e.Text); err != nil {
					panic(err)
				}
			}
		}
		out = append(out, r)
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
}
`))
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod -trimpath", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got []shiftedRun
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if len(got) != len(sizes) {
		t.Fatalf("%d results for %d sizes:\n%s", len(got), len(sizes), out)
	}
	return got
}
