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
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// A rule that only a Document memoizes, called again at a position under equal values of its key that
// two assignments of the parse bound, misses the memo of the engine's Document, which looks such a rule
// up by the assignments of the strings of its key, and is evaluated again. A generated Document that
// counts logical compute units looks it up the same way, so its total is the engine's: a lookup by the
// values would hit the entry of the first call and leave out the units of the second evaluation. In
// ActionEnvironmentGrammar, peek and then main call item at 0 under different depths, and both reach
// late at 3 under equal values of last and tag: on "#x:~a" the second call of late advances over "~a"
// again. DocumentAssignmentGrammar binds equal texts of the input, which a lookup by the identity of
// the bytes would find equal.
func TestGeneratedDocumentUnitsAgreeWithEngineOnDocumentMemo(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range []struct {
		name, src string
		inputs    []string
	}{
		{"action environments", codegentest.ActionEnvironmentGrammar, []string{"#x:~a", "#x:(~ab)", "#x:a", "~a"}},
		{"assigned texts", codegentest.DocumentAssignmentGrammar, []string{"[a]~b", "[ab]~bc!", "[a]~b%"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var scripts []documentScript
			for _, in := range c.inputs {
				scripts = append(scripts, documentScript{Initial: in})
			}
			documentUnitsAgree(t, goBin, c.src, scripts)
		})
	}
}

// A generated Document counts the units of the engine's where the calls after an edit come in another
// order than from scratch (codegentest.DocumentOrderCases), so its parses too count at most those of a
// parse from scratch, which TestDocumentUnitsDoNotDependOnCallOrder checks of the engine. So does its
// ParseValue, whose typed calls keep their results in contexts of their own.
func TestGeneratedDocumentUnitsAgreeWithEngineInAnyCallOrder(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.DocumentOrderCases() {
		s := documentScript{Initial: c.Initial}
		for _, e := range c.Edits {
			s.Edits = append(s.Edits, documentEditStep{Start: e.Start, End: e.End, Text: e.Text})
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			documentUnitsAgree(t, goBin, c.Src, []documentScript{s})
		})
		t.Run(c.Name+", typed", func(t *testing.T) {
			t.Parallel()
			typedDocumentUnitsAgree(t, goBin, c.Src, []documentScript{s})
		})
	}
}

