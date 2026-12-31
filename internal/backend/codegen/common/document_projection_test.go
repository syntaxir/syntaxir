package common_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/childexec"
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
// grammar with a projected repetition and requires, after each parse, the statistics (evaluations,
// reuses, memo hits and resumed elements of repetitions), the compute units, the end of the result,
// the success and the tree of the closure engine's Document. The projection is part of the
// evaluation that the specification defines (Evaluations of Rules in spec/runtime/parsing.md): it
// decides which calls evaluate value-free twins, and so the units. It does not change which elements
// a reparse resumes, so the Document of the program without projections resumes as many.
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
			want, resumed := documentProjectionEngine(t, c.src, check.Options{}, engine.Closure, script)
			if resumed == 0 {
				t.Fatal("the Document of the program resumed no element of a repetition")
			}
			if _, plain := documentProjectionEngine(t, c.src, check.Options{NoProjections: true}, engine.Closure, script); plain != resumed {
				t.Errorf("the Document of the program without projections resumed %d elements, the program %d", plain, resumed)
			}
			for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
				got, _ := documentProjectionEngine(t, c.src, check.Options{}, b, script)
				compareDocumentStats(t, "closure", want, fmt.Sprintf("engine %v", b), got, fields)
			}
			compareDocumentStats(t, "closure", want, "Go", documentProjectionGo(t, g, string(data)), fields)
			compareDocumentStats(t, "closure", want, "TypeScript", documentProjectionTS(t, g, string(data)), fields)
		})
	}
}

// movedListGrammar has two blocks whose long lists a reparse builds from the runs of the last parse, so that
// they share the spans of its lists, and which it moves when an edit before them changes the length of the
// text: the action of the start rule indexes these lists, reads the positions of their elements, goes over
// them and casts them, and a predicate of the block casts the list too.
const movedListGrammar = `@start
rule main = h:head a:block b:block $$ => list(
  $a[0], $a[len($a) - 1], $a[0].Start, $a[len($a) / 2].Start, $a[len($a) - 1].Start, len($a.(node[[]node[string]])),
  $b[0], $b[len($b) - 1], $b[0].Start, $b[len($b) / 2].Start, $b[len($b) - 1].Start, len($b.(node[[]node[string]])),
  map($b, (x) => x.Start), $b.(node[[]node[string]]))
rule head = [a-z]* #atomic "\n"
rule block = "{" xs:id+ "}" {len($xs.(node[[]node[string]])) > 0} => $xs
rule id = ([a-z]+ ";") #atomic`

// TestDocumentActionsReadMovedLists runs the same edits on the Documents of every backend of a grammar whose
// actions index and cast lists that share spans with an earlier parse and that an edit moved, and requires
// the tree and the error of a parse of the same text from scratch after each edit, and on every backend the
// statistics, the compute units, the end of the result, the success and the tree of the closure engine's
// Document.
func TestDocumentActionsReadMovedLists(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("compares compute units, which the reference build does not count")
	}
	codegentest.NeedsBudgetControls(t)
	block := "{" + strings.Repeat("a;bb;c;def;", 20) + "}"
	c := documentStatsCase{"moved lists", movedListGrammar, "head\n" + block + block,
		[]string{"x;", "q", "k", "w;", "ab;", "zz;y;"}}
	script := documentStatsScriptOf(t, c)
	// Edits of the first line move both blocks, after edits of both lists: each list is then one that shares
	// its spans, under the distance of the move.
	second := len("head\n") + len(block) + 1
	moves := [][3]any{{second + 22, second + 22, "new;"}, {second + 44, second + 46, ""}, {30, 30, "one;"},
		{0, 0, "long"}, {2, 5, ""}, {30, 34, ""}, {1, 1, "x"}}
	for _, s := range []documentStatsScript{{Text: c.text, Edits: moves}, script} {
		want, resumed := documentProjectionEngine(t, c.src, check.Options{}, engine.Closure, s)
		if resumed == 0 {
			t.Fatal("the Document resumed no element of a repetition")
		}
		requireFreshTrees(t, c.src, s, want)
		const fields = "evaluated reused memo-hits resumed units end failed tree"
		for _, b := range []engine.Backend{engine.Bytecode, engine.BytecodeIterative} {
			got, _ := documentProjectionEngine(t, c.src, check.Options{}, b, s)
			compareDocumentStats(t, "closure", want, fmt.Sprintf("engine %v", b), got, fields)
		}
		if testing.Short() {
			continue
		}
		tooltest.RequireNode(t)
		g, err := parser.Parse(c.src)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		compareDocumentStats(t, "closure", want, "Go", documentProjectionGo(t, g, string(data)), fields)
		compareDocumentStats(t, "closure", want, "TypeScript", documentProjectionTS(t, g, string(data)), fields)
	}
}

// requireFreshTrees fails t unless each parse that out reports, as documentProjectionEngine prints the
// parses of the script s on a Document of src, ends as a parse of the same text from scratch does: with its
// end, its success and its tree.
func requireFreshTrees(t *testing.T, src string, s documentStatsScript, out string) {
	t.Helper()
	prog := compileBare(t, src)
	text, matched := []rune(s.Text), 0
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(s.Edits)+1 {
		t.Fatalf("%d parses reported, want %d:\n%s", len(lines), len(s.Edits)+1, out)
	}
	for i, line := range lines {
		if i > 0 {
			e := s.Edits[i-1]
			text = append(append(append([]rune{}, text[:e[0].(int)]...), []rune(e[2].(string))...), text[e[1].(int):]...)
		}
		n, err := prog.ParseWith("main", string(text), engine.ParseOptions{})
		end, tree := -1, "-"
		if n.IsValid() {
			end, tree = n.End(), n.String()
		}
		if err == nil {
			matched++
		}
		if want := fmt.Sprintln(end, err != nil, tree); !strings.HasSuffix(line+"\n", " "+want) {
			t.Errorf("parse %d of the Document: %s\nfrom scratch: %s", i, line, want)
		}
	}
	if matched == 0 {
		t.Error("no text of the script matches")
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

// documentProjectionEngine runs the script on an engine Document of src compiled with opts on the
// backend b and returns what it prints for each parse, and the elements resumed in all.
func documentProjectionEngine(t *testing.T, src string, opts check.Options, b engine.Backend, script documentStatsScript) (string, int) {
	t.Helper()
	var units uint64
	d, err := compileBare(t, src, opts).NewDocumentWith("main", script.Text, engine.ParseOptions{Backend: b, ComputeReport: &units})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	resumed := 0
	show := func() {
		n, err := d.Parse()
		end := -1
		if n.IsValid() {
			end = n.End()
		}
		s := d.Stats()
		resumed += s.ResumedElements
		tree := "-"
		if n.IsValid() {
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

// documentProjectionGo runs the script data on the Document of the generated Go parser of g and
// returns what it prints for each parse, as documentProjectionEngine does.
func documentProjectionGo(t *testing.T, g *ast.Grammar, data string) string {
	t.Helper()
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true})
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
	cmd := childexec.Command("go", "run", "./main")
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
		if n.IsValid() {
			end = n.End()
		}
		s := d.Stats()
		tree := "-"
		if n.IsValid() {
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

// documentProjectionTS runs the script on a Document of the generated TypeScript parser of g and
// returns what it prints for each parse, as documentProjectionEngine does.
func documentProjectionTS(t *testing.T, g *ast.Grammar, script string) string {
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
`, common.GenOptions{Start: "main", Document: true})
}
