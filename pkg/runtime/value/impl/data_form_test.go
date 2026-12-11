package valueimpl

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// A payload longer than MaxLen, 2^32-1, is refused with a panic that names the limit; one of MaxLen
// is not. The guard is checked on the length alone, since a payload past the limit would take more
// than 4 GiB to build.
func TestLengthLimit(t *testing.T) {
	checkLen(math.MaxUint32, "elements")
	defer func() {
		var msg string
		if err, ok := recover().(error); ok {
			msg = err.Error()
		}
		if !strings.Contains(msg, "4294967296 elements") || !strings.Contains(msg, "2^32-1") {
			t.Fatalf("2^32 elements: panic %q, want one that names the count and the limit of 2^32-1", msg)
		}
	}()
	checkLen(math.MaxUint32+1, "elements")
}

// Each setter that stores the length of text, elements or values in the node's length field checks
// it against MaxLen first (checkLen), so that no length wraps. The constructors of the parsers' hot
// paths, NewString, NewElems and InitElems, leave the bound to their callers.
func TestLengthSettersCheckTheLimit(t *testing.T) {
	setters := map[string]bool{"SetText": false, "SetElems": false, "SetChunked": false, "WithValues": false}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			if _, want := setters[fn.Name.Name]; !want {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "checkLen" {
						setters[fn.Name.Name] = true
					}
				}
				return true
			})
		}
	}
	for name, checked := range setters {
		if !checked {
			t.Errorf("%s does not check the length against MaxLen", name)
		}
	}
}

// Every form of payload that a reader of the package tells apart is one that some setter writes,
// and every declared form is written: a form that no setter writes would be a dead branch of every
// reader. A form is written when it is the form argument of setPayload, or is or'ed or stored into
// the flags of a node; it is read when it is a case of a switch or compared with ==.
func TestEveryReadFormIsWritten(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	declared, written, read := map[string]bool{}, map[string]bool{}, map[string]bool{}
	isForm := func(e ast.Expr) (string, bool) {
		id, ok := e.(*ast.Ident)
		if !ok || len(id.Name) < 5 || !strings.HasPrefix(id.Name, "form") || id.Name[4] < 'A' || id.Name[4] > 'Z' || id.Name == "formShift" || id.Name == "formMask" {
			return "", false
		}
		return id.Name, true
	}
	// forms collects the forms that an expression or'ed of flags names.
	var forms func(e ast.Expr, into map[string]bool)
	forms = func(e ast.Expr, into map[string]bool) {
		switch e := e.(type) {
		case *ast.BinaryExpr:
			if e.Op == token.OR {
				forms(e.X, into)
				forms(e.Y, into)
			}
		case *ast.ParenExpr:
			forms(e.X, into)
		default:
			if name, ok := isForm(e); ok {
				into[name] = true
			}
		}
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, f, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for _, name := range n.Names {
					if _, ok := isForm(name); ok {
						declared[name.Name] = true
					}
				}
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "setPayload" && len(n.Args) > 0 {
					forms(n.Args[0], written)
				}
			case *ast.KeyValueExpr:
				if k, ok := n.Key.(*ast.Ident); ok && k.Name == "flags" {
					forms(n.Value, written)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "flags" && i < len(n.Rhs) {
						forms(n.Rhs[i], written)
					}
				}
			case *ast.CaseClause:
				for _, e := range n.List {
					if name, ok := isForm(e); ok {
						read[name] = true
					}
				}
			case *ast.BinaryExpr:
				if n.Op == token.EQL || n.Op == token.NEQ {
					for _, e := range []ast.Expr{n.X, n.Y} {
						if name, ok := isForm(e); ok {
							read[name] = true
						}
					}
				}
			}
			return true
		})
	}
	keys := func(m map[string]bool) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	if len(declared) == 0 || len(read) == 0 {
		t.Fatalf("found no forms: declared %v, read %v", keys(declared), keys(read))
	}
	for _, name := range keys(read) {
		if !written[name] {
			t.Errorf("readers tell apart %s, which no setter writes", name)
		}
	}
	for _, name := range keys(declared) {
		if !written[name] {
			t.Errorf("the form %s is declared but never written", name)
		}
	}
	if !slices.Equal(keys(declared), keys(written)) {
		t.Errorf("written forms %v, declared %v", keys(written), keys(declared))
	}
}
