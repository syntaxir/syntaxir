package print_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// staticProtocol are the names of the library that protocol 70 exported for the Operators Rules printed
// per rule (go-static-operators), by the type that declares them ("" for the package): the library's
// own until then, which only the printed functions reference outside the library; and the settled outcomes
// and UndoCaptures of protocol 117, which the settings returned-operators and operator-line-state use.
var staticProtocol = map[string][]string{
	"":                      {"OperatorsRuleAttempt", "OperatorsRuleCarry", "TOperatorsRuleAttempt", "TOperatorsRuleCarry"},
	"OperatorsRuleAttempt":  {"Op", "Frame", "V", "Start", "End", "Env", "Cut", "Errs", "Ins"},
	"TOperatorsRuleAttempt": {"Op", "Frame", "V", "Start", "End", "Env", "Cut", "Errs", "Ins"},
	"OperatorsRuleCarry":    {"FailOp", "FailMin"},
	"TOperatorsRuleCarry":   {"FailOp", "FailMin"},
	"Mark":                  {"Recovered", "Missing"},
	"Parser": {"CutFailed", "NudBound", "AfterEmpty", "Carry", "Saved", "LineResult", "OperatorsRuleBuild", "TakeCarry",
		"KeepCarry", "BacktrackCarry", "RecSince", "Inserting", "NewestMissing", "SetMissingActivation", "ReplayMissing",
		"MissingSince", "Settled", "UndoCaptures"},
	"TParser":  {"TCarry", "Saved", "LineResult", "OperatorsRuleBuild", "TakeCarry", "KeepCarry", "BacktrackCarry", "TSettled", "UndoCaptures"},
	"core":     {"RecAdd"},
	"recEntry": {"None"},
}

// libDeclared returns the names that the library's source declares, by the type that declares them as a
// field or a method ("" for the package's own declarations).
func libDeclared(t *testing.T) map[string]map[string]bool {
	t.Helper()
	dir := filepath.Join(codegentest.ModuleRoot(), "pkg", "runtime", "libgo")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	add := func(typ, name string) {
		if out[typ] == nil {
			out[typ] = map[string]bool{}
		}
		out[typ][name] = true
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					add("", d.Name.Name)
					continue
				}
				recv := d.Recv.List[0].Type
				if s, ok := recv.(*ast.StarExpr); ok {
					recv = s.X
				}
				if id, ok := recv.(*ast.Ident); ok {
					add(id.Name, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					ts, ok := s.(*ast.TypeSpec)
					if !ok {
						continue
					}
					add("", ts.Name.Name)
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, f := range st.Fields.List {
							for _, n := range f.Names {
								add(ts.Name.Name, n.Name)
							}
						}
					}
				}
			}
		}
	}
	return out
}

// TestStaticOperatorsProtocol checks the library names of protocols 70 and 117 (staticProtocol): the library
// declares each, exported, and the printed parsers reference each, so that the protocol exports none
// that printed code does not use; and the printed parsers build against the library, so that they
// reference no unexported name of it. The parsers together use every name: Node and typed tables,
// insertions, recovery and carries, with Documents and observability.
func TestStaticOperatorsProtocol(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	declared := libDeclared(t)
	for typ, names := range staticProtocol {
		for _, n := range names {
			if !declared[typ][n] {
				t.Errorf("the library declares no %s.%s", typ, n)
			}
			if !token.IsExported(n) {
				t.Errorf("%s.%s is not exported", typ, n)
			}
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("codegentest")), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := append(staticEdgeCases(), codegentest.CarryCorpus()[:1]...)
	var printed []string
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for k, o := range []common.GenOptions{{Start: "main", Opt: withoutNodeSettings.Opt},
			{Start: "main", Types: true, Document: true, Observability: true, Opt: withoutNodeSettings.Opt},
			{Start: "main", Types: true, Opt: returnedOperators.Opt},
			{Start: "main", Types: true, Opt: lineStateOpts[1].opts.Opt}} {
			pkg := "p" + string(rune('a'+i)) + string(rune('0'+k))
			printed = append(printed, codegentest.GeneratePackageIn(t, dir, "codegentest", pkg, g, o))
		}
	}
	referenced := map[string]bool{}
	fset := token.NewFileSet()
	for _, src := range printed {
		f, err := parser.ParseFile(fset, "parser.go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				referenced[n.Sel.Name] = true
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok {
					referenced[id.Name] = true
				}
			}
			return true
		})
	}
	for typ, names := range staticProtocol {
		for _, n := range names {
			if !referenced[n] {
				t.Errorf("no printed parser references %s.%s", typ, n)
			}
		}
	}
	goBin := "go"
	cmd := childexec.Command(goBin, "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the printed parsers do not build: %v\n%s", err, codegentest.Clip(string(out), 4000))
	}
}
