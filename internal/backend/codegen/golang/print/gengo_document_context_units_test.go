package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// documentContextGrammar grows b at the start of a in the context of a's growth, so that the steps
// of b's growth are kept and compared by value to give equal results one identity. num ends in an
// empty run of blanks, whose node a Document copies when it moves a reused num and builds anew when
// it evaluates one, so that steps compare equal trees made in different parses.
const documentContextGrammar = `rule main = a !.
rule a = b "+" num / num
rule b = a "-" num / num
rule num = [0-9]+ blanks
rule blanks = " "*`

// contextEdit replaces the text from start to end of a Document with text.
type contextEdit struct {
	start, end int
	text       string
}

// documentContextEdits edits the text of documentContextGrammar before, inside and after the
// growths, with and without changing its length, and back.
var documentContextEdits = []contextEdit{
	{0, 1, "7"}, {8, 9, "6"}, {4, 4, "8"}, {0, 0, "9"}, {2, 2, " "}, {5, 6, ""}, {10, 11, "-3"},
	{3, 3, "x"}, {3, 4, ""}, {0, 2, "1"}, {6, 6, "+2-2"},
}

// TestGeneratedDocumentContextUnitsAgreeWithEngine holds generated Go Documents whose results grow
// in the contexts of other growths to the engine's Documents over a series of edits: each parse
// counts the same compute units, evaluates and reuses as many results, and returns the same tree.
// The units of a parse depend on which step results the comparison finds equal, which takes their
// whole values, positions included, and nothing else of a node: not how many edits the node has
// moved with. The witnesses of the comparison by value (codegentest.GrowthCompareWitnesses) compare
// growing results and outcomes that examined different ranges.
func TestGeneratedDocumentContextUnitsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	t.Run("moved", func(t *testing.T) {
		t.Parallel()
		contextUnitsAgree(t, goBin, documentContextGrammar, "1+2-3+4-5+6", documentContextEdits)
	})
	t.Run("values", func(t *testing.T) {
		t.Parallel()
		var edits []contextEdit
		for _, e := range codegentest.GrowthValuesEdits {
			edits = append(edits, contextEdit{e.Start, e.End, e.Text})
		}
		contextUnitsAgree(t, goBin, codegentest.GrowthValuesGrammar, codegentest.GrowthValuesText, edits)
	})
	for _, w := range codegentest.GrowthCompareWitnesses {
		t.Run("by value "+w.Name, func(t *testing.T) {
			t.Parallel()
			var edits []contextEdit
			for _, e := range w.Edits {
				edits = append(edits, contextEdit{e.Start, e.End, e.Text})
			}
			contextUnitsAgree(t, goBin, w.Grammar, w.Text, edits)
		})
	}
}

// contextUnitsAgree is contextRoundsAgree with a parse after each of the edits.
func contextUnitsAgree(t *testing.T, goBin, grammar, text string, edits []contextEdit) {
	t.Helper()
	rounds := make([][]contextEdit, len(edits))
	for i := range edits {
		rounds[i] = edits[i : i+1]
	}
	contextRoundsAgree(t, goBin, grammar, text, rounds)
}

// contextRoundsAgree runs a generated Go Document of grammar over text and rounds of edits, which it
// makes without a parse between the edits of a round, and an engine
// Document on each engine backend, and compares their units, outcomes, counts and trees parse by
// parse, and the runs that each parse recorded with the input that their elements examined, which
// decide what the next parse reuses (document.RunRanges; the generated runtime renders them under
// the test tag that codegentest.GoFlagsEnv sets).
func contextRoundsAgree(t *testing.T, goBin, grammar, text string, rounds [][]contextEdit) {
	t.Helper()
	g, err := parseTest(grammar)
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
	// The parser imports the copy of the library, which the library mutants of the observation tests
	// change (codegentest.GoLibPatchEnv); an embedded copy comes from the generator, which they do not.
	write("go.mod", []byte(codegentest.GoModAt("docctx", codegentest.PatchedLib(t))))
	files, err := codegentest.Generate(t, g, common.GenOptions{Module: "docctx/g", Package: "g", Start: "main", Lib: common.LibImport, Document: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		write("g/"+f.Path, f.Content)
	}
	var editList strings.Builder
	for _, r := range rounds {
		editList.WriteString("{")
		for _, e := range r {
			fmt.Fprintf(&editList, "{%d, %d, %q}, ", e.start, e.end, e.text)
		}
		editList.WriteString("}, ")
	}
	write("main.go", []byte(fmt.Sprintf(`package main

import (
	"encoding/json"
	"fmt"

	"docctx/g"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func main() {
	d, err := g.NewDocument(%q)
	if err != nil {
		panic(err)
	}
	parse := func() {
		var n uint64
		v, err := d.Parse(sxirruntime.WithComputeReport(&n))
		tree, jerr := json.Marshal(v)
		if jerr != nil {
			panic(jerr)
		}
		s := d.Stats()
		// The runs that the parse recorded, which the next parse resumes, under the test tag.
		runs := "untagged"
		if w, ok := any(d).(interface{ WitnessRuns() string }); ok {
			runs = w.WitnessRuns()
		}
		fmt.Printf("%%d %%v %%d %%d %%s runs[%%s]\n", n, err == nil, s.Evaluated, s.Reused, tree, runs)
	}
	parse()
	for _, r := range [][]struct {
		start, end int
		text       string
	}{%s} {
		for _, e := range r {
			if err := d.Edit(e.start, e.end, e.text); err != nil {
				panic(err)
			}
		}
		parse()
	}
}
`, text, editList.String())))
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(rounds)+1 {
		t.Fatalf("%d lines for %d parses:\n%s", len(got), len(rounds)+1, out)
	}
	// A generated Go node keeps no source information: neither the name of its rule nor where its
	// captures are. The engine's program is compiled without it, so that the trees compare whole.
	prog := enginetest.CompileBare(t, grammar, check.Options{})
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		// A generated parser records expectations, which the messages of recovered errors in the tree
		// name.
		d, err := prog.NewDocumentWith("main", text, engine.ParseOptions{Backend: b, Expectations: true})
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			if i > 0 {
				for _, e := range rounds[i-1] {
					if err := d.Edit(e.start, e.end, e.text); err != nil {
						t.Fatal(err)
					}
				}
			}
			var n uint64
			v, err := d.ParseWith(engine.ParseOptions{Backend: b, Expectations: true, ComputeReport: &n})
			tree, jerr := json.Marshal(v)
			if jerr != nil {
				t.Fatal(jerr)
			}
			s := d.Stats()
			want := fmt.Sprintf("%d %v %d %d %s runs[%s]", n, err == nil, s.Evaluated, s.Reused, tree, d.RunRanges())
			if got[i] != want {
				t.Errorf("%s, parse %d of %q:\ngenerated %s\nengine    %s", b, i, d.Text(), got[i], want)
			}
		}
	}
}
