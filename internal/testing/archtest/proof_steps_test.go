package archtest

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/checked"
	gensrc "syntaxir.dev/sxir/internal/driver/generate"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The lowering proof claims that its table of steps is the compiler's pipeline. TestProofLoweringSteps
// holds the page to the pipelines that the compiler builds, so that a step that is added, renamed or
// moved without the page fails the docs gate, which runs this test by name, and the code gate. It checks
// the names, the order and that the page names each setting that a step reads, not what the page proves.
//
// It cannot see a wrong order of two steps that no build runs together, such as those of two backends. A
// setting that a step reads must stand in a row of that step, but for the steps of settingsInText, whose
// rows name their settings as a group, and for a setting that a block of a pipeline reads and no step of
// it: these need only be named somewhere on the page.

// proofLoweringPage is the page whose table lists the steps of the compiler.
const proofLoweringPage = "spec/proofs/lowering.md"

// proofStepsHeader is the start of the header row of the table of steps.
const proofStepsHeader = "| Step | From, to |"

// settingsInText are the steps whose rows do not name what they read: the text of the page names the
// patterns of canonicalize, and the printer and storage settings of the printers.
var settingsInText = []string{"canonicalize", "print-go", "print-libgo", "print-ts", "print-ts-lib"}

// codeSpan matches a code span of a page.
var codeSpan = regexp.MustCompile("`([^`\n]+)`")

// pipelineStep matches a line of a pipeline text that is a step: its name, the number of a second
// instance of it, the mark of a required step and what it reads.
var pipelineStep = regexp.MustCompile(`^([a-z][a-z0-9-]*)(?:#\d+)?!?(?:\[([a-z0-9,-]*)\])?$`)

// pipelineBlock matches a line of a pipeline text that opens a block with a list of settings.
var pipelineBlock = regexp.MustCompile(`^[a-z]+ [a-z0-9@-]+\[([a-z0-9,-]*)\] \{$`)

// backendSteps is the pipeline of one build: its steps in order, a step that runs twice twice, the
// settings and patterns that each step reads, by its name, and those that the blocks around steps read.
type backendSteps struct {
	name       string
	steps      []string
	reads      map[string][]string
	blockReads []string
}

// TestProofLoweringSteps checks that the table of steps of the lowering proof lists the steps that the
// compiler runs for each backend and for each library that it prints alone, in the order in which they
// run, and no other step, and that the page names each setting that a step reads where it should.
func TestProofLoweringSteps(t *testing.T) {
	page, err := os.ReadFile(filepath.Join(moduleRoot, proofLoweringPage))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range loweringProblems(string(page), compilerSteps(t), settingsInText) {
		t.Errorf("%s: %s", proofLoweringPage, p)
	}
}

