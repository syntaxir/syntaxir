package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// sharedRowsCase is a grammar whose strict program differs from the program in the rules a and s, the
// leaders of a cycle that the skip of s calls, which the strict pass leaves out (s is memoized there),
// and whose insertion program differs in t, which inserts. The printer inlines t into s and a, so the
// rows of t have no body of their own and are equal in every table, and the insertion rows of a and s,
// which insert, are not.
var sharedRowsCase = passCase{"shared rows", "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = \"(\" #recover(skip=s \"z\") / a / t\nrule t = \"q\" \";\" #missing \"y\"",
	"s", []string{"axw", "ax", "a", "q;y", "q;", "q", "(axz", "(qz", "(x"}, passModes}

// TestGeneratedRowSharing checks the sharing of the rows of the tables of the insertion and the strict
// program (print.RowSharing): the row of a rule is shared where its code is that of the program's row
// and is not where it differs, and the parser with the shared rows parses as the engine does in every
// entry point, observed or not. The mutant that shares the row of s anyway, whose strict code differs,
// must parse differently.
func TestGeneratedRowSharing(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	var mu sync.Mutex
	equal := map[string]bool{}
	var force func(table string, row int) bool
	codegentest.SetGenHooks(t, &print.Hooks{ShareRow: func(table string, row int, eq bool) bool {
		mu.Lock()
		defer mu.Unlock()
		equal[fmt.Sprintf("%s[%d]", table, row)] = eq
		return eq || force != nil && force(table, row)
	}})
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), []passCase{sharedRowsCase}) {
		t.Error(m)
	}
	// The rows are a, s and t, in this order.
	for row, want := range map[string]bool{
		"strictRules[0]": false, "strictRules[1]": false, "strictRules[2]": true,
		"strictRecRules[0]": false, "strictRecRules[1]": false, "strictRecRules[2]": true,
		"strictTrules[0]": false, "strictTrules[1]": false, "strictTrules[2]": true,
		"insRules[0]": false, "insRules[1]": false, "insRules[2]": true,
		"insTrules[0]": false, "insTrules[1]": false, "insTrules[2]": true,
	} {
		got, ok := equal[row]
		if !ok || got != want {
			t.Errorf("%s: equal %v (decided %v), want %v", row, got, ok, want)
		}
	}
	// The generated code of the shared rows: each is the program's row, and its code is not printed.
	g, err := compiletest.Parse(sharedRowsCase.grammar)
	if err != nil {
		t.Fatal(err)
	}
	files, err := codegentest.Generate(t, g, common.GenOptions{Package: "g", Module: "x/g", Start: "s", Recognize: true,
		Types: true, Observability: true, Lib: common.LibImport, KeepComments: true})
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[0].Content)
	for _, line := range []string{"\tstrictRules[2] = rules[2]\n", "\tstrictTrules[2] = trules[2]\n", "\tstrictRecRules[2] = recRules[2]\n",
		"\tinsRules[2] = rules[2]\n", "\tinsTrules[2] = trules[2]\n"} {
		if !strings.Contains(src, line) {
			t.Errorf("the parser does not share the row: no %q", line)
		}
	}
	for _, line := range []string{"\tstrictRules[2].Body =", "\tstrictRulesTraced[2].Body =", "\tstrictRules[1] = rules[1]\n", "\tinsRules[1] = rules[1]\n"} {
		if strings.Contains(src, line) {
			t.Errorf("the parser has %q", line)
		}
	}
	mu.Lock()
	force = func(table string, row int) bool { return strings.HasPrefix(table, "strict") && row == 1 }
	mu.Unlock()
	if len(generatedPassMismatches(t, goBin, codegentest.LibCopy(), []passCase{sharedRowsCase})) == 0 {
		t.Error("mutant sharing the strict rows of s not caught")
	}
}

