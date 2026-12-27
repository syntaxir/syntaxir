package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// sharedRowsCase is a grammar whose strict program differs from the program in the rules a and s, the
// leaders of a cycle that the skip of s calls, which the strict pass leaves out (s is memoized there),
// and whose insertion program differs in t, which inserts: the rows of t are equal in the program and
// the strict program, and those of a and s are not.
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
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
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
		"insRules[2]": false, "insTrules[2]": false,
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
	for _, line := range []string{"\tstrictRules[2] = rules[2]\n", "\tstrictTrules[2] = trules[2]\n", "\tstrictRecRules[2] = recRules[2]\n"} {
		if !strings.Contains(src, line) {
			t.Errorf("the parser does not share the row: no %q", line)
		}
	}
	for _, line := range []string{"\tstrictRules[2].Body =", "\tstrictRulesTraced[2].Body =", "\tstrictRules[1] = rules[1]\n"} {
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
