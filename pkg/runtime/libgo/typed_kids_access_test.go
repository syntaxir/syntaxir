package libgo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// TestTSeqKidsReadThroughAccessor checks that the Kids field of a TSeq is read only by its accessors:
// TKids materializes a lazy node's children once, and kidsLen, kidAt and TItems read the length, one
// child and the children of a node without materializing them. A read of the field anywhere else would take the children of a lazy node before
// the walk that made them has ended or before a reader asks for them, so the test rejects it. A call of a
// method named Kids (Parser.Kids) is not a read of the field. An assignment to the field (or to one of
// its elements) builds the children of a node that is being made, which materializes nothing, so it is
// not a read either.
func TestTSeqKidsReadThroughAccessor(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	reads := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		calls := map[*ast.SelectorExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if s, ok := n.Fun.(*ast.SelectorExpr); ok {
					calls[s] = true
				}
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					if ix, ok := l.(*ast.IndexExpr); ok {
						l = ix.X
					}
					if s, ok := l.(*ast.SelectorExpr); ok {
						calls[s] = true
					}
				}
			}
			return true
		})
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			accessor := fd.Name.Name == "TKids" || fd.Name.Name == "kidsLen" || fd.Name.Name == "kidAt" || fd.Name.Name == "TItems"
			ast.Inspect(fd, func(n ast.Node) bool {
				s, ok := n.(*ast.SelectorExpr)
				if !ok || s.Sel.Name != "Kids" || calls[s] {
					return true
				}
				reads++
				if !accessor {
					t.Errorf("%s: %s reads the Kids field of a node at %s; read it through TKids",
						name, fd.Name.Name, fset.Position(s.Pos()))
				}
				return true
			})
		}
	}
	if reads == 0 {
		t.Fatal("no read of the Kids field found: the check does not see the library")
	}
}
