package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// recoveryTupleCases have repetitions and rules whose value is the tuple of a chosen sequence with
// captures, or the tuple of one element that holds any other value. The elements before the first error
// come from the checkpoint of the strict pass, from its memo or from the run of the parse before.
func recoveryTupleCases() []codegentest.Case {
	good := strings.Repeat("1-2;3,", 20)
	inputs := []string{good, good + "4-5" + good, "6," + good + "4-5" + good, good + "4-5;" + good, good + "7,8-9", good + "!;" + good, "1-2", "1", ""}
	const w = "\nrule w = [0-9]"
	return []codegentest.Case{
		{Name: "iterations", Src: "rule main = (l:w \"-\" r:w \";\" #missing / w \",\" / (\"!\" \";\") #recover(skip=\"!\"))* #stream $$" + w, Inputs: inputs},
		{Name: "rules", Src: "rule main = p* #stream $$\nrule p = l:w \"-\" r:w \";\" #missing / x:w -\",\" / (\"!\" \";\") #recover(skip=\"!\")" + w, Inputs: inputs},
		{Name: "called rules", Src: "rule main = (p -(\",\" / \";\" #missing))* #stream $$\nrule p = l:w \"-\" r:w / w" + w, Inputs: inputs},
		{Name: "a repetition in a start rule", Src: "rule main = xs:((l:w \"-\" r:w \";\" #missing / w \",\")* #stream) e:(\"!\" \";\")? $$" + w, Inputs: inputs},
	}
}

// tupleOfOne matches the start of the tuple that holds the "3" of the inputs of recoveryTupleCases.
var tupleOfOne = regexp.MustCompile(`\((x:)?"3"@w`)

// recoveryTupleResult is what a parser returned for the inputs of a case: the results of Parse, of
// ParseStream, which are its elements, and of a Document that takes the inputs one after another.
type recoveryTupleResult struct{ Parse, Stream, Document []string }

// TestGeneratedRecoveryKeepsTuples checks that the recovery pass of a generated parser gives the tuples
// of chosen sequences (spec/language/parser-expressions.md, Capture) that the engine gives, in the
// elements that a checkpoint holds, in those that it adopts from the strict pass and in those of a
// repetition that a Document resumes.
func TestGeneratedRecoveryKeepsTuples(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedRecoveryKeepsTuples)
}

func testGeneratedRecoveryKeepsTuples(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	cases := recoveryTupleCases()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("recoverytuples", codegentest.LibCopy()))
	var imports, runs strings.Builder
	want := make([]recoveryTupleResult, len(cases))
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Document: true, Stream: true, SourceInfo: true})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t\"recoverytuples/%s\"\n", pkg)
		fmt.Fprintf(&runs, "\trun(%#v, %[2]s.NewDocument, %[2]s.Parse, %[2]s.ParseStream)\n", c.Inputs, pkg)
		want[i] = engineRecoveryTuples(t, c)
		if !strings.Contains(want[i].Parse[1], `l:"4"@w "-" r:"5"@w`) || !tupleOfOne.MatchString(want[i].Parse[1]) {
			t.Errorf("%s: the engine's parse of %q has no tuples of both alternatives: %s", c.Name, c.Inputs[1], want[i].Parse[1])
		}
	}
	write("main.go", fmt.Sprintf(recoveryTuplesProgram, imports.String(), runs.String()))
	cmd := childexec.Command("go", "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var got []recoveryTupleResult
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got) != len(want) {
		t.Fatalf("results of %d cases, want %d", len(got), len(want))
	}
	for i, c := range cases {
		for _, entry := range []struct {
			name      string
			got, want []string
		}{{"Parse", got[i].Parse, want[i].Parse}, {"ParseStream", got[i].Stream, want[i].Stream}, {"Document.Parse", got[i].Document, want[i].Parse}} {
			for k, in := range c.Inputs {
				if entry.got[k] != entry.want[k] {
					t.Errorf("%s: %s of %q:\n generated %s\n engine    %s", c.Name, entry.name, in, entry.got[k], entry.want[k])
				}
			}
		}
	}
}

// engineRecoveryTuples returns the results of the engine for the inputs of c.
func engineRecoveryTuples(t *testing.T, c codegentest.Case) recoveryTupleResult {
	t.Helper()
	prog := enginetest.MustCompile(t, c.Src)
	o := engine.ParseOptions{Expectations: true, Unit: input.CodePoints, MissingTokens: 8}
	var r recoveryTupleResult
	for _, in := range c.Inputs {
		n, err := prog.ParseWith("main", in, o)
		r.Parse = append(r.Parse, fmt.Sprintf("%v error %v", n, err))
		var elems []string
		err = prog.ParseStreamWith("main", strings.NewReader(in), func(n value.Node) error {
			elems = append(elems, n.String())
			return nil
		}, o)
		r.Stream = append(r.Stream, fmt.Sprintf("%v error %v", elems, err))
	}
	return r
}

const recoveryTuplesProgram = `package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
%s)

type option = sxirruntime.ParseOption

type result struct{ Parse, Stream, Document []string }

var results []result

func check(err error) {
	if err != nil {
		panic(err)
	}
}

// edit returns the edit of old that gives text: what is between their common prefix and suffix.
func edit(old, text string) (start, end int, with string) {
	for start < len(old) && start < len(text) && old[start] == text[start] {
		start++
	}
	n := 0
	for n < len(old)-start && n < len(text)-start && old[len(old)-1-n] == text[len(text)-1-n] {
		n++
	}
	return start, len(old) - n, text[start : len(text)-n]
}

type document interface {
	Edit(start, end int, text string) error
	Parse(opts ...option) (value.Node, error)
}

func run[D document](inputs []string, open func(string, ...option) (D, error), parse func(string, ...option) (value.Node, error), stream func(io.Reader, func(value.Node) error, ...option) error) {
	opts := []option{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
	d, err := open(inputs[0], opts...)
	check(err)
	var r result
	for i, in := range inputs {
		n, err := parse(in, opts...)
		r.Parse = append(r.Parse, fmt.Sprintf("%%v error %%v", n, err))
		var elems []string
		err = stream(strings.NewReader(in), func(n value.Node) error { elems = append(elems, n.String()); return nil }, opts...)
		r.Stream = append(r.Stream, fmt.Sprintf("%%v error %%v", elems, err))
		if i > 0 {
			check(d.Edit(edit(inputs[i-1], in)))
		}
		n, err = d.Parse()
		r.Document = append(r.Document, fmt.Sprintf("%%v error %%v", n, err))
	}
	results = append(results, r)
}

func main() {
%s	b, err := json.Marshal(results)
	check(err)
	fmt.Println(string(b))
}
`
