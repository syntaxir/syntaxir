package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// unmigratedMutantTables are the long-tier test files whose mutants still change source files without
// mutanttest.Edit, so that TestMutantAnchors cannot check their anchors. The list only shrinks: a file that no
// longer matches (its edits became mutanttest.Edit literals) must leave it, and a new table must use
// mutanttest.Edit. Until a file leaves the list, a change of the files it mutates runs its mutants
// (go test -tags sxir_long -run Mutants on the owning package) before it is ready.
var unmigratedMutantTables = []string{
	"internal/analysis/complexity/view_equiv_mutants_long_test.go",
	"internal/backend/codegen/common/recovered_mutants_long_test.go",
	"internal/backend/codegen/golang/print/equal_units_multibyte_long_test.go",
	"internal/backend/codegen/golang/print/gen_stream_memory_window_long_test.go",
	"internal/backend/codegen/golang/print/gengo_action_budget_long_test.go",
	"internal/backend/codegen/golang/print/gengo_examined_long_test.go",
	"internal/backend/codegen/typescript/print/missing_token_long_test.go",
	"internal/runtime/engine/action_exec_mutants_long_test.go",
	"internal/runtime/engine/budget_limit_error_agreement_long_test.go",
	"internal/runtime/engine/budget_limit_error_mutants_long_test.go",
	"internal/runtime/engine/budget_list_take_off_mutants_long_test.go",
	"internal/runtime/engine/call_exec_mutants_long_test.go",
	"internal/runtime/engine/env_recovery_mutants_long_test.go",
	"internal/runtime/engine/prefix_missing_mutants_long_test.go",
	"internal/runtime/engine/store_policy_mutants_long_test.go",
	"internal/runtime/engine/trace_units_mutants_long_test.go",
	"internal/runtime/engine/vm_units_mutants_long_test.go",
	"internal/testing/examinedref/mutants_long_test.go",
	"internal/testing/examinedref/perturb_mutants_long_test.go",
	"internal/testing/opttest/trivia_mutants_long_test.go",
	"pkg/runtime/libgo/units_characters_mutants_long_test.go",
}

// migratedMutantPackages are the packages whose mutant tables are mutanttest.Edit literals: the scan must find
// edits in each, so that a scan that silently finds nothing fails.
var migratedMutantPackages = []string{"internal/backend/codegen/golang/print"}

// generatedParserLibraries are the directories of the libraries that generated parsers carry, whose files the
// tables that mutate a copy of a library name by their base names.
var generatedParserLibraries = []string{"pkg/runtime/libgo", "internal/backend/codegen/typescript/lib"}

const mutanttestPath = "syntaxir.dev/sxir/internal/testing/mutanttest"

// anchorScan is what scanMutantAnchors found: the number of edits it checked per package directory, the
// problems of the edits, and the long-tier test files that change source files without mutanttest.Edit.
type anchorScan struct {
	edits      map[string]int
	problems   []string
	unmigrated []string
}

// scanMutantAnchors parses every Go file under root (slash-separated paths from root; nested modules, testdata,
// and dot directories left out), whatever its build constraints, and checks every mutanttest.Edit literal: its
// File and Old (and Count, if given) must be constant expressions of string literals, constants of the package
// and +, File must name a file, and Old must occur Count times (once when Count is 0) in what read returns for it.
func scanMutantAnchors(root string, read func(file string) ([]byte, error)) (anchorScan, error) {
	scan := anchorScan{edits: map[string]int{}}
	dirs := map[string][]string{}
	library := map[string]bool{} // base names of the source files of the generated-parser libraries
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules") {
				return filepath.SkipDir
			}
			if path != root {
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") {
			dirs[filepath.Dir(path)] = append(dirs[filepath.Dir(path)], path)
		}
		n := d.Name()
		if dir, err := filepath.Rel(root, filepath.Dir(path)); err == nil && slices.Contains(generatedParserLibraries, filepath.ToSlash(dir)) &&
			((strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go")) || strings.HasSuffix(n, ".ts")) {
			library[n] = true
		}
		return nil
	})
	if err != nil {
		return scan, err
	}
	keys := make([]string, 0, len(dirs))
	for d := range dirs {
		keys = append(keys, d)
	}
	sort.Strings(keys)
	for _, dir := range keys {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			return scan, err
		}
		rel = filepath.ToSlash(rel)
		fset := token.NewFileSet()
		files := map[string]*ast.File{}
		consts := map[string]map[string]ast.Expr{} // package name, constant name
		for _, path := range dirs[dir] {
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return scan, err
			}
			files[path] = f
			if consts[f.Name.Name] == nil {
				consts[f.Name.Name] = map[string]ast.Expr{}
			}
			for _, decl := range f.Decls {
				g, ok := decl.(*ast.GenDecl)
				if !ok || g.Tok != token.CONST {
					continue
				}
				for _, spec := range g.Specs {
					v := spec.(*ast.ValueSpec)
					for i, n := range v.Names {
						if i < len(v.Values) {
							consts[f.Name.Name][n.Name] = v.Values[i]
						}
					}
				}
			}
		}
		paths := slices.Sorted(func(yield func(string) bool) {
			for p := range files {
				if !yield(p) {
					return
				}
			}
		})
		for _, path := range paths {
			f := files[path]
			name := filepath.ToSlash(filepath.Join(rel, filepath.Base(path)))
			pkg := consts[f.Name.Name]
			local := ""
			for _, imp := range f.Imports {
				if p, _ := strconv.Unquote(imp.Path.Value); p == mutanttestPath {
					local = "mutanttest"
					if imp.Name != nil {
						local = imp.Name.Name
					}
				}
			}
			edits := editLiterals(f, local)
			for _, cl := range edits {
				scan.edits[rel]++
				if p := checkEdit(cl, pkg, read); p != "" {
					scan.problems = append(scan.problems, fmt.Sprintf("%s: %s", fset.Position(cl.Pos()), p))
				}
			}
			if strings.HasSuffix(name, "_test.go") && longTier(f) && changesSource(f, local, root, library, edits) {
				scan.unmigrated = append(scan.unmigrated, name)
			}
		}
	}
	return scan, nil
}

