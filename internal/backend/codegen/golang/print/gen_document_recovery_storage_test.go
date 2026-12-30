package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// runDocumentProgram generates the Node Documents of grammar, with the start rule main, as the package g of
// a module against the library copy lib, runs the main package main of the module, which imports it as
// "documents/g", and decodes its output into out.
func runDocumentProgram(t *testing.T, lib, grammar, main string, out any) {
	t.Helper()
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
	g, err := parseTest(grammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main", Document: true, Observability: true})
	if err != nil {
		t.Fatal(err)
	}
	write("go.mod", codegentest.GoModAt("documents", lib))
	write("g/parser.go", string(code))
	write("main.go", main)
	cmd := childexec.Command("go", "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, data)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
}

// resumeReachGrammar binds a string variable before its #stream repetition, whose items try the rule word
// under it more than once at a position.
const resumeReachGrammar = `var t string = ""
@start
rule main = h:[a-z] #atomic { t := text($h) } xs:item* #stream $$
rule item = word "1" / word "2" / word ";" #missing
rule word = w:[a-z] #atomic { t != text($w) }`

// resumeReachParse is what the generated program of TestGeneratedDocumentResumeReach reports of a parse.
type resumeReachParse struct {
	Got, Scratch     string
	Units            uint64
	Strict, Recovery int // the rule bodies that each pass evaluated
}

// TestGeneratedDocumentResumeReach checks that a recovery pass of a generated Document which resumes with a
// string variable that the strict pass bound finds the results that it stores under it: both passes take the
// reach of assignments at the start of the parse (documentState.reach). The strict pass ends at the item
// without a digit behind it, so only the recovery pass evaluates word at the items after it, and a later
// call at the same place finds the result of the first. Each parse, after an edit and after a drop of the
// history, returns what a parse from scratch returns and counts the units of the engine's Document. The
// mutant that takes the reach at the start of each pass loses the results and evaluates word again.
func TestGeneratedDocumentResumeReach(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	const items = 5
	texts := []string{"ha1b" + strings.Repeat("c2", items), "ka1b" + strings.Repeat("c2", items), "ka1a1b" + strings.Repeat("c2", items+1)}
	list, err := json.Marshal(texts)
	if err != nil {
		t.Fatal(err)
	}
	main := strings.NewReplacer("TEXTS", string(list[1:len(list)-1])).Replace(`package main

import (
	"encoding/json"
	"fmt"
	"os"

	"documents/g"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type parse struct {
	Got, Scratch     string
	Units            uint64
	Strict, Recovery int
}

func show(n g.Node, err error) string {
	data, _ := json.Marshal(n)
	return fmt.Sprintf("%s %v", data, err)
}

func main() {
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
	texts := []string{TEXTS}
	d, err := g.NewDocument(texts[0], opts...)
	if err != nil {
		panic(err)
	}
	var out []parse
	for i, text := range texts {
		if i > 0 {
			if err := d.Edit(0, len(texts[i-1]), text); err != nil {
				panic(err)
			}
		}
		for range 2 {
			var p parse
			p.Got = show(d.Parse(append(opts[:2:2], sxirruntime.WithComputeReport(&p.Units))...))
			p.Scratch = show(g.Parse(text, opts...))
			p.Strict, p.Recovery = d.Stats().Strict.Evaluated, d.Stats().Recovery.Evaluated
			out = append(out, p)
			d.ResetHistory()
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
`)
	var parses, perPass []resumeReachParse
	runDocumentProgram(t, codegentest.LibCopy(), resumeReachGrammar, main, &parses)
	runDocumentProgram(t, libWith(t, "reach per pass", map[string][2]string{"document.go": {
		"\tif k != passRecovery {\n\t\td.reach = d.assignments\n", "\tif true {\n\t\td.reach = d.assignments\n"}}), resumeReachGrammar, main, &perPass)
	if len(parses) != 2*len(texts) || len(perPass) != len(parses) {
		t.Fatalf("%d and %d parses, want %d", len(parses), len(perPass), 2*len(texts))
	}

	prog := enginetest.CompileBare(t, resumeReachGrammar)
	var o engine.ParseOptions
	engine.Apply(&o, []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()})
	d, err := prog.NewDocumentWith("main", texts[0], o)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range parses {
		if i > 0 && i%2 == 0 {
			if err := d.Edit(0, len(texts[i/2-1]), texts[i/2]); err != nil {
				t.Fatal(err)
			}
		}
		var units uint64
		po := o
		po.ComputeReport = &units
		if _, err := d.ParseWith(po); err == nil {
			t.Fatalf("parse %d: the engine reports no error", i)
		}
		stats := d.Stats()
		d.ResetHistory()
		if p.Got != p.Scratch {
			t.Errorf("parse %d:\n document     %s\n from scratch %s", i, p.Got, p.Scratch)
		}
		if p.Units != units {
			t.Errorf("parse %d counts %d units, that of the engine's Document %d", i, p.Units, units)
		}
		if p.Recovery != stats.Recovery.Evaluated {
			t.Errorf("parse %d: the recovery pass evaluates %d bodies, that of the engine %d", i, p.Recovery, stats.Recovery.Evaluated)
		}
		if m := perPass[i]; m.Recovery <= p.Recovery || m.Units <= p.Units {
			t.Errorf("parse %d: %d bodies and %d units with the reach per pass, %d and %d without; want more", i, m.Recovery, m.Units, p.Recovery, p.Units)
		}
	}
}

// TestGeneratedDocumentRecoveryDropsGatherNothing checks that recovery passes of a generated Document which
// start from an empty recovery memo beside a strict memo that stays keep no storage of one another
// (spec/runtime/documents.md#retained-storage), as the test of the engine's Document does. Each round changes
// one line, lets the missing-token limit stop a recovery pass, which drops the recovery memo alone, and then
// completes one, which builds its values in chunks from an empty memo and from results of the strict memo.
// Once each line has been changed, the live heap stays where it is over as many rounds again, but for the
// edit log, and the Document holds at most a few times what a new Document of its text holds after one parse.
// The control, a Document whose passes with entries take their values from chunks too, passes both limits.
func TestGeneratedDocumentRecoveryDropsGatherNothing(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	const grammar = "rule main = line* $$\nrule line = word \";\" #missing \"\\n\"\nrule word = [a-z]+ #atomic"
	const main = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"documents/g"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

func live() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func isRecovered(err error) bool {
	_, ok := err.(sxirvalue.SyntaxErrors)
	return ok
}

func newDocument(text string) sxirruntime.Document {
	d, err := g.NewDocument(text, sxirruntime.WithMissingTokens(8))
	if err != nil {
		panic(err)
	}
	return d
}

func main() {
	const lines, rounds = 500, 1000
	const line = "abcdef;\n"
	const end = len(line) * lines // of the valid lines
	var out struct{ First, Last, Fresh uint64 }
	base := live()
	d := newDocument(strings.Repeat(line, lines) + "ab\n")
	edit := func(start, end int, text string) {
		if err := d.Edit(start, end, text); err != nil {
			panic(err)
		}
	}
	for i := range rounds {
		at := len(line) * (i * 7 % lines)
		edit(at, at+1, "z")
		edit(end, end+3, strings.Repeat("ab\n", 10))
		if _, err := d.Parse(); isRecovered(err) || err == nil {
			panic(fmt.Sprintf("round %d: got %v; want the error of the strict pass", i, err))
		}
		edit(end, end+30, "ab\n")
		if _, err := d.Parse(); !isRecovered(err) {
			panic(fmt.Sprintf("round %d: got %v; want a recovered error", i, err))
		}
		if s := d.Stats(); i > 0 && s.Strict.Evaluated >= lines {
			panic(fmt.Sprintf("round %d: the strict pass evaluated %+v; the strict memo is gone", i, s.Strict))
		}
		if i == lines-1 {
			out.First = live()
			out.First -= min(base, out.First)
		}
	}
	out.Last = live()
	out.Last -= min(base, out.Last)
	text := d.Text()
	runtime.KeepAlive(d)
	d = nil
	base = live()
	d = newDocument(text)
	if _, err := d.Parse(); !isRecovered(err) {
		panic(fmt.Sprintf("a new Document: got %v; want a recovered error", err))
	}
	out.Fresh = live()
	out.Fresh -= min(base, out.Fresh)
	runtime.KeepAlive(d)
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
`
	const slack = 256 << 10 // the edit log grows by 36 KB, and its array may have room for more
	var got, control struct{ First, Last, Fresh uint64 }
	runDocumentProgram(t, codegentest.LibCopy(), grammar, main, &got)
	t.Logf("%d KB once each line has changed, %d KB after as many rounds again, %d KB in a new Document", got.First>>10, got.Last>>10, got.Fresh>>10)
	if got.Last > got.First+slack {
		t.Errorf("the live heap grows from %d KB to %d KB", got.First>>10, got.Last>>10)
	}
	if got.Last > 3*got.Fresh+slack {
		t.Errorf("the Document holds %d KB, a new one of the same text %d KB; want at most 3 times that", got.Last>>10, got.Fresh>>10)
	}
	runDocumentProgram(t, libWith(t, "values of a pass with entries in chunks", map[string][2]string{"document.go": {
		"\tif len(memo.slots) != 0 || len(*runs) != 0 {\n", "\tif false {\n"}}), grammar, main, &control)
	t.Logf("control: %d KB", control.Last>>10)
	if control.Last <= got.Last+slack || control.Last <= 3*got.Fresh+slack {
		t.Errorf("the control holds %d KB, the Document %d KB, a new Document %d KB; want more than both limits", control.Last>>10, got.Last>>10, got.Fresh>>10)
	}
}
