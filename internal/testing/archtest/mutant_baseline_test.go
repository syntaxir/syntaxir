package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// overlayRunners are the functions of test code outside package mutanttest that give the go command an overlay, by
// file and name.
var overlayRunners = map[string]string{
	"pkg/runtime/libgo/conformance_test.go TestLibExecConformance": "adds the conformance tests to the library, with no mutant",
	"internal/testing/examinedref/mutants_long_test.go runOracle":  "its verdict takes the shapes that fail with the mutant and not without it",
}

// overlayScope reports whether TestMutantsRunAfterABaseline reads the file: test code, but for package mutanttest,
// which holds the rule, and this file, which names the flag.
func overlayScope(name string) bool {
	return childExecScope(name) && !strings.HasPrefix(name, "internal/testing/mutanttest/") && name != "internal/testing/archtest/mutant_baseline_test.go"
}

// baselineFacts are what TestMutantsRunAfterABaseline reads in a file.
type baselineFacts struct {
	overlays []string        // the functions with a string that holds the flag -overlay, "" outside of one
	checked  []string        // the values of the fields CheckedBy, "" for one that is no string literal
	checks   map[string]bool // the functions that call a method Check
}

func readBaselineFacts(name string, src []byte) (baselineFacts, error) {
	facts := baselineFacts{checks: map[string]bool{}}
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		return facts, err
	}
	text := func(e ast.Expr) string {
		if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, _ := strconv.Unquote(lit.Value)
			return s
		}
		return ""
	}
	for _, d := range f.Decls {
		in := ""
		if fn, ok := d.(*ast.FuncDecl); ok {
			in = fn.Name.Name
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if strings.Contains(text(n), "-overlay") && !slices.Contains(facts.overlays, in) {
					facts.overlays = append(facts.overlays, in)
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && k.Name == "CheckedBy" {
					facts.checked = append(facts.checked, text(n.Value))
				}
			case *ast.CallExpr:
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Check" {
					facts.checks[in] = true
				}
			}
			return true
		})
	}
	return facts, nil
}

// TestMutantsRunAfterABaseline checks that the runs of go test on mutated sources go through mutanttest.Batch or
// mutanttest.Tests, which run the same tests without the mutant first: no other test code gives the go command the
// flag -overlay, but for overlayRunners. A mutanttest.Tests whose check is in another test (CheckedBy) names a test of
// its package that calls Check.
//
// It does not see the negative controls that start no go test on changed sources: those that change a table in the
// process, or generate parsers against a changed copy of a library. The test that such a control belongs to runs the
// same comparison on the code as it is.
func TestMutantsRunAfterABaseline(t *testing.T) {
	checks, named := map[string]bool{}, map[string]string{}
	found := map[string]bool{}
	err := filepath.WalkDir(moduleRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); p != moduleRoot && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(moduleRoot, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !strings.HasSuffix(rel, ".go") || !overlayScope(rel) {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		facts, err := readBaselineFacts(rel, src)
		if err != nil {
			return err
		}
		for _, fn := range facts.overlays {
			key := rel + " " + fn
			found[key] = true
			if overlayRunners[key] == "" {
				t.Errorf("%s: %s gives the go command an overlay: run mutants through mutanttest.Batch or mutanttest.Tests", rel, fn)
			}
		}
		for fn := range facts.checks {
			checks[path.Dir(rel)+" "+fn] = true
		}
		for _, test := range facts.checked {
			named[path.Dir(rel)+" "+test] = rel
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range overlayRunners {
		if !found[key] {
			t.Errorf("overlayRunners names %s, which gives the go command no overlay", key)
		}
	}
	if len(named) == 0 {
		t.Error("found no mutanttest.Tests with CheckedBy")
	}
	for key, file := range named {
		if _, test, _ := strings.Cut(key, " "); !strings.HasPrefix(test, "Test") || !checks[key] {
			t.Errorf("%s: CheckedBy names %q, which is no test of the package that calls Check", file, test)
		}
	}
}

// TestBaselineFacts checks what TestMutantsRunAfterABaseline reads in a file.
func TestBaselineFacts(t *testing.T) {
	facts, err := readBaselineFacts("x_test.go", []byte(`package x

var flag = "-overlay"

var tests = Tests{CheckedBy: "TestOther"}

// TestComment names -overlay only here.
func TestComment(t *testing.T) { tests.Check(t) }

func TestRun(t *testing.T) { run("go", "test", "-overlay="+file, "-overlay") }

func TestName(t *testing.T) { _ = Tests{CheckedBy: name} }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprintf("%q %q %v", facts.overlays, facts.checked, facts.checks), `["" "TestRun"] ["TestOther" ""] map[TestComment:true]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
