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
	checked  []checkedBy     // the fields CheckedBy
	checks   map[string]bool // "F X" for each function F that calls X.Check or X().Check
}

// checkedBy is a field CheckedBy: the package-level function or variable whose declaration holds it, and its value, ""
// for one that is no string literal.
type checkedBy struct{ holder, test string }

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
		in, holder := "", ""
		if fn, ok := d.(*ast.FuncDecl); ok {
			in, holder = fn.Name.Name, fn.Name.Name
		}
		ast.Inspect(d, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				if in == "" {
					holder = n.Names[0].Name
				}
			case *ast.BasicLit:
				if strings.Contains(text(n), "-overlay") && !slices.Contains(facts.overlays, in) {
					facts.overlays = append(facts.overlays, in)
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && k.Name == "CheckedBy" {
					facts.checked = append(facts.checked, checkedBy{holder, text(n.Value)})
				}
			case *ast.CallExpr:
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "Check" {
					x := s.X
					if call, ok := x.(*ast.CallExpr); ok {
						x = call.Fun
					}
					if id, ok := x.(*ast.Ident); ok {
						facts.checks[in+" "+id.Name] = true
					}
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
// its package that calls Check on the function or variable that holds the Tests.
//
// It does not cover the controls that change sources another way, such as a changed copy of a library or changed
// generated code, or that change a table in the process: the test that such a control belongs to runs the same
// comparison on the unchanged code. Nor does it see a flag that is put together from parts.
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
		for c := range facts.checks {
			checks[path.Dir(rel)+" "+c] = true
		}
		for _, c := range facts.checked {
			named[path.Dir(rel)+" "+c.test+" "+c.holder] = rel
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
		if f := strings.Split(key, " "); !strings.HasPrefix(f[1], "Test") || !checks[key] {
			t.Errorf("%s: CheckedBy in %s names %q, which is no test of the package that calls Check on %s", file, f[2], f[1], f[2])
		}
	}
}

// TestBaselineFacts checks what TestMutantsRunAfterABaseline reads in a file.
func TestBaselineFacts(t *testing.T) {
	facts, err := readBaselineFacts("x_test.go", []byte(`package x

var flag = "-overlay"

var tests = Tests{CheckedBy: "TestOther"}

func made() *Tests { return &Tests{CheckedBy: "TestMade"} }

func TestMade(t *testing.T) { made().Check(t); a.b.Check(t) }

// TestComment names -overlay only here.
func TestComment(t *testing.T) { tests.Check(t) }

func TestRun(t *testing.T) { run("go", "test", "-overlay="+file, "-overlay") }

func TestName(t *testing.T) { _ = Tests{CheckedBy: name} }
`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fmt.Sprintf("%q %q %v", facts.overlays, facts.checked, facts.checks),
		`["" "TestRun"] [{"tests" "TestOther"} {"made" "TestMade"} {"TestName" ""}] map[TestComment tests:true TestMade made:true]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
