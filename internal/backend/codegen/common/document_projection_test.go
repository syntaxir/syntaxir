package common_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// documentProjectionCases are grammars whose long repetition the programs project (a list read only
// as map($xs, (x) => x.$s)): one whose element values hold no position, which a reparse moves past
// an edit, and one whose element values are positions, which it does not move.
var documentProjectionCases = []documentStatsCase{
	{"projected list", `@start
rule main = xs:(-";"* s:item)* ";"* $$ => map($xs, (x) => x.$s)
rule item = id ("=" [0-9]+)? / "(" main ")"
rule id = [a-z]+ #atomic`,
		strings.Repeat("a;bb=1;c;", 12),
		[]string{"x;", "y=2;", "q", "k", "3", "(z;)", "w;", "ab;", "c=4;", ";"}},
	{"projected positions", `type At = { At int }
@start
rule main = xs:(-";"* s:at)* ";"* $$ => map($xs, (x) => x.$s)
rule at At = w:[a-z]+ #atomic => At{At: $w.Start}`,
		strings.Repeat("ab;c;def;", 12),
		[]string{"x;", "q", "k", "w;", "ab;", ";", "zz"}},
}

// TestDocumentRunsAcrossProjections runs the same edits on the Documents of every backend of a
// grammar with a projected repetition, with projections and with the setting projections off, and
// requires, after each parse, the statistics (evaluations, reuses, memo hits and resumed elements
// of repetitions), the compute units, the end of the result, the success and the tree of the
// engine's Document of the program without projections. A projection is an optimization: the units
// are the exact Cost of the grammar as written (Compute Units in spec/runtime/parsing.md) and the
// results a reparse reuses are part of what a Document reports (Statistics in
// spec/runtime/documents.md), so neither may depend on it.
func TestDocumentRunsAcrossProjections(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("compares compute units, which the reference build does not count")
	}
	// The fixtures report their compute units, which takes limit controls.
	codegentest.NeedsBudgetControls(t)
	tooltest.RequireNode(t)
	if testing.Short() {
		t.Skip("builds a generated Go program")
	}
	const fields = "evaluated reused memo-hits resumed units end failed tree"
	for _, c := range documentProjectionCases {
		t.Run(c.name, func(t *testing.T) {
			g, err := parser.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			requireResumedProjection(t, g)
			script := documentStatsScriptOf(t, c)
			data, err := json.Marshal(script)
			if err != nil {
				t.Fatal(err)
			}
			want, resumed := documentProjectionEngine(t, g, entry.Options{Compile: check.Options{NoProjections: true}}, engine.Closure, script)
			if resumed == 0 {
				t.Fatal("the Document of the program without projections resumed no element of a repetition")
			}
			off, err := pass.Settings{}.With(elaborate.Projections, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []struct {
				name string
				s    pass.Settings
				opt  map[string]int
			}{{"", pass.Settings{}, nil}, {" with projections off", off, map[string]int{elaborate.Projections: 0}}} {
				for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
					got, _ := documentProjectionEngine(t, g, entry.Options{Settings: v.s}, b, script)
					compareDocumentStats(t, "without projections", want, fmt.Sprintf("engine %v%s", b, v.name), got, fields)
				}
				compareDocumentStats(t, "without projections", want, "Go"+v.name, documentProjectionGo(t, g, string(data), v.opt), fields)
				compareDocumentStats(t, "without projections", want, "TypeScript"+v.name, documentProjectionTS(t, g, string(data), v.opt), fields)
			}
		})
	}
}