// TestProofLoweringStepsCatchesMissing is the negative control of TestProofLoweringSteps: the check
// names a step that the table lacks, one that it has at another place, a second instance that it
// lacks, a step that no build runs, a setting that the row of its step does not name, though another row
// does, and a setting of a step of the text or of a block that the page does not name.
func TestProofLoweringStepsCatchesMissing(t *testing.T) {
	builds := []backendSteps{
		parseSteps("x", "sxir-pipeline 1.0\ndebug a=b\npipeline p -> q {\n  each tables[per-table] {\n    first!\n    slot s {\n      second\n    }\n  }\n  clean![fold]\n  third[speed,size]\n  clean#2![fold]\n}\n"),
		parseSteps("y", "pipeline p -> q {\n  first!\n  last!\n}\n"),
	}
	if want := []string{"first", "second", "clean", "third", "clean"}; !slices.Equal(builds[0].steps, want) {
		t.Fatalf("the steps of the text are %v, want %v", builds[0].steps, want)
	}
	table := func(steps ...string) string {
		var b strings.Builder
		b.WriteString("`per-table` and `fold` are named in the text.\n\n" + proofStepsHeader + " Required or settings |\n|:--|:--|:--|\n")
		for _, s := range steps {
			b.WriteString("| " + s + " | A to B | `speed`, `size` |\n")
		}
		return b.String() + "\n| `other` | a table after it |\n"
	}
	complete := table("`first`", "`second`", "`clean`", "`third`", "`clean`", "`last`")
	for _, c := range []struct {
		name string
		page string
		want []string
	}{
		{"complete", table("`first`", "`second`, `clean`", "`third`", "`clean`", "`last`"), nil},
		{"missing", table("`first`", "`clean`", "`third`", "`clean`", "`last`"), []string{"the table lacks the step second, which follows first in the pipeline of x"}},
		{"moved", table("`first`", "`clean`", "`second`", "`third`", "`clean`", "`last`"), []string{"the table lists the step third before clean, which comes first in the pipeline of x"}},
		{"second instance", table("`first`", "`second`", "`clean`", "`third`", "`last`"), []string{"the table lists the step clean before third, which comes first in the pipeline of x"}},
		{"unknown", table("`first`", "`second`", "`clean`", "`third`", "`clean`", "`gone`", "`last`"), []string{"the table lists the step gone, which no build runs there"}},
		{"unnamed setting", strings.ReplaceAll(complete, "`size`", "size"), []string{"no row of the step third names size, which it reads in the pipeline of x"}},
		{"setting in another row", strings.Replace(complete, "| `third` | A to B | `speed`, `size` |", "| `third` | A to B | `speed` |", 1), []string{"no row of the step third names size, which it reads in the pipeline of x"}},
		{"unnamed setting of the text", strings.ReplaceAll(complete, "`fold`", "fold"), []string{"the page does not name fold, which the pipeline of x reads"}},
		{"unnamed setting of a block", strings.ReplaceAll(complete, "`per-table`", "per-table"), []string{"the page does not name per-table, which the pipeline of x reads"}},
		{"no table", "text\n", []string{"the page has no table of steps"}},
	} {
		if got := loweringProblems(c.page, builds, []string{"clean"}); !slices.Equal(got, c.want) {
			t.Errorf("%s: the problems are\n%s\nwant\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// compilerSteps returns the pipeline of each build that the compiler makes: the generated parsers, the
// libraries printed alone and the run-time backends, as the compiler writes them.
func compilerSteps(t *testing.T) []backendSteps {
	t.Helper()
	g, err := enginetest.ParseGrammar("@start\nrule main = \"a\" B\nrule B = \"b\"\n")
	if err != nil {
		t.Fatal(err)
	}
	var builds []backendSteps
	add := func(name, text string) {
		b := parseSteps(name, text)
		if len(b.steps) == 0 {
			t.Fatalf("the pipeline text of %s has no step:\n%s", name, text)
		}
		builds = append(builds, b)
	}
	type generator func(*ast.Grammar, common.GenOptions) ([]common.GeneratedFile, error)
	library := func(_ *ast.Grammar, o common.GenOptions) ([]common.GeneratedFile, error) { return gensrc.GoLibrary(o) }
	for _, c := range []struct {
		name string
		gen  generator
		g    *ast.Grammar
		o    common.GenOptions
	}{
		{"the Go parsers", gensrc.Go, g, common.GenOptions{Module: genModule, Lib: common.LibImport}},
		{"the TypeScript parsers", gensrc.TypeScript, g, common.GenOptions{Lib: common.LibImport, LibModule: "./lib.ts"}},
		{"the Go library", library, nil, common.GenOptions{}},
		{"the TypeScript library", gensrc.TypeScript, nil, common.GenOptions{Lib: common.LibOnly}},
	} {
		var out bytes.Buffer
		c.o.Debug = common.Debug{PrintPipeline: true, Output: &out}
		if _, err := c.gen(c.g, c.o); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		add(c.name, out.String())
	}
	s, err := checked.Check(g, checked.Options{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		b    result.Backend
	}{{"the bytecode machines", result.VM}, {"the closure backend", result.Closure}} {
		text, err := checked.Describe(s, common.Debug{}, c.b)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		add(c.name, text)
	}
	return builds
}

// parseSteps reads the steps and the settings of the pipeline text of the build name.
func parseSteps(name, text string) backendSteps {
	b := backendSteps{name: name, reads: map[string][]string{}}
	read := func(to []string, list string) []string {
		for r := range strings.SplitSeq(list, ",") {
			if r != "" && !slices.Contains(to, r) {
				to = append(to, r)
			}
		}
		return to
	}
	inside := false
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "pipeline ") {
			inside = true
			continue
		}
		if !inside {
			continue
		}
		if m := pipelineStep.FindStringSubmatch(line); m != nil {
			b.steps = append(b.steps, m[1])
			b.reads[m[1]] = read(b.reads[m[1]], m[2])
		} else if m := pipelineBlock.FindStringSubmatch(line); m != nil {
			b.blockReads = read(b.blockReads, m[1])
		}
	}
	return b
}

// tableSteps returns the steps that the table of the page lists in its first column, in order, and the
// code spans of the rows of each step, or false when the page has no such table.
func tableSteps(page string) ([]string, map[string][]string, bool) {
	_, table, found := strings.Cut(page, "\n"+proofStepsHeader)
	if !found {
		return nil, nil, false
	}
	var steps []string
	rows := map[string][]string{}
	for i, row := range strings.Split(table, "\n") {
		if i < 2 { // the rest of the header and the line under it
			continue
		}
		cell, ok := strings.CutPrefix(row, "|")
		if !ok {
			break
		}
		cell, _, _ = strings.Cut(cell, "|")
		for _, s := range codeSpans(cell) {
			steps = append(steps, s)
			rows[s] = append(rows[s], codeSpans(row)...)
		}
	}
	return steps, rows, true
}

// codeSpans returns the texts of the code spans of s, in order.
func codeSpans(s string) []string {
	var spans []string
	for _, m := range codeSpan.FindAllStringSubmatch(s, -1) {
		spans = append(spans, m[1])
	}
	return spans
}

// loweringProblems returns where the page departs from the pipelines: a step that its table lacks or
// lists out of order, a step that it lists and no pipeline runs there, and a setting that no row of its
// step names or, for the steps inText and for the blocks, that the page does not name.
// The steps of each pipeline must be a subsequence of the table.
func loweringProblems(page string, builds []backendSteps, inText []string) []string {
	table, rows, ok := tableSteps(page)
	if !ok {
		return []string{"the page has no table of steps"}
	}
	var problems []string
	report := func(format string, args ...any) {
		if p := fmt.Sprintf(format, args...); !slices.Contains(problems, p) {
			problems = append(problems, p)
		}
	}
	run := make([]bool, len(table))
	known := map[string]bool{}
	ordered := true
	for _, b := range builds {
		next, prev, inOrder := 0, "", true
		for _, s := range b.steps {
			known[s] = true
			if !slices.Contains(table, s) {
				if prev == "" {
					report("the table lacks the step %s, with which the pipeline of %s begins", s, b.name)
				} else {
					report("the table lacks the step %s, which follows %s in the pipeline of %s", s, prev, b.name)
				}
				prev = s
				continue
			}
			if inOrder {
				if i := slices.Index(table[next:], s); i >= 0 {
					next += i + 1
					run[next-1] = true
				} else {
					// What follows a step out of order cannot be placed.
					inOrder, ordered = false, false
					report("the table lists the step %s before %s, which comes first in the pipeline of %s", s, table[next-1], b.name)
				}
			}
			prev = s
		}
	}
	for i, s := range table {
		if !run[i] && (ordered || !known[s]) {
			report("the table lists the step %s, which no build runs there", s)
		}
	}
	named := map[string]bool{}
	for _, s := range codeSpans(page) {
		named[s] = true
	}
	for _, b := range builds {
		onPage := slices.Clone(b.blockReads)
		for i, s := range b.steps {
			switch {
			case slices.Index(b.steps, s) < i:
			case slices.Contains(inText, s):
				onPage = append(onPage, b.reads[s]...)
			case rows[s] != nil: // a step without a row is a problem already
				for _, r := range b.reads[s] {
					if !slices.Contains(rows[s], r) {
						report("no row of the step %s names %s, which it reads in the pipeline of %s", s, r, b.name)
					}
				}
			}
		}
		for _, r := range onPage {
			if !named[r] {
				report("the page does not name %s, which the pipeline of %s reads", r, b.name)
			}
		}
	}
	return problems
}
