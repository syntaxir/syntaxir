package print_test

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"go/types"
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/typecheck"
)

// TestGeneratedTypesNamingMissing type-checks the types package and the parser of grammars that
// name the type missing without #missing, wherever a grammar can name a type: the types package
// declares Missing for them.
func TestGeneratedTypesNamingMissing(t *testing.T) {
	t.Parallel()
	const module = "example.com/p"
	// One type check at a time, so the cases share the export data and run in turn.
	fset := token.NewFileSet()
	deps := typecheck.Importer(fset)
	for _, c := range codegentest.MissingTypeCases() {
		t.Run(c.Name, func(t *testing.T) {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			files, err := codegentest.Generate(t, g, common.GenOptions{Package: "p", Start: "main", Lib: common.LibImport, Types: true, Module: module})
			if err != nil {
				t.Fatal(err)
			}
			parsed := map[string][]*goast.File{}
			for _, f := range files {
				if !strings.HasSuffix(f.Path, ".go") {
					continue
				}
				pf, err := goparser.ParseFile(fset, f.Path, f.Content, 0)
				if err != nil {
					t.Fatalf("%s: %v", f.Path, err)
				}
				dir := path.Join(module, path.Dir(f.Path))
				parsed[dir] = append(parsed[dir], pf)
			}
			var typesPkg *types.Package
			conf := types.Config{Importer: importerFunc(func(p string) (*types.Package, error) {
				if p == module+"/types" {
					return typesPkg, nil
				}
				return deps.Import(p)
			})}
			for _, dir := range []string{module + "/types", module} {
				if len(parsed[dir]) == 0 {
					t.Fatalf("no files of %s", dir)
				}
				pkg, err := conf.Check(dir, fset, parsed[dir], nil)
				if err != nil {
					t.Fatalf("%s: %v\n%s", dir, err, c.Src)
				}
				typesPkg = pkg
			}
		})
	}
}