// editLiterals returns the mutanttest.Edit literals of f, local being the name f imports mutanttest by ("" when
// it does not): those written as mutanttest.Edit{...} or &mutanttest.Edit{...}, and those whose type a slice,
// array or map literal of mutanttest.Edit (or *mutanttest.Edit) leaves out.
func editLiterals(f *ast.File, local string) []*ast.CompositeLit {
	if local == "" {
		return nil
	}
	isEdit := func(e ast.Expr) bool {
		if s, ok := e.(*ast.StarExpr); ok {
			e = s.X
		}
		return isSelector(e, local, "Edit")
	}
	var out []*ast.CompositeLit
	elided := func(e ast.Expr) {
		if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
			e = u.X
		}
		if cl, ok := e.(*ast.CompositeLit); ok && cl.Type == nil {
			out = append(out, cl)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		switch t := cl.Type.(type) {
		case *ast.ArrayType:
			if isEdit(t.Elt) {
				for _, e := range cl.Elts {
					elided(e)
				}
			}
		case *ast.MapType:
			if isEdit(t.Value) {
				for _, e := range cl.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						elided(kv.Value)
					}
				}
			}
		default:
			if isEdit(cl.Type) {
				out = append(out, cl)
			}
		}
		return true
	})
	return out
}

func isSelector(e ast.Expr, pkg, sel string) bool {
	s, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := s.X.(*ast.Ident)
	return ok && x.Name == pkg && s.Sel.Name == sel
}

// checkEdit checks one mutanttest.Edit literal and returns what is wrong with it, or "".
func checkEdit(cl *ast.CompositeLit, consts map[string]ast.Expr, read func(string) ([]byte, error)) string {
	fields := map[string]ast.Expr{}
	order := []string{"File", "Old", "New", "Count"}
	for i, e := range cl.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if k, ok := kv.Key.(*ast.Ident); ok {
				fields[k.Name] = kv.Value
			}
		} else if i < len(order) {
			fields[order[i]] = e
		}
	}
	file, ok := constString(fields["File"], consts, 0)
	if !ok {
		return "File is not a constant string"
	}
	old, ok := constString(fields["Old"], consts, 0)
	if !ok {
		return fmt.Sprintf("Old of the edit of %s is not a constant string", file)
	}
	want := 1
	if c := fields["Count"]; c != nil {
		n, ok := constInt(c, consts, 0)
		if !ok {
			return fmt.Sprintf("Count of the edit of %s is not a constant integer", file)
		}
		if n != 0 {
			want = n
		}
	}
	if old == "" {
		return fmt.Sprintf("the edit of %s has no text to replace", file)
	}
	src, err := read(file)
	if err != nil {
		return fmt.Sprintf("the edit names %s, which cannot be read: %v", file, err)
	}
	if n := strings.Count(string(src), old); n != want {
		return fmt.Sprintf("%q occurs %d times in %s, want %d", old, n, file, want)
	}
	return ""
}

// constString folds a constant string expression: string literals, constants of the package, parentheses and +.
func constString(e ast.Expr, consts map[string]ast.Expr, depth int) (string, bool) {
	if e == nil || depth > 32 {
		return "", false
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.Ident:
		return constString(consts[x.Name], consts, depth+1)
	case *ast.ParenExpr:
		return constString(x.X, consts, depth+1)
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		a, ok := constString(x.X, consts, depth+1)
		if !ok {
			return "", false
		}
		b, ok := constString(x.Y, consts, depth+1)
		return a + b, ok
	}
	return "", false
}