// Which results a later parse of a Document reuses is normative and the same on every backend
// (spec/runtime/documents.md, Reuse), so the compute units of each parse after edits are the engine's.
// The scripts edit and parse again:
//   - in Bytes, an insertion after an invalid byte that no insertion can complete keeps the results
//     before it, and one that completes an incomplete UTF-8 sequence drops the results that decoded
//     the sequence, by their examined ranges alone;
//   - with missing-token insertion, the parses run the tables of the insertion program, whose calls
//     memoize the transient rules as the calls of the other tables do, keep the results before the
//     edit and shift those after it, also through the left calls of a left recursion.
func TestGeneratedDocumentUnitsAgreeWithEngineAfterEdits(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	const leftRecursive = `@start
rule main = a $$
rule a = b "x" / "y" / a "z"
rule b = a "w" / "v"`
	const words = `@start
rule main = tok* $$
rule tok = word / other
rule word = [a-zé€]+
rule other = .`
	const statements = `@start
rule main = (stmt ";" #missing)* $$
rule stmt = ifs / asg / expr
rule ifs = "if" #cut ws e:expr ws "then" ws s:stmt => $s
rule asg = "x" ws "=" ws e:expr => $e
rule expr = #operators {
    skip ws
    operand [0-9]+ #atomic
    operand [a-z]+ !"(" #atomic
    operand "(" e:expr ws ")" => $e
    level sum { infix left "+" / "-" }
    level prod { infix left "*" }
    level neg { prefix "-" }
    level post { postfix "!" / "?" }
}
rule ws = " "*`
	const sums = `@start
rule main = (sum ";" #missing)* $$
rule sum = sum ws "+" ws num / num
rule num = [0-9]+
rule ws = " "*`
	for _, c := range []struct {
		name, src string
		scripts   []documentScript
	}{
		{"left recursion in bytes", leftRecursive, []documentScript{
			{Bytes: true, Initial: "y\x80", Edits: []documentEditStep{{2, 2, "x"}}},
			{Bytes: true, Initial: "y!", Edits: []documentEditStep{{2, 2, "x"}}},
			{Bytes: true, Initial: "yz\x80\x80", Edits: []documentEditStep{{4, 4, "x"}, {2, 3, ""}}},
			{Initial: "yzw!", Edits: []documentEditStep{{3, 3, "x"}}},
		}},
		{"decoded sequences in bytes", words, []documentScript{
			{Bytes: true, Initial: "ab\xc3", Edits: []documentEditStep{{3, 3, "\xa9"}}},
			{Bytes: true, Initial: "ab \xe2\x82 c", Edits: []documentEditStep{{5, 5, "\xac"}, {6, 6, "\xff"}}},
			{Bytes: true, Initial: "ab\x80 cd", Edits: []documentEditStep{{3, 3, "x"}, {0, 1, ""}}},
		}},
		{"missing tokens", statements, []documentScript{
			{Missing: 3, Initial: "x = 1;x = 2;", Edits: []documentEditStep{{10, 11, ""}}},
			{Missing: 3, Initial: "x = 1;x = 2;", Edits: []documentEditStep{{12, 12, ""}, {10, 11, ""}}},
			{Missing: 3, Initial: "1;2;", Edits: []documentEditStep{{3, 4, ""}}},
			{Initial: "x = 1;x = 2;", Edits: []documentEditStep{{10, 11, ""}}},
			{Missing: 3, Initial: "if 1 then x = 2+-3!;(a+b)*c?;", Edits: []documentEditStep{{19, 20, ""}, {0, 0, "1 ;"}}},
		}},
		{"missing tokens in a left recursion", sums, []documentScript{
			{Missing: 3, Initial: "1 + 2;3+4;", Edits: []documentEditStep{{5, 6, ""}, {0, 1, "12"}}},
			{Missing: 3, Initial: "1+2+3;4", Edits: []documentEditStep{{2, 3, ""}}},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			documentUnitsAgree(t, goBin, c.src, c.scripts)
		})
	}
}

// documentScript creates a Document for Initial in Bytes or code points, with the missing-token limit
// Missing, parses it, and parses it again after each of Edits.
type documentScript struct {
	Bytes   bool
	Missing int
	Initial string
	Edits   []documentEditStep
}

// documentEditStep replaces [Start, End) of the text of a Document with Text.
type documentEditStep struct {
	Start, End int
	Text       string
}

// documentParse is what a parse of a script reports: its compute units and whether it parsed.
type documentParse struct {
	Units uint64
	OK    bool
}

// documentUnitsAgree builds a Document parser for src, runs the scripts on it and on the engine's
// Document, and holds the compute units and the outcome of each parse to the engine's.
func documentUnitsAgree(t *testing.T, goBin, src string, scripts []documentScript) {
	t.Helper()
	documentMethodUnitsAgree(t, goBin, src, scripts, "Parse")
}

// typedDocumentUnitsAgree is documentUnitsAgree for the ParseValue of the generated Document, which
// evaluates the rules to typed values without nodes.
func typedDocumentUnitsAgree(t *testing.T, goBin, src string, scripts []documentScript) {
	t.Helper()
	documentMethodUnitsAgree(t, goBin, src, scripts, "ParseValue")
}

