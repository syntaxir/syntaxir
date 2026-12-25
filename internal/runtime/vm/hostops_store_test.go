package vm

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// hostStores returns the number of stores through at in src, and the ones that break the rule of
// hostOp: the bank is read from fr at the store, and no call makes the value while the destination is
// already taken. len and b2i start no run.
func hostStores(t *testing.T, src []byte) (stores int, faults []string) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "hostops.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	callee := func(e ast.Expr) (*ast.CallExpr, string) {
		c, ok := e.(*ast.CallExpr)
		if !ok {
			return nil, ""
		}
		id, ok := c.Fun.(*ast.Ident)
		if !ok {
			return c, ""
		}
		return c, id.Name
	}
	ast.Inspect(f, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		stored := false
		for _, l := range as.Lhs {
			star, ok := l.(*ast.StarExpr)
			if !ok {
				continue
			}
			c, name := callee(star.X)
			if name != "at" {
				continue
			}
			stored = true
			stores++
			var bank *ast.Ident
			if sel, ok := c.Args[0].(*ast.SelectorExpr); ok {
				bank, _ = sel.X.(*ast.Ident)
			}
			if bank == nil || bank.Name != "fr" {
				faults = append(faults, fset.Position(as.Pos()).String()+": the bank is not read from fr")
			}
		}
		if !stored {
			return true
		}
		for _, r := range as.Rhs {
			ast.Inspect(r, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				if c, name := callee(e); c != nil && name != "at" && name != "len" && name != "b2i" {
					faults = append(faults, fset.Position(as.Pos()).String()+": a call makes the value of the store")
				}
				return true
			})
		}
		return true
	})
	return stores, faults
}

// TestHostOpComputesBeforeStoring holds every case of hostOp to the rule that
// TestHostOpStoresAfterNestedRun observes on one. It reads the source because most cases cannot start
// a nested run today (the action expression of a predicate or binding has no operation that calls a
// rule), so no run would tell the two orders apart.
func TestHostOpComputesBeforeStoring(t *testing.T) {
	src, err := os.ReadFile("hostops.go")
	if err != nil {
		t.Fatal(err)
	}
	stores, faults := hostStores(t, src)
	if stores == 0 || len(faults) != 0 {
		t.Fatalf("%d stores, faults:\n%s", stores, strings.Join(faults, "\n"))
	}
	const ordered = "v := b2i(vm.predicate(p, in.k))\n\t\t*at(fr.w, r[0]) = v\n"
	if n := strings.Count(string(src), ordered); n != 1 {
		t.Fatalf("hostops.go has %d copies of the predicate's store, not one", n)
	}
	for _, broken := range []string{
		"*at(fr.w, r[0]) = b2i(vm.predicate(p, in.k))\n",
		"v := b2i(vm.predicate(p, in.k))\n\t\t*at(w, r[0]) = v\n",
	} {
		if _, faults := hostStores(t, []byte(strings.Replace(string(src), ordered, broken, 1))); len(faults) == 0 {
			t.Errorf("no fault for %q", broken)
		}
	}
}