// constInt folds a constant integer: an integer literal or a constant of the package that is one.
func constInt(e ast.Expr, consts map[string]ast.Expr, depth int) (int, bool) {
	if e == nil || depth > 32 {
		return 0, false
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.INT {
			return 0, false
		}
		n, err := strconv.Atoi(x.Value)
		return n, err == nil
	case *ast.Ident:
		return constInt(consts[x.Name], consts, depth+1)
	case *ast.ParenExpr:
		return constInt(x.X, consts, depth+1)
	}
	return 0, false
}

// longTier reports whether f builds only in the long tier (its build constraint names sxir_long).
func longTier(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if strings.HasPrefix(c.Text, "//go:build ") && strings.Contains(c.Text, "sxir_long") {
				return true
			}
		}
	}
	return false
}

// changesSource reports whether f names a Go or TypeScript source file of the module outside a mutanttest.Edit
// literal, by its path from root or, for a file of a generated-parser library, by its base name alone (one of
// library; tables that mutate a library copy name its files so), or reads one through mutanttest.Source: a
// long-tier test that does names the files its mutants change without declaring the changes as mutanttest.Edit.
// It also reports a file that declares a struct type with fields old and new (in any case), the shape of an edit
// that a table writes without mutanttest.Edit whatever files it names.
func changesSource(f *ast.File, local, root string, library map[string]bool, edits []*ast.CompositeLit) bool {
	inEdit := func(p token.Pos) bool {
		for _, cl := range edits {
			if cl.Pos() <= p && p < cl.End() {
				return true
			}
		}
		return false
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind != token.STRING || inEdit(x.Pos()) {
				return true
			}
			s, err := strconv.Unquote(x.Value)
			if err != nil || !(strings.HasSuffix(s, ".go") || strings.HasSuffix(s, ".ts")) {
				return true
			}
			if !strings.Contains(s, "/") {
				found = found || library[s]
				return true
			}
			if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(s))); err == nil && !st.IsDir() {
				found = true
			}
		case *ast.CallExpr:
			if local != "" && isSelector(x.Fun, local, "Source") {
				found = true
			}
		case *ast.StructType:
			fields := map[string]bool{}
			for _, fl := range x.Fields.List {
				for _, n := range fl.Names {
					fields[strings.ToLower(n.Name)] = true
				}
			}
			found = found || fields["old"] && fields["new"]
		}
		return true
	})
	return found
}

func readModuleFile(root string) func(string) ([]byte, error) {
	return func(file string) ([]byte, error) { return os.ReadFile(filepath.Join(root, filepath.FromSlash(file))) }
}

