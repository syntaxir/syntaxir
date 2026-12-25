package vm

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"strings"
	"testing"
)

// banks names the register banks of flowRun: its slice fields.
var banks = func() map[string]bool {
	names := map[string]bool{}
	for f := range reflect.TypeFor[flowRun]().Fields() {
		if f.Type.Kind() == reflect.Slice {
			names[f.Name] = true
		}
	}
	return names
}()

// hostStores returns the number of stores through at in src, and what breaks the rule of hostOp: a
// register is stored by "*at(fr.bank, i) = value", where no call makes the value while the destination
// is already taken (len and b2i start no run). A pointer to a register is not kept, and a bank is used
// only through at, neither copied nor indexed, so that no store goes through a bank read before a call.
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
	fault := func(n ast.Node, what string) {
		faults = append(faults, fset.Position(n.Pos()).String()+": "+what)
	}
	// ofRun reports whether e is a field of fr, a bank.
	ofRun := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		id, ok := sel.X.(*ast.Ident)
		return ok && id.Name == "fr"
	}
	// The calls of at whose pointer is followed where it is made, and the banks given to at.
	followed, given := map[ast.Expr]bool{}, map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.StarExpr:
			followed[x.X] = true
		case *ast.CallExpr:
			if _, name := callee(x); name == "at" {
				given[x.Args[0]] = true
				if !followed[x] {
					fault(x, "a pointer to a register is kept")
				}
			}
		case *ast.SelectorExpr:
			if ofRun(x) && banks[x.Sel.Name] && !given[x] {
				fault(x, "a bank is used other than through at")
			}
		case *ast.UnaryExpr:
			if star, ok := x.X.(*ast.StarExpr); ok && x.Op == token.AND {
				if _, name := callee(star.X); name == "at" {
					fault(x, "a pointer to a register is kept")
				}
			}
		}
		var lhs []ast.Expr
		switch x := n.(type) {
		case *ast.AssignStmt:
			lhs = x.Lhs
		case *ast.IncDecStmt:
			lhs = []ast.Expr{x.X}
		default:
			return true
		}
		stored := false
		for _, l := range lhs {
			star, ok := l.(*ast.StarExpr)
			if !ok {
				continue
			}
			c, name := callee(star.X)
			if name != "at" {
				fault(n, "a store goes through a pointer taken earlier")
				continue
			}
			stored = true
			stores++
			if !ofRun(c.Args[0]) {
				fault(n, "the bank is not read from fr")
			}
		}
		as, ok := n.(*ast.AssignStmt)
		if !stored || !ok {
			return true
		}
		for _, r := range as.Rhs {
			ast.Inspect(r, func(n ast.Node) bool {
				e, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				if c, name := callee(e); c != nil && name != "at" && name != "len" && name != "b2i" {
					fault(as, "a call makes the value of the store")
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
		"d := at(fr.w, r[0])\n\t\t*d = b2i(vm.predicate(p, in.k))\n",
		"v := b2i(vm.predicate(p, in.k))\n\t\td := &*at(fr.w, r[0])\n\t\t*d = v\n",
		"fr.w[r[0]] = b2i(vm.predicate(p, in.k))\n",
		"v := b2i(vm.predicate(p, in.k))\n\t\tfr.w[r[0]] += v\n",
		"v := b2i(vm.predicate(p, in.k))\n\t\td := &fr.w[r[0]]\n\t\t*d = v\n",
		"b := fr.w\n\t\tb[r[0]] = b2i(vm.predicate(p, in.k))\n",
	} {
		if _, faults := hostStores(t, []byte(strings.Replace(string(src), ordered, broken, 1))); len(faults) == 0 {
			t.Errorf("no fault for %q", broken)
		}
	}
}
