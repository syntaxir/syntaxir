package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// topCallCases are the comparisons of the call that a parse makes of a recursive start rule with a
// #stream repetition (spec/runtime/parsing.md#run-sites), without a missing-token limit, with one and with
// recovery off: the nested calls of the rule leave the run site of the repetition not hot, and turn it hot
// at the default span with records of the positions that the call walks. The last input is invalid. In the
// second grammar the element can insert a token, so the repetition is no run site
// (spec/runtime/parsing.md#run-sites) and every call walks it alike. In the third one no parse recovers, and
// the call of the start rule walks the repetition outside its run site all the same.
func topCallCases() []passCase {
	plain := passMode{"plain", "sxirruntime.WithExpectations()", []sxirruntime.ParseOption{sxirruntime.WithExpectations()}}
	off := passMode{"recovery off", "sxirruntime.WithExpectations(), PKG.WithoutRecovery()",
		[]sxirruntime.ParseOption{sxirruntime.WithExpectations(), sxirruntime.WithoutRecovery()}}
	long := strings.Repeat("a", 200)
	c := func(name, last string) passCase {
		return passCase{name, `@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / ` + last, "main",
			[]string{"a", "aa", long, "aaa;" + long + ";b;aa", long + "b" + long}, []passMode{plain, off, recoveringMode, strictMode}}
	}
	return []passCase{c("top call", `("b" ";") #recover(skip=[^;]* ";")`), c("no run site", `"b" ";" #missing`), c("nothing recovers", `"b" ";"`)}
}

// TestGeneratedTopCallUnits checks that a generated parse counts the units of the engine's where the call
// of a recursive start rule could walk its #stream repetition as a run site, in every entry point, with
// recovery on and off; the engine's test checks that a valid input counts the same units in both. A trace
// sees one call of the start rule per pass, that of a recovery pass that resumes included
// (spec/runtime/observability.md#engine-tracing). The first mutant walks the repetition as a run site in the passes that keep
// no checkpoint, and the others report no call of the start rule in a pass that resumes, of a node and of
// a typed parse.
func TestGeneratedTopCallUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := goCommand(t)
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), topCallCases()) {
		t.Error(m)
	}
	site := libWith(t, "run site", map[string][2]string{
		"stream_checkpoint.go": {"if r.top != nil {\n\t\treturn r.top.forParse(p)", "if r.top != nil && p.ckpt.mode != checkpointNone {\n\t\treturn r.top.forParse(p)"},
	})
	if len(generatedPassMismatches(t, goBin, site, topCallCases())) == 0 {
		t.Error("the mutant that walks the run site with recovery off is not caught")
	}
	const observed = "\tif p.ckpt.mode != checkpointResume {\n\t\treturn p.Call(r, 0)\n\t}\n\tif usedFeatures&featureObserve != 0 && p.Observation != nil {\n"
	untraced := strings.Replace(observed, "p.Observation != nil", "false", 1)
	for entry, before := range map[string]string{"parse": "\tr = r.forTop(p)\n", "value": "\t\treturn r.Entry(p)\n\t}\n"} {
		lib := libWith(t, entry, map[string][2]string{"stream_checkpoint.go": {before + observed, before + untraced}})
		found := generatedPassMismatches(t, goBin, lib, topCallCases()[1:2])
		if !slices.ContainsFunc(found, func(m string) bool { return strings.Contains(m, "\n generated "+entry+": ") }) {
			t.Errorf("%s: the mutant that reports no call of a pass that resumes is not caught", entry)
		}
	}
}

// documentTopCallGrammars are recursive start rules with a #stream repetition whose run a Document
// resumes, and those whose run it cannot resume, as the element reads a variable: there the call of the
// start rule walks the repetition outside its run site, which the nested calls turn hot. In the last one
// the element can insert a token, so the repetition is no run site either.
var documentTopCallGrammars = []struct{ name, grammar string }{
	{"resumable", documentTopCallStart + "xs:item*" + documentTopCallItem},
	{"predicate in the element", "var k int = 0\n" + documentTopCallStart + "xs:(item {k == 0})*" + documentTopCallItem},
	{"variable read by the element", "var k int = 0\n" + documentTopCallStart + "xs:zero*" + documentTopCallItem + "\nrule zero = item {k == 0}"},
	{"no run site", "var k int = 0\n" + documentTopCallStart + "xs:(item {k == 0})* #stream $$\nrule item = \"a\" \";\"? / \"b\" \";\" #missing"},
}

const (
	documentTopCallStart = "@start\nrule main = (\"a\" main \"!\")? "
	documentTopCallItem  = " #stream $$\nrule item = \"a\" \";\"? / (\"b\" \";\") #recover(skip=[^;]* \";\")"
)

// documentTopCallTexts are valid texts, each of which an edit appends an element to.
var documentTopCallTexts = []string{"a", "aa", strings.Repeat("a", 200), "aaa;" + strings.Repeat("a", 200) + ";b;aa"}

// documentTopCallParse is a parse of a generated Document: its difference from a parse from scratch, and
// its units.
type documentTopCallParse struct {
	Diff  string `json:",omitempty"`
	Units uint64
}