// TestMutantAnchors checks the anchor of every mutanttest.Edit in the module's test files, under every build tag,
// without building or running a mutant: a change of the source that makes an anchor stale fails here, in the
// default tier, instead of in the long-tier run of the mutants. It logs the number of edits it checked per
// package, requires edits in each package of migratedMutantPackages, and keeps unmigratedMutantTables exact.
func TestMutantAnchors(t *testing.T) {
	root, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	scan, err := scanMutantAnchors(root, readModuleFile(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range scan.problems {
		t.Error(p)
	}
	for _, pkg := range slices.Sorted(func(yield func(string) bool) {
		for p := range scan.edits {
			if !yield(p) {
				return
			}
		}
	}) {
		t.Logf("%s: %d edits checked", pkg, scan.edits[pkg])
	}
	for _, pkg := range migratedMutantPackages {
		if scan.edits[pkg] == 0 {
			t.Errorf("%s: no mutanttest.Edit found; its mutant tables are migrated, so the scan must check them", pkg)
		}
	}
	for _, f := range scan.unmigrated {
		if !slices.Contains(unmigratedMutantTables, f) {
			t.Errorf("%s changes source files without mutanttest.Edit; declare its edits as mutanttest.Edit literals", f)
		}
	}
	for _, f := range unmigratedMutantTables {
		if !slices.Contains(scan.unmigrated, f) {
			t.Errorf("%s no longer changes source files without mutanttest.Edit; remove it from unmigratedMutantTables", f)
		}
	}
}

// TestMutantAnchorsCatchAStaleAnchor checks that the scan fails when a mutant's anchor leaves its file: it takes
// the first edit of the table of engine observations and reads its file with the anchor removed, as a change of
// the source would leave it.
func TestMutantAnchorsCatchAStaleAnchor(t *testing.T) {
	root, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	var first struct{ file, old string }
	read := readModuleFile(root)
	// The first edit of the migrated table of engine observations, whose File and Old are literals.
	f := filepath.Join(root, "internal", "backend", "codegen", "golang", "print", "gengo_engine_observe_long_test.go")
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, f, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(parsed, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok || first.file != "" || !isSelector(cl.Type, "mutanttest", "Edit") {
			return true
		}
		for _, e := range cl.Elts {
			kv := e.(*ast.KeyValueExpr)
			s, _ := constString(kv.Value, nil, 0)
			switch kv.Key.(*ast.Ident).Name {
			case "File":
				first.file = s
			case "Old":
				first.old = s
			}
		}
		return true
	})
	if first.file == "" || first.old == "" {
		t.Fatal("no mutanttest.Edit with a literal File and Old in gengo_engine_observe_long_test.go")
	}
	stale := func(file string) ([]byte, error) {
		b, err := read(file)
		if err != nil || file != first.file {
			return b, err
		}
		return []byte(strings.Replace(string(b), first.old, "", 1)), nil
	}
	scan, err := scanMutantAnchors(root, stale)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("%q occurs 0 times in %s, want 1", first.old, first.file)
	found := false
	for _, p := range scan.problems {
		if strings.Contains(p, want) {
			found = true
		}
	}
	if !found {
		t.Errorf("the scan does not report the anchor removed from %s (%q); problems: %q", first.file, first.old, scan.problems)
	}
}

// TestMutantAnchorScanRules runs the scan over a scratch tree: an edit in a long-tier file is checked whatever
// its build tag, anchors fold constants and +, Count is honored, an anchor that is not a constant and a
// missing file fail, and a long-tier file that edits a source file with strings.Replace, by its path or by its
// base name for a library file, or that declares an edit as a struct with fields old and new, is reported as
// unmigrated, while one doing neither is not.
func TestMutantAnchorScanRules(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "src", "a.go"), "package src\n\nfunc f() {\n\tx := 1\n\t_ = x\n\t_ = x\n}\n", 0o644)
	write(t, filepath.Join(root, "src", "edits_long_test.go"), `//go:build sxir_long

package src_test

import (
	"fmt"

	mt "`+mutanttestPath+`"
)

const head = "x := "

var edits = []mt.Edit{
	{File: "src/a.go", Old: head + "1", New: "x := 2"},
	{File: "src/a.go", Old: "\t_ = x\n", Count: 2},
	{"src/a.go", ("func ") + "f", "func g", 0},
	{File: "src/a.go", Old: fmt.Sprint("x")},
	{File: "src/missing.go", Old: "x"},
	{File: "src/a.go", Old: "y := 1"},
}
`, 0o644)
	write(t, filepath.Join(root, "src", "raw_long_test.go"), `//go:build sxir_long

package src_test

import "strings"

var _ = strings.Replace("src/a.go", "x", "y", 1)
`, 0o644)
	write(t, filepath.Join(root, "pkg", "runtime", "libgo", "lib.go"), "package libgo\n", 0o644)
	write(t, filepath.Join(root, "src", "base_long_test.go"), `//go:build sxir_long

package src_test

var table = []struct{ file, old, new string }{{"lib.go", "x", "y"}}
`, 0o644)
	write(t, filepath.Join(root, "src", "other_long_test.go"), `//go:build sxir_long

package src_test

var out = []string{"a.go", "src/b.go", "lib_test.go", "pkg/runtime/libgo/missing.go"}

type pair struct{ old, replacement string }
`, 0o644)
	write(t, filepath.Join(root, "src", "shape_long_test.go"), `//go:build sxir_long

package src_test

var whole = []struct{ Name, Old, New string }{{"m", "x", "y"}}
`, 0o644)
	scan, err := scanMutantAnchors(root, readModuleFile(root))
	if err != nil {
		t.Fatal(err)
	}
	if scan.edits["src"] != 6 {
		t.Errorf("the scan checked %d edits in src, want 6", scan.edits["src"])
	}
	want := []string{
		"Old of the edit of src/a.go is not a constant string",
		"the edit names src/missing.go, which cannot be read",
		`"y := 1" occurs 0 times in src/a.go, want 1`,
	}
	if len(scan.problems) != len(want) {
		t.Errorf("the scan found %d problems, want %d: %q", len(scan.problems), len(want), scan.problems)
	}
	for _, w := range want {
		if !slices.ContainsFunc(scan.problems, func(p string) bool { return strings.Contains(p, w) }) {
			t.Errorf("no problem %q in %q", w, scan.problems)
		}
	}
	if want := []string{"src/base_long_test.go", "src/raw_long_test.go", "src/shape_long_test.go"}; !slices.Equal(scan.unmigrated, want) {
		t.Errorf("unmigrated tables %q, want %q", scan.unmigrated, want)
	}
}