// documentMethodUnitsAgree is documentUnitsAgree for the method of the generated Document that parses.
func documentMethodUnitsAgree(t *testing.T, goBin, src string, scripts []documentScript, method string) {
	t.Helper()
	typed := method == "ParseValue"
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
	write("go.mod", []byte(codegentest.GoMod("docunits")))
	files, err := codegentest.Generate(t, g, common.GenOptions{Module: "docunits/g", Package: "g", Start: "main", Lib: common.LibEmbed, Types: typed, Document: true})
	if err != nil {
		t.Fatal(err)
	}
	direct := false
	for _, f := range files {
		write("g/"+f.Path, f.Content)
		direct = direct || strings.Contains(string(f.Content), "// ParseValue directly parses the Document")
	}
	if direct != typed {
		t.Fatalf("%s: a ParseValue that evaluates without nodes: %v", method, direct)
	}
	// The texts go as bytes: JSON strings would replace invalid UTF-8 with U+FFFD.
	type wireEdit struct {
		Start, End int
		Text       []byte
	}
	type wireScript struct {
		Bytes   bool
		Missing int
		Initial []byte
		Edits   []wireEdit
	}
	wire := make([]wireScript, len(scripts))
	for i, s := range scripts {
		wire[i] = wireScript{Bytes: s.Bytes, Missing: s.Missing, Initial: []byte(s.Initial)}
		for _, e := range s.Edits {
			wire[i].Edits = append(wire[i].Edits, wireEdit{e.Start, e.End, []byte(e.Text)})
		}
	}
	data, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	write("scripts.json", data)
	write("main.go", []byte(strings.Replace(`package main

import (
	"encoding/json"
	"fmt"
	"os"

	"docunits/g"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type script struct {
	Bytes   bool
	Missing int
	Initial []byte
	Edits   []struct {
		Start, End int
		Text       []byte
	}
}

func main() {
	data, err := os.ReadFile("scripts.json")
	if err != nil {
		panic(err)
	}
	var scripts []script
	if err := json.Unmarshal(data, &scripts); err != nil {
		panic(err)
	}
	var out [][]any
	for _, s := range scripts {
		opts := []sxirruntime.ParseOption{g.WithUnit(g.CodePoints)}
		if s.Bytes {
			opts[0] = g.WithUnit(g.Bytes)
		}
		if s.Missing > 0 {
			opts = append(opts, sxirruntime.WithMissingTokens(s.Missing))
		}
		d, err := g.NewDocument(string(s.Initial), opts...)
		if err != nil {
			panic(err)
		}
		var parses []any
		for i := 0; ; i++ {
			var n uint64
			_, err := d.METHOD(sxirruntime.WithComputeReport(&n))
			parses = append(parses, map[string]any{"Units": n, "OK": err == nil})
			if i == len(s.Edits) {
				break
			}
			e := s.Edits[i]
			if err := d.Edit(e.Start, e.End, string(e.Text)); err != nil {
				panic(err)
			}
		}
		out = append(out, parses)
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
}
`, "METHOD", method, 1)))
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod -trimpath", "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got [][]documentParse
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if len(got) != len(scripts) {
		t.Fatalf("%d results for %d scripts:\n%s", len(got), len(scripts), out)
	}
	prog := mustCompile(t, src)
	for i, s := range scripts {
		o := engine.ParseOptions{Unit: input.CodePoints, MissingTokens: s.Missing}
		if s.Bytes {
			o.Unit = input.Bytes
		}
		d, err := prog.NewDocumentWith("main", s.Initial, o)
		if err != nil {
			t.Fatal(err)
		}
		for k := 0; ; k++ {
			var want documentParse
			o.ComputeReport = &want.Units
			_, err := d.ParseWith(o)
			want.OK = err == nil
			if k >= len(got[i]) {
				t.Fatalf("script %d: %d parses, want %d", i, len(got[i]), len(s.Edits)+1)
			}
			if got[i][k] != want {
				t.Errorf("script %d (%q, edits %v), parse %d of %q: the generated Document reported %+v, the engine's %+v", i, s.Initial, s.Edits[:k], k, d.Text(), got[i][k], want)
			}
			if k == len(s.Edits) {
				break
			}
			e := s.Edits[k]
			if err := d.Edit(e.Start, e.End, e.Text); err != nil {
				t.Fatal(err)
			}
		}
	}
}