// documentTopCallMismatches describes the parses of Documents generated against the library in lib, first
// and after an edit, that differ from a parse from scratch or count other units than they should: a Node
// Document those of the engine's Document with recovery on, and a typed Document, whose typed memo reuses
// other results, the same with recovery on and off. A parse of a valid text is the strict pass alone, so
// recovery changes no unit of it.
func documentTopCallMismatches(t *testing.T, goBin, lib string) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("doctop", lib))
	var imports, runs strings.Builder
	for i, c := range documentTopCallGrammars {
		g, err := compiletest.Parse(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Document: true, Types: true, Observability: true})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t%s \"doctop/%s\"\n", pkg, pkg)
		fmt.Fprintf(&runs, `	func(text string, typed, strict bool) (parses []parse) {
		var opts []sxirruntime.ParseOption
		if strict {
			opts = append(opts, %[1]s.WithoutRecovery())
		}
		d, err := %[1]s.NewDocument(text, opts...)
		if err != nil {
			panic(err)
		}
		check := func() {
			var p parse
			var got, want string
			var report sxirruntime.ComputeReport
			o := append(append([]sxirruntime.ParseOption(nil), opts...), sxirruntime.WithComputeReport(&report))
			if typed {
				got, want = show(d.ParseValue(o...)), show(%[1]s.ParseValue(d.Text(), opts...))
			} else {
				got, want = show(d.Parse(o...)), show(%[1]s.Parse(d.Text(), opts...))
			}
			p.Units = report.Units
			if got != want {
				p.Diff = "document " + got + "; from scratch " + want
			}
			parses = append(parses, p)
		}
		check()
		if err := d.Edit(len(text), len(text), "a;"); err != nil {
			panic(err)
		}
		check()
		return parses
	},
`, pkg)
	}
	texts, _ := json.Marshal(documentTopCallTexts)
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
`+imports.String()+`)

type parse struct {
	Diff  string `+"`json:\",omitempty\"`"+`
	Units uint64
}

func show(n any, err error) string {
	data, _ := json.Marshal(n)
	return fmt.Sprintf("%s %v", data, err)
}

var runs = []func(text string, typed, strict bool) []parse{
`+runs.String()+`}

func main() {
	var texts []string
	if err := json.Unmarshal([]byte(`+fmt.Sprintf("%q", texts)+`), &texts); err != nil {
		panic(err)
	}
	var out [][]parse
	for _, run := range runs {
		for _, text := range texts {
			for _, typed := range []bool{false, true} {
				for _, strict := range []bool{false, true} {
					out = append(out, run(text, typed, strict))
				}
			}
		}
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
`)
	cmd := childexec.Command(goBin, "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var got [][]documentTopCallParse
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := len(documentTopCallGrammars) * len(documentTopCallTexts) * 4; len(got) != want {
		t.Fatalf("got %d runs, want %d", len(got), want)
	}
	var mismatches []string
	k := 0
	for _, c := range documentTopCallGrammars {
		for _, text := range documentTopCallTexts {
			want := engineDocumentTopCallUnits(t, c.grammar, text)
			for _, form := range []string{"node", "typed"} {
				if form == "typed" {
					want = []uint64{got[k][0].Units, got[k][1].Units}
				}
				for _, mode := range []string{"recovery on", "recovery off"} {
					for j, p := range got[k] {
						at := fmt.Sprintf("%s, %s, %s, %d bytes, parse %d", c.name, form, mode, len(text), j+1)
						if p.Diff != "" {
							mismatches = append(mismatches, at+": "+p.Diff)
						}
						if p.Units != want[j] {
							mismatches = append(mismatches, fmt.Sprintf("%s: %d units, want %d", at, p.Units, want[j]))
						}
					}
					k++
				}
			}
		}
	}
	return mismatches
}

// engineDocumentTopCallUnits returns the units of the engine's Document of text with recovery on, in its
// first parse and after the edit of documentTopCallMismatches.
func engineDocumentTopCallUnits(t *testing.T, grammar, text string) []uint64 {
	t.Helper()
	var units sxirruntime.ComputeReport
	o := engine.ParseOptions{}
	engine.Apply(&o, []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&units)})
	d, err := enginetest.CompileBare(t, grammar).NewDocumentWith("main", text, o)
	if err != nil {
		t.Fatal(err)
	}
	var out []uint64
	for range 2 {
		if _, err := d.Parse(); err != nil {
			t.Fatalf("%q: %v", d.Text(), err)
		}
		out = append(out, units.Units)
		if err := d.Edit(len(text), len(text), "a;"); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestGeneratedDocumentTopCallUnits checks that a generated Document of a valid text counts the same units
// with recovery on and off, in its first parse and after an edit, where the nested calls of a recursive
// start rule turn the run site of its #stream repetition hot, and that a Node Document counts those of the
// engine's: the call of the start rule runs the stream body in every Document. The mutants run the rule's
// own body in a pass that keeps no checkpoint, in Node and in typed Documents.
func TestGeneratedDocumentTopCallUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := goCommand(t)
	for _, m := range documentTopCallMismatches(t, goBin, codegentest.LibCopy()) {
		t.Error(m)
	}
	for name, body := range map[string]string{"node": "\t\treturn r.top.forParse(p)", "typed": "\t\tr = r.top.forParse(p.Parser)"} {
		own := libWith(t, name, map[string][2]string{
			"stream_checkpoint.go": {"if r.top != nil {\n" + body, "if r.top != nil && p.ckpt.mode != checkpointNone {\n" + body},
		})
		if len(documentTopCallMismatches(t, goBin, own)) == 0 {
			t.Errorf("%s: the mutant that runs the rule's own body with recovery off is not caught", name)
		}
	}
}
