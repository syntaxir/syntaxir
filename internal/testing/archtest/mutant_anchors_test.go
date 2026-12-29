package archtest

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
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
// mutanttest.Edit (unmigratedMutantTablesCap bounds its length). Until a file leaves the list, a change of the files it mutates runs its mutants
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

// unmigratedMutantTablesCap bounds unmigratedMutantTables, so that the list can only shrink: lower it as tables
// leave the list, and never raise it.
const unmigratedMutantTablesCap = 21

// migratedMutantPackages are the packages whose mutant tables are mutanttest.Edit literals: the scan must find
// edits in each, so that a scan that silently finds nothing fails.
var migratedMutantPackages = []string{"internal/backend/codegen/golang/print"}

// generatedParserLibraries are the directories of the libraries that generated parsers carry, whose files the
// tables that mutate a copy of a library name by their base names.
var generatedParserLibraries = []string{"pkg/runtime/libgo", "internal/backend/codegen/typescript/lib"}

// typeScriptLibrary is the directory of the TypeScript library. A test of its edits applies them to the generated
// code, which holds all files of the library, so an anchor must be one of them all.
const typeScriptLibrary = "internal/backend/codegen/typescript/lib"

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
// and +, File must name a file, and Old must occur Count times (once when Count is 0) in what read returns for it,
// and, for a file of the TypeScript library, nowhere in the other files of the library.
func scanMutantAnchors(root string, read func(file string) ([]byte, error)) (anchorScan, error) {
	scan := anchorScan{edits: map[string]int{}}
	dirs := map[string][]string{}
	library := map[string]bool{} // base names of the source files of the generated-parser libraries
	var typeScript []string      // the files of the TypeScript library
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
			if filepath.ToSlash(dir) == typeScriptLibrary && strings.HasSuffix(n, ".ts") {
				typeScript = append(typeScript, typeScriptLibrary+"/"+n)
			}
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
		locals := map[string]string{}              // file, the name it imports mutanttest by
		specs := map[string][]typeSpec{}           // package name, its type declarations
		for _, path := range dirs[dir] {
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return scan, err
			}
			files[path] = f
			for _, imp := range f.Imports {
				if p, _ := strconv.Unquote(imp.Path.Value); p == mutanttestPath {
					locals[path] = "mutanttest"
					if imp.Name != nil {
						locals[path] = imp.Name.Name
					}
				}
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if ts, ok := n.(*ast.TypeSpec); ok {
					specs[f.Name.Name] = append(specs[f.Name.Name], typeSpec{ts, locals[path]})
				}
				return true
			})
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
		kinds := map[string]editTypes{}
		for name, ss := range specs {
			kinds[name] = findEditTypes(ss)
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
			local := locals[path]
			edits := editLiterals(f, local, kinds[f.Name.Name])
			for _, cl := range edits {
				scan.edits[rel]++
				if p := checkEdit(cl, pkg, typeScript, read); p != "" {
					scan.problems = append(scan.problems, fmt.Sprintf("%s: %s", fset.Position(cl.Pos()), p))
				}
			}
			if strings.HasSuffix(name, "_test.go") && longTier(f) && changesSource(f, local, root, library, pkg, edits) {
				scan.unmigrated = append(scan.unmigrated, name)
			}
		}
	}
	return scan, nil
}

// editTypes are the types of a package, by name, that are mutanttest.Edit (edit: a defined type or an alias of
// it, or of a pointer to it) or hold edits whose literals may leave the type out (list: a slice, array or map of
// mutanttest.Edit or of an edit type).
type editTypes struct{ edit, list map[string]bool }

// typeSpec is a type declaration of a file, with the name the file imports mutanttest by.
type typeSpec struct {
	spec  *ast.TypeSpec
	local string
}

// findEditTypes returns the edit and list types that specs declare, following declarations that name each other.
func findEditTypes(specs []typeSpec) editTypes {
	k := editTypes{edit: map[string]bool{}, list: map[string]bool{}}
	for changed := true; changed; {
		changed = false
		for _, s := range specs {
			name := s.spec.Name.Name
			if k.edit[name] || k.list[name] {
				continue
			}
			switch t := s.spec.Type.(type) {
			case *ast.ArrayType:
				if k.isEdit(t.Elt, s.local) {
					k.list[name], changed = true, true
				}
			case *ast.MapType:
				if k.isEdit(t.Value, s.local) {
					k.list[name], changed = true, true
				}
			default:
				if k.isEdit(t, s.local) {
					k.edit[name], changed = true, true
				}
			}
		}
	}
	return k
}

