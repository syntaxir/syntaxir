package libgo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"
)

// failingImporter makes the type check of the library leave the names of other packages without a type.
type failingImporter struct{}

func (failingImporter) Import(path string) (*types.Package, error) {
	return types.NewPackage(path, path[strings.LastIndex(path, "/")+1:]), nil
}

// TestSharedListKidsReadThroughAccessor checks that no code of the library reads the Kids field of a list that
// records share (TRun), directly or through its embedded TSeq: the field is nil there, so such a read would take a
// list for an empty one. TKids, tkidsLen and at read the elements. An assignment to the field, or to one of its elements,
// is no read. The last file that the test checks is planted, with one read of each kind: the control that it sees them.
func TestSharedListKidsReadThroughAccessor(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	const planted = "planted.go"
	fset := token.NewFileSet()
	var files []*ast.File
	parse := func(name string, src any) {
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	for _, e := range entries {
		if name := e.Name(); !e.IsDir() && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			parse(name, nil)
		}
	}
	parse(planted, "package libgo\nfunc planted(r *TRun) int { return len(r.Kids) + len(r.TSeq.Kids) }\n")
	info := &types.Info{Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}
	conf := types.Config{Importer: failingImporter{}, Error: func(error) {}} // (the names of other packages have no type)
	conf.Check("libgo", fset, files, info)

	named := func(x ast.Expr) string {
		typ := info.Types[x].Type
		if p, ok := typ.(*types.Pointer); ok {
			typ = p.Elem()
		}
		if n, ok := typ.(*types.Named); ok {
			return n.Obj().Name()
		}
		return ""
	}
	ofShared := func(s *ast.SelectorExpr) bool {
		if named(s.X) == "TRun" {
			return true
		}
		in, ok := s.X.(*ast.SelectorExpr)
		return ok && in.Sel.Name == "TSeq" && named(in.X) == "TRun"
	}
	ordinary, found := 0, 0
	for _, f := range files {
		written := map[*ast.SelectorExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			if a, ok := n.(*ast.AssignStmt); ok {
				for _, l := range a.Lhs {
					if ix, ok := l.(*ast.IndexExpr); ok {
						l = ix.X
					}
					if s, ok := l.(*ast.SelectorExpr); ok {
						written[s] = true
					}
				}
			}
			s, ok := n.(*ast.SelectorExpr)
			if !ok || s.Sel.Name != "Kids" || written[s] || info.Selections[s] == nil || info.Selections[s].Kind() != types.FieldVal {
				return true
			}
			pos := fset.Position(s.Pos())
			switch {
			case !ofShared(s):
				ordinary++
			case pos.Filename == planted:
				found++
			default:
				t.Errorf("%s reads the Kids field of a shared list; read its elements through TKids, tkidsLen or at", pos)
			}
			return true
		})
	}
	if found != 2 {
		t.Fatalf("the check sees %d of the 2 planted reads", found)
	}
	if ordinary == 0 {
		t.Fatal("no read of the Kids field of a TSeq found: the check does not see the library")
	}
}