// requireResumedProjection fails t unless the program of g has a projected repetition that a
// Document parse resumes, which the test is about.
func requireResumedProjection(t *testing.T, g *ast.Grammar) {
	t.Helper()
	prog, err := compiletest.Compile(g, check.Options{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := elaborate.CoreFrom(prog, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Rules {
		found := false
		if r != nil {
			core.Walk(r.Body, func(n core.Node) {
				if rep, ok := n.(*core.Repeat); ok && rep.Project != "" && rep.Resume != 0 {
					found = true
				}
			})
		}
		if found {
			return
		}
	}
	t.Fatal("the program has no resumed projected repetition")
}

// documentProjectionEngine runs the script on an engine Document of g compiled with opts on the
// backend b and returns what it prints for each parse, and the elements resumed in all.
func documentProjectionEngine(t *testing.T, g *ast.Grammar, opts entry.Options, b engine.Backend, script documentStatsScript) (string, int) {
	t.Helper()
	prog, err := entry.Compile(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	var units uint64
	d, err := prog.NewDocumentWith("main", script.Text, engine.ParseOptions{Backend: b, ComputeReport: &units})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	resumed := 0
	show := func() {
		n, err := d.Parse()
		end := -1
		if n != nil {
			end = n.End()
		}
		s := d.Stats()
		resumed += s.ResumedElements
		tree := "-"
		if n != nil {
			tree = n.String()
		}
		fmt.Fprintln(&out, s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, units, end, err != nil, tree)
	}
	show()
	for _, e := range script.Edits {
		if err := d.Edit(e[0].(int), e[1].(int), e[2].(string)); err != nil {
			fmt.Fprintln(&out, "edit", err)
		}
		show()
	}
	return out.String(), resumed
}

// documentProjectionGo runs the script data on the Document of the generated Go parser of g,
// generated with the optimizations opt (common.GenOptions.Opt), and returns what it prints for each
// parse, as documentProjectionEngine does.
func documentProjectionGo(t *testing.T, g *ast.Grammar, data string, opt map[string]int) string {
	t.Helper()
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true, Opt: opt})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":       codegentest.GoMod("fixture"),
		"parser.go":    string(code),
		"main/main.go": strings.Replace(documentProjectionMain, "SCRIPT", strconv.Quote(data), 1),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// documentProjectionMain is the program that runs a script on the Document of a generated Go
// parser, reporting the compute units of each parse.
const documentProjectionMain = `package main

import (
	"encoding/json"
	"fmt"

	p "fixture"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

const data = SCRIPT

func main() {
	var c struct {
		Text  string
		Edits [][3]any
	}
	if err := json.Unmarshal([]byte(data), &c); err != nil {
		panic(err)
	}
	d, err := p.NewDocument(c.Text)
	if err != nil {
		panic(err)
	}
	show := func() {
		var units uint64
		n, err := d.Parse(sxirruntime.WithComputeReport(&units))
		end := -1
		if n != nil {
			end = n.End()
		}
		s := d.Stats()
		tree := "-"
		if n != nil {
			tree = n.String()
		}
		fmt.Println(s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, units, end, err != nil, tree)
	}
	show()
	for _, e := range c.Edits {
		if err := d.Edit(int(e[0].(float64)), int(e[1].(float64)), e[2].(string)); err != nil {
			fmt.Println("edit", err)
		}
		show()
	}
}
`

// documentProjectionTS runs the script on a Document of the generated TypeScript parser of g,
// generated with the optimizations opt, and returns what it prints for each parse, as
// documentProjectionEngine does.
func documentProjectionTS(t *testing.T, g *ast.Grammar, script string, opt map[string]int) string {
	t.Helper()
	return codegentest.RunTSGrammarScriptWith(t, g, `import { createDocument } from "./parser.ts";
const c = `+script+`;
const d = createDocument(c.Text).document;
const show = () => { const u = { units: 0 }; const r = d.parse({ computeReport: u }); const s = d.stats(); console.log(s.evaluated, s.reused, s.memoHits, s.resumedElements, u.units, r.node === null ? -1 : r.node.end, r.error !== null, r.node === null ? "-" : r.node.toString()); };
show();
for (const e of c.Edits) {
  const err = d.edit(e[0], e[1], e[2]);
  if (err !== null) console.log("edit", String(err));
  show();
}
`, common.GenOptions{Start: "main", Document: true, Opt: opt})
}