// isEdit reports whether the type e is mutanttest.Edit, an edit type, or a pointer to one, local being the name
// the file imports mutanttest by ("" when it does not).
func (k editTypes) isEdit(e ast.Expr, local string) bool {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	if id, ok := e.(*ast.Ident); ok {
		return k.edit[id.Name]
	}
	return local != "" && isSelector(e, local, "Edit")
}

// editLiterals returns the mutanttest.Edit literals of f, local being the name f imports mutanttest by ("" when
// it does not) and k the edit types of its package: those written as mutanttest.Edit{...}, as a literal of an
// edit type, or with &, and those whose type a slice, array or map literal of edits, or a literal of a list
// type, leaves out.
func editLiterals(f *ast.File, local string, k editTypes) []*ast.CompositeLit {
	if local == "" && len(k.edit) == 0 && len(k.list) == 0 {
		return nil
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
	elements := func(cl *ast.CompositeLit) {
		for _, e := range cl.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok { // a map entry, or an indexed element of a slice or array
				e = kv.Value
			}
			elided(e)
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		switch t := cl.Type.(type) {
		case *ast.ArrayType:
			if k.isEdit(t.Elt, local) {
				elements(cl)
			}
		case *ast.MapType:
			if k.isEdit(t.Value, local) {
				elements(cl)
			}
		case *ast.Ident:
			if k.list[t.Name] {
				elements(cl)
			} else if k.edit[t.Name] {
				out = append(out, cl)
			}
		default:
			if k.isEdit(cl.Type, local) {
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

// checkEdit checks one mutanttest.Edit literal and returns what is wrong with it, or "". typeScript are the files of
// the TypeScript library.
func checkEdit(cl *ast.CompositeLit, consts map[string]ast.Expr, typeScript []string, read func(string) ([]byte, error)) string {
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
	if !slices.Contains(typeScript, file) {
		return ""
	}
	for _, other := range typeScript {
		if other == file {
			continue
		}
		src, err := read(other)
		if err != nil {
			return fmt.Sprintf("%s, which a generated parser holds with %s, cannot be read: %v", other, file, err)
		}
		if n := strings.Count(string(src), old); n != 0 {
			return fmt.Sprintf("%q of the edit of %s occurs %d times in %s too, and a generated parser holds both", old, file, n, other)
		}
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

// longTier reports whether f is a file of the long tier: its //go:build constraint builds it with sxir_long for
// some setting of its other tags and not without sxir_long for that setting (so "sxir_long", "sxir_long && x"
// and "sxir_long || x" are long-tier files, "!sxir_long" and "x" are not). A constraint that does not
// parse, or that names too many tags to try every setting, counts as long-tier, so that the scan fails closed.
func longTier(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return true
			}
			var tags []string
			expr.Eval(func(tag string) bool {
				if tag != "sxir_long" && !slices.Contains(tags, tag) {
					tags = append(tags, tag)
				}
				return false
			})
			if len(tags) > 16 {
				return true
			}
			for set := 0; set < 1<<len(tags); set++ {
				with := func(long bool) bool {
					return expr.Eval(func(tag string) bool {
						if tag == "sxir_long" {
							return long
						}
						return set>>slices.Index(tags, tag)&1 == 1
					})
				}
				if with(true) && !with(false) {
					return true
				}
			}
			return false
		}
	}
	return false
}

// changesSource reports whether f names a Go or TypeScript source file of the module outside a mutanttest.Edit
// literal, by its path from root or, for a file of a generated-parser library, by its base name alone (one of
// library; tables that mutate a library copy name its files so), or reads one through mutanttest.Source: a
// long-tier test that does names the files its mutants change without declaring the changes as mutanttest.Edit.
// It also reports a file that declares a struct type with fields old and new (in any case), the shape of an edit
// that a table writes without mutanttest.Edit whatever files it names, and a file that builds the path of a
// source file by computation (computedSourcePath), whose file the scan cannot tell.
func changesSource(f *ast.File, local, root string, library map[string]bool, consts map[string]ast.Expr, edits []*ast.CompositeLit) bool {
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
		case *ast.BinaryExpr:
			found = found || !inEdit(x.Pos()) && computedSourcePath(x, consts, root)
		case *ast.CallExpr:
			if local != "" && isSelector(x.Fun, local, "Source") {
				found = true
			}
			found = found || !inEdit(x.Pos()) && computedSourcePath(x, consts, root)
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

// computedSourcePath reports whether e builds a path in a directory of source files of the module from a constant
// part and a computed one: a + of strings, filepath.Join or path.Join, whose constant operands before a computed
// one name such a directory (from root; "internal/runtime/state/" + name, or filepath.Join(root,
// "internal/runtime/state", name)), whose constant operands name a Go or TypeScript source file, or fmt.Sprintf
// with a format that begins with such a directory. A directory of source files is one that holds a non-test Go
// file or a TypeScript file.
func computedSourcePath(e ast.Expr, consts map[string]ast.Expr, root string) bool {
	var parts []ast.Expr
	sep := ""
	switch x := e.(type) {
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return false
		}
		var flatten func(ast.Expr)
		flatten = func(e ast.Expr) {
			if p, ok := e.(*ast.ParenExpr); ok {
				e = p.X
			}
			if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
				flatten(b.X)
				flatten(b.Y)
				return
			}
			parts = append(parts, e)
		}
		flatten(x)
	case *ast.CallExpr:
		switch {
		case isSelector(x.Fun, "filepath", "Join") || isSelector(x.Fun, "path", "Join"):
			parts, sep = x.Args, "/"
		case isSelector(x.Fun, "fmt", "Sprintf") && len(x.Args) > 1:
			format, ok := constString(x.Args[0], consts, 0)
			if i := strings.IndexByte(format, '%'); ok && i >= 0 {
				return sourceDir(root, format[:i])
			}
			return false
		default:
			return false
		}
	default:
		return false
	}
	run := []string{}
	for _, p := range parts {
		s, ok := constString(p, consts, 0)
		if ok {
			run = append(run, s)
			continue
		}
		if len(run) > 0 && sourceDir(root, strings.Join(run, sep)) {
			return true
		}
		run = run[:0]
	}
	if file := filepath.ToSlash(filepath.Clean(strings.Join(run, sep))); len(run) > 0 && strings.Contains(file, "/") &&
		(strings.HasSuffix(file, ".go") || strings.HasSuffix(file, ".ts")) {
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// sourceDir reports whether dir (slash-separated, from root) is a directory of the module other than root that
// holds a non-test Go file or a TypeScript file.
func sourceDir(root, dir string) bool {
	dir = strings.Trim(path.Clean("/"+dir), "/")
	if dir == "" {
		return false
	}
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return false
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && (strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") || strings.HasSuffix(n, ".ts")) {
			return true
		}
	}
	return false
}

func readModuleFile(root string) func(string) ([]byte, error) {
	return func(file string) ([]byte, error) { return os.ReadFile(filepath.Join(root, filepath.FromSlash(file))) }
}

// TestMutantAnchors checks the anchor of every mutanttest.Edit in the module's test files, under every build tag,
// without building or running a mutant: a change of the source that makes an anchor stale fails here, in the
// default tier, instead of in the long-tier run of the mutants. It logs the number of edits it checked per
// package, requires edits in each package of migratedMutantPackages, keeps unmigratedMutantTables exact, and
// keeps it within unmigratedMutantTablesCap.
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
	if len(unmigratedMutantTables) > unmigratedMutantTablesCap {
		t.Errorf("unmigratedMutantTables lists %d files, more than its cap %d: declare the edits of a new table as mutanttest.Edit literals instead of listing it",
			len(unmigratedMutantTables), unmigratedMutantTablesCap)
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
// its build tag, also through an alias, a slice or a map type of the package, anchors fold constants and +,
// Count is honored, an anchor in two files of the TypeScript library, one that is not a constant and a missing file fail, and a long-tier file (by its build
// constraint, so not one built without sxir_long) that edits a source file with strings.Replace, by its path or
// by its base name for a library file, that declares an edit as a struct with fields old and new, or that
// computes the path of a file in a directory of sources, is reported as unmigrated, while one doing none of these
// is not.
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
	// A generated parser holds all files of the TypeScript library, so an anchor in two of them is ambiguous.
	write(t, filepath.Join(root, "internal", "backend", "codegen", "typescript", "lib", "a.ts"), "only();\nboth();\n", 0o644)
	write(t, filepath.Join(root, "internal", "backend", "codegen", "typescript", "lib", "b.ts"), "both();\n", 0o644)
	write(t, filepath.Join(root, "src", "typescript_long_test.go"), `//go:build sxir_long

package src_test

import mt "`+mutanttestPath+`"

var typescript = []mt.Edit{
	{File: "internal/backend/codegen/typescript/lib/a.ts", Old: "only();"},
	{File: "internal/backend/codegen/typescript/lib/a.ts", Old: "both();"},
}
`, 0o644)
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
	// Edits of named types: an alias of mutanttest.Edit, a slice of it and a map of pointers to it, also used from
	// a file of the package that does not import mutanttest.
	write(t, filepath.Join(root, "src", "named_long_test.go"), `//go:build sxir_long

package src_test

import mt "`+mutanttestPath+`"

type alias = mt.Edit

type table []alias

type byName map[string]*mt.Edit

var named = table{{File: "src/a.go", Old: "named anchor"}}

var one = alias{File: "src/a.go", Old: "x := 1"}

var m = byName{"k": {File: "src/a.go", Old: "func f"}}
`, 0o644)
	write(t, filepath.Join(root, "src", "named_more_test.go"), `package src_test

var more = table{3: {"src/a.go", "stale in another file", "", 0}}
`, 0o644)
	// The build constraint decides the tier, not the substring sxir_long.
	write(t, filepath.Join(root, "src", "notlong_test.go"), `//go:build !sxir_long

package src_test

import "strings"

var _ = strings.Replace("src/a.go", "x", "y", 1)
`, 0o644)
	write(t, filepath.Join(root, "src", "either_long_test.go"), `//go:build sxir_long || sxir_reference

package src_test

import "strings"

var _ = strings.Replace("src/a.go", "x", "y", 1)
`, 0o644)
	// Paths of source files built by computation: the scan cannot tell the file, so the table counts as
	// unmigrated; a computed path in a directory without sources does not.
	write(t, filepath.Join(root, "docs", "guide.md"), "guide\n", 0o644)
	write(t, filepath.Join(root, "src", "joined_long_test.go"), `//go:build sxir_long

package src_test

import (
	"os"
	"path/filepath"
)

func read(root, name string) ([]byte, error) { return os.ReadFile(filepath.Join(root, "src", name)) }
`, 0o644)
	write(t, filepath.Join(root, "src", "concat_long_test.go"), `//go:build sxir_long

package src_test

const dir = "src/"

func source(name string) string { return dir + name }
`, 0o644)
	write(t, filepath.Join(root, "src", "format_long_test.go"), `//go:build sxir_long

package src_test

import "fmt"

func formatted(name string) string { return fmt.Sprintf("src/%s.go", name) }
`, 0o644)
	write(t, filepath.Join(root, "src", "nosource_long_test.go"), `//go:build sxir_long

package src_test

func doc(name string) string { return "docs/" + name }
`, 0o644)
	scan, err := scanMutantAnchors(root, readModuleFile(root))
	if err != nil {
		t.Fatal(err)
	}
	if scan.edits["src"] != 12 {
		t.Errorf("the scan checked %d edits in src, want 12", scan.edits["src"])
	}
	want := []string{
		"Old of the edit of src/a.go is not a constant string",
		"the edit names src/missing.go, which cannot be read",
		`"y := 1" occurs 0 times in src/a.go, want 1`,
		`"named anchor" occurs 0 times in src/a.go, want 1`,
		`"stale in another file" occurs 0 times in src/a.go, want 1`,
		`"both();" of the edit of internal/backend/codegen/typescript/lib/a.ts occurs 1 times in internal/backend/codegen/typescript/lib/b.ts too`,
	}
	if len(scan.problems) != len(want) {
		t.Errorf("the scan found %d problems, want %d: %q", len(scan.problems), len(want), scan.problems)
	}
	for _, w := range want {
		if !slices.ContainsFunc(scan.problems, func(p string) bool { return strings.Contains(p, w) }) {
			t.Errorf("no problem %q in %q", w, scan.problems)
		}
	}
	if want := []string{
		"src/base_long_test.go", "src/concat_long_test.go", "src/either_long_test.go", "src/format_long_test.go",
		"src/joined_long_test.go", "src/raw_long_test.go", "src/shape_long_test.go",
	}; !slices.Equal(scan.unmigrated, want) {
		t.Errorf("unmigrated tables %q, want %q", scan.unmigrated, want)
	}
}