// twinRowsGrammar has value-free twins of a and c, which the lookaheads call, at other positions in
// the strict program: a is a left-recursion leader only there, so the strict table has the twin of a
// before that of c. The twin of c is the same code in both tables, at different positions.
const twinRowsGrammar = "rule main = &a &c (a / c) $$\nrule a = \"x\" #recover(skip=a \"y\")\nrule c = \"c\" \"d\""

// calledTwinGrammar has the twin of c in the body of b alone, which is the same code in both programs but
// for the position of that twin: 4 in the program, where the strict program has the twin of a, and 5 there.
const calledTwinGrammar = "rule main = (&a b / c) $$\nrule a = \"x\" #recover(skip=a \"y\")\nrule b = &c [a-z]*\nrule c = \"c\" \"d\""

// twinRowsTexts are the texts that a Document of either grammar is edited through, in order.
var twinRowsTexts = []string{"cd", "xy", "x", "cdd", "xyy", "cd"}

// twinRowsMismatches returns the parses of Documents of the grammar, of nodes and of typed values,
// that differ from a parse from scratch of the same text, with the generator hooks h (nil for none).
func twinRowsMismatches(t *testing.T, goBin, grammar string, h *print.Hooks) []string {
	t.Helper()
	if h != nil {
		codegentest.SetGenHooks(t, h)
	}
	g, err := compiletest.Parse(grammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "g", Start: "main", Document: true, Types: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("twinrows", codegentest.LibCopy()))
	write("g/parser.go", string(code))
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"twinrows/g"
)

func show(n any, err error) string {
	data, _ := json.Marshal(n)
	return fmt.Sprintf("%s %v", data, err)
}

func main() {
	opts := []sxirruntime.ParseOption{sxirruntime.WithExpectations()}
	texts := []string{`+strings.Join(quoted(twinRowsTexts), ", ")+`}
	for _, typed := range []bool{false, true} {
		parse := func(d *g.Document) string {
			if typed {
				v, err := d.ParseValue(opts...)
				return show(g.MaterializeValue(v), err)
			}
			return show(d.Parse(opts...))
		}
		scratch := func(text string) string {
			if typed {
				return show(g.ParseValue(text, opts...))
			}
			return show(g.Parse(text, opts...))
		}
		edited, err := g.NewDocument(texts[0], opts...)
		if err != nil {
			panic(err)
		}
		for i, text := range texts {
			if i > 0 {
				if err := edited.Edit(0, len(edited.Text()), text); err != nil {
					panic(err)
				}
			}
			fresh, err := g.NewDocument(text, opts...)
			if err != nil {
				panic(err)
			}
			want := scratch(text)
			for _, d := range []*g.Document{fresh, edited} {
				for range 2 {
					if got := parse(d); got != want {
						fmt.Printf("typed %v, text %q: document %s; from scratch %s\n", typed, text, got, want)
					}
				}
			}
		}
	}
}
`)
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if lines := strings.TrimSpace(string(out)); lines != "" {
		return strings.Split(lines, "\n")
	}
	return nil
}

// TestGeneratedRowSharingPositions checks that row sharing compares the position of a rule row, which
// is the rule's ID and keys its memo entries: a Document of a grammar whose strict program has the twin
// of a rule at another position parses as a parse from scratch, nodes and typed values alike, and the
// mutant that leaves the positions out must parse differently: the strict pass then runs the program's
// code of b, whose call of the twin of c finds the entry of the twin of a.
func TestGeneratedRowSharingPositions(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	for _, grammar := range []string{twinRowsGrammar, calledTwinGrammar} {
		for _, m := range twinRowsMismatches(t, goBin, grammar, nil) {
			t.Error(m)
		}
	}
	t.Run("positionless", func(t *testing.T) {
		if len(twinRowsMismatches(t, goBin, calledTwinGrammar, &print.Hooks{ShareRowsPositionless: true})) == 0 {
			t.Error("mutant sharing the twin of c across positions not caught")
		}
	})
}

// quoted returns the Go literals of the strings ss.
func quoted(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strconv.Quote(s)
	}
	return out
}
