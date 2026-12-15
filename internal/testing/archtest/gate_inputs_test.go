package archtest

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// inputScan is what the source of a package's tests says about the test files and the test data that they read
// outside the package: the other package directories that they name, and the hits, the reads whose paths the source
// does not tell (a tree walk from a directory that a variable holds, a path that names the root of the repository),
// which a person has to read.
type inputScan struct {
	reads map[string]string // package directory, the place that names it
	runs  map[string]string // the same, for a package whose tests this one's can run: named as go test names it
	hits  map[string]string // "file function: expression", the directory of the file
}

// inputScanner reads the packages of a repository for scans of the inputs of their tests. Files are read whatever
// their build constraints.
type inputScanner struct {
	root, module string
	files        map[string]map[string]*ast.File // package directory, file name
	fset         *token.FileSet
	dirs         []string        // packageDirs, once it ran
	walkers      map[string]bool // the packages whose own tests read files all over the tree (reviewedInputs)
}

func newInputScanner(root, module string) *inputScanner {
	return &inputScanner{root: root, module: module, files: map[string]map[string]*ast.File{}, fset: token.NewFileSet()}
}

// pkg returns the parsed Go files of the package directory dir (slash-separated from the root), none when dir holds
// no Go file.
func (s *inputScanner) pkg(dir string) (map[string]*ast.File, error) {
	if fs, ok := s.files[dir]; ok {
		return fs, nil
	}
	names, err := filepath.Glob(filepath.Join(s.root, filepath.FromSlash(dir), "*.go"))
	if err != nil {
		return nil, err
	}
	fs := map[string]*ast.File{}
	for _, n := range names {
		f, err := parser.ParseFile(s.fset, n, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		fs[filepath.Base(n)] = f
	}
	s.files[dir] = fs
	return fs, nil
}

// imports returns the package directories of the module that a package's tests build: those that its Go files, test
// files included, import, and what the files of those packages that are no tests import in turn.
func (s *inputScanner) imports(dir string) ([]string, error) {
	seen := map[string]bool{dir: true}
	work := []string{dir}
	for i := 0; i < len(work); i++ {
		files, err := s.pkg(work[i])
		if err != nil {
			return nil, err
		}
		for name, f := range files {
			if i > 0 && strings.HasSuffix(name, "_test.go") {
				continue
			}
			for _, imp := range f.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if d, ok := strings.CutPrefix(p, s.module+"/"); ok && !seen[d] {
					seen[d] = true
					work = append(work, d)
				}
			}
		}
	}
	return slices.Sorted(slices.Values(work[1:])), nil
}

// treeReaders are the functions that read a directory or a pattern of files, each with the index of the argument that
// names it.
var treeReaders = map[string]int{
	"filepath.WalkDir": 0, "filepath.Walk": 0, "filepath.Glob": 0, "fs.WalkDir": 1, "fs.Glob": 1, "fs.ReadDir": 1,
	"os.ReadDir": 0, "os.DirFS": 0, "os.CopyFS": 1, "packages.Load": 1, "parser.ParseDir": 1, "goparser.ParseDir": 1,
}

// scan reads the tests of the package dir: its own test files, and the files that are no tests of the test-support
// packages that they import (those whose name ends in "test"), which read files on behalf of the test that calls them.
// Any other imported package is read only for the test data that it names. mutanttest is left out: its paths are
// those of the changes that decide whether mutants run, which hack/gate-carry.py compares by itself.
func (s *inputScanner) scan(dir string) (inputScan, error) {
	out := inputScan{reads: map[string]string{}, runs: map[string]string{}, hits: map[string]string{}}
	own, err := s.pkg(dir)
	if err != nil {
		return out, err
	}
	if len(own) == 0 {
		return out, fmt.Errorf("%s holds no Go file", dir)
	}
	for _, name := range slices.Sorted(maps.Keys(own)) {
		if strings.HasSuffix(name, "_test.go") {
			s.scanFile(dir, dir, name, own[name], &out)
		}
	}
	deps, err := s.imports(dir)
	if err != nil {
		return out, err
	}
	for _, d := range append([]string{dir}, deps...) {
		files, err := s.pkg(d)
		if err != nil {
			return out, err
		}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			switch {
			case strings.HasSuffix(name, "_test.go"):
			case d == "internal/testing/mutanttest":
			case d != dir && strings.HasSuffix(d, "test"):
				s.scanFile(dir, d, name, files[name], &out)
			case d != dir:
				ast.Inspect(files[name], func(n ast.Node) bool {
					if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
						if v, _ := strconv.Unquote(l.Value); v == "testdata" || strings.HasPrefix(v, "testdata/") && !s.exists(v) {
							out.reads[d] = d + "/" + name
						}
					}
					return true
				})
			}
		}
	}
	return out, nil
}

func (s *inputScanner) exists(p string) bool {
	_, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(p)))
	return err == nil
}

// pathText returns the value of a constant string expression, or of the path that a Join of constants names: pre is the
// constant text before the first part that is not constant, and whole whether every part is constant. A Join whose
// first part is not constant (the root of the repository, in most tests) gives the parts after it, with rooted set.
func pathText(e ast.Expr) (pre string, whole, rooted bool) {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return pathText(e.X)
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			v, err := strconv.Unquote(e.Value)
			return v, err == nil, false
		}
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			l, lw, lr := pathText(e.X)
			r, rw, _ := pathText(e.Y)
			switch {
			case lw:
				return l + r, rw, lr
			case l == "" && rw:
				return strings.TrimPrefix(r, "/"), true, true
			}
			return l, false, lr
		}
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || len(e.Args) == 0 {
			return "", false, false
		}
		switch sel.Sel.Name {
		case "FromSlash", "Clean", "ToSlash":
			return pathText(e.Args[0])
		case "Join":
			var parts []string
			rooted := false
			for i, a := range e.Args {
				t, w, r := pathText(a)
				if i == 0 && t == "" && !w {
					rooted = true
					continue
				}
				rooted = rooted || i == 0 && r
				if t != "" {
					parts = append(parts, t)
				}
				if !w {
					return path.Join(parts...), false, rooted
				}
			}
			return path.Join(parts...), true, rooted
		}
	}
	return "", false, false
}

// owners returns the package directories whose files a path of the repository can name: the one that it is in, or,
// for a directory, itself and every package below it.
func (s *inputScanner) owners(p string) []string {
	if p == "testdata" || strings.HasPrefix(p, "testdata/") {
		return nil // no package's own test data: a gate with a change there carries nothing
	}
	info, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(p)))
	if err != nil {
		return nil
	}
	if before, _, ok := strings.Cut(p+"/", "/testdata/"); ok {
		return []string{before}
	}
	if !info.IsDir() {
		if strings.HasSuffix(p, "_test.go") {
			return []string{path.Dir(p)}
		}
		return nil
	}
	var out []string
	for _, d := range s.packageDirs() {
		if d == p || strings.HasPrefix(d, p+"/") {
			out = append(out, d)
		}
	}
	return out
}

// packageDirs returns every directory of the module with a Go file, outside testdata and hidden directories.
func (s *inputScanner) packageDirs() []string {
	if s.dirs != nil {
		return s.dirs
	}
	seen := map[string]bool{}
	filepath.WalkDir(s.root, func(f string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); f != s.root && (n == "testdata" || n == "node_modules" || n == "site" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(f, ".go") {
			rel, _ := filepath.Rel(s.root, filepath.Dir(f))
			seen[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	s.dirs = slices.Sorted(maps.Keys(seen))
	return s.dirs
}

// resolve returns the paths of the repository that the text of a path in a file of from, used by a test that runs in
// dir, can name: from the root, from the working directory of the test and from the directory of the file.
func (s *inputScanner) resolve(dir, from, text string) []string {
	if text == "" || strings.ContainsAny(text, " \n\t{}") {
		return nil
	}
	text = strings.TrimPrefix(text, s.module+"/")
	if text = strings.TrimPrefix(text, "./"); text == "" || text == "." || text == "..." {
		return nil // the directory that the test runs in, or that it starts a command in, and what is below
	}
	if i := strings.IndexAny(text, "*?["); i >= 0 {
		text = text[:strings.LastIndexByte("/"+text[:i], '/')]
		if text == "" {
			return nil
		}
	}
	text = strings.TrimSuffix(text, "/...")
	var ps []string
	for _, b := range []string{"", dir, from} {
		p := path.Join(b, text)
		if p == "" || strings.HasPrefix(p, "..") || strings.HasPrefix(p, "/") || slices.Contains(ps, p) || !s.exists(p) {
			continue
		}
		ps = append(ps, p)
	}
	return ps
}

// testIn is a name of a test of another package, as the tables of the optimization tests write it: "TestX (dir)".
var testIn = regexp.MustCompile(`^Test\w* \(([\w/.-]+)\)$`)

// scanFile adds to out what the file name of the package from says about the inputs of a test that runs in dir.
func (s *inputScanner) scanFile(dir, from, name string, f *ast.File, out *inputScan) {
	fn := ""
	unclear := func(e ast.Node) {
		text := func(n ast.Node) string {
			var b bytes.Buffer
			printer.Fprint(&b, token.NewFileSet(), n)
			return strings.Join(strings.Fields(b.String()), " ")
		}
		h := from + "/" + name + " " + fn + ": "
		// A reader of a directory is named by its directory alone, so that a change of its function keeps the hit.
		if c, ok := e.(*ast.CallExpr); ok && !strings.HasSuffix(text(c.Fun), ".Join") {
			h += text(c.Fun) + "(" + text(c.Args[treeReaders[text(c.Fun)]]) + ")"
		} else {
			h += text(e)
		}
		out.hits[h] = from
	}
	// place records what a path names; it reports whether the source tells what is read there.
	place := func(e ast.Expr) bool {
		text, whole, _ := pathText(e)
		clear := whole || text != "" && !strings.HasSuffix(text, "..")
		for _, p := range s.resolve(dir, from, text) {
			if p == "." {
				clear = false
				continue
			}
			if p == dir {
				continue
			}
			for _, pkg := range s.owners(p) {
				if pkg != dir {
					out.reads[pkg] = from + "/" + name
				}
			}
		}
		return clear
	}
	var visit func(n ast.Node) bool
	// rest reads the arguments of a call that place has read as a path: what is in them beside constants.
	rest := func(args ...ast.Expr) {
		for _, a := range args {
			if _, whole, _ := pathText(a); !whole {
				ast.Inspect(a, visit)
			}
		}
	}
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.GenDecl:
			if n.Tok == token.IMPORT {
				return false
			}
		case *ast.CallExpr:
			callee, pkg := "", ""
			if c, ok := n.Fun.(*ast.SelectorExpr); ok {
				callee = c.Sel.Name
				if x, ok := c.X.(*ast.Ident); ok {
					pkg = x.Name
				}
			}
			i, reads := treeReaders[pkg+"."+callee]
			switch {
			case reads && i < len(n.Args):
				// A name below a directory that a variable holds tells nothing unless it is a path from the root.
				text, _, rooted := pathText(n.Args[i])
				if !place(n.Args[i]) || rooted && len(s.resolve(dir, from, text)) == 0 {
					unclear(n)
				}
				rest(n.Args...)
				return false
			case callee == "Join" && (pkg == "filepath" || pkg == "path"):
				if t, _, _ := pathText(n); t != "" && !place(n) {
					unclear(n)
				}
				rest(n.Args...)
				return false
			}
		case *ast.AssignStmt:
			// The directory that a command starts in: go test . there runs the tests of that package.
			for i, l := range n.Lhs {
				if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "Dir" && i < len(n.Rhs) {
					text, _, _ := pathText(n.Rhs[i])
					for _, p := range s.resolve(dir, from, text) {
						if p != dir && len(s.owners(p)) > 0 {
							unclear(n)
							break
						}
					}
				}
			}
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return false
			}
			v, _ := strconv.Unquote(n.Value)
			if v == "ls-files" || strings.Contains(v, "*_test.go") && !strings.Contains(v, "\n") {
				unclear(n)
			}
			if m := testIn.FindStringSubmatch(v); m != nil {
				for _, pkg := range s.owners(m[1]) {
					out.reads[pkg] = from + "/" + name
				}
				return true
			}
			// The import path of a package, or its path from the root of the module after "./", is how a test names a
			// package to go test. The start of one alone is put together with a name that the source may not tell.
			if v == "./" || v == s.module+"/" {
				unclear(n)
				return true
			}
			if run := strings.TrimPrefix(strings.TrimPrefix(v, s.module+"/"), "./"); run != v {
				for _, pkg := range s.owners(strings.TrimSuffix(run, "/...")) {
					if pkg != run && !strings.HasSuffix(run, "/...") || pkg == dir {
						continue
					}
					out.runs[pkg] = from + "/" + name
					if s.walkers[pkg] {
						unclear(n)
					}
				}
			}
			if strings.Contains(v, "/") || strings.HasSuffix(v, "_test.go") && v != "_test.go" || v == ".." {
				if !place(n) {
					unclear(n)
				}
			}
		}
		return true
	}
	for _, d := range f.Decls {
		fn = "var"
		if fd, ok := d.(*ast.FuncDecl); ok {
			fn = fd.Name.Name
		}
		ast.Inspect(d, visit)
	}
}

const (
	gateInputs    = "hack/gate-inputs.txt"
	reviewedFile  = "internal/testing/archtest/testdata/gate_inputs_reviewed.txt"
	reviewedArrow = " => "
)

// readGateInputs returns the rows of hack/gate-inputs.txt: for each package, the inputs of its tests.
func readGateInputs(text string) map[string][]string {
	rows := map[string][]string{}
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		if w := strings.Fields(line); len(w) > 0 {
			rows[w[0]] = append(rows[w[0]], w[1:]...)
		}
	}
	return rows
}

// readReviewed returns the hits that a person has read, with the inputs found there: "-" for none beside what the
// scan finds, or package directories and patterns of file names.
func readReviewed(text string) (map[string][]string, error) {
	out := map[string][]string{}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.LastIndex(line, reviewedArrow)
		if i < 0 {
			return nil, fmt.Errorf("no %q in %q", reviewedArrow, line)
		}
		var in []string
		for _, w := range strings.Fields(line[i+len(reviewedArrow):]) {
			if w != "-" {
				in = append(in, w)
			}
		}
		out[line[:i]] = in
	}
	return out, nil
}

// inputsOf returns the inputs that the tests of the package p have: what the scan of p finds and what the scans of the
// packages do whose tests they can run (inputScan.runs), and so on, each with the place that tells it. A
// pattern of file names counts for the package whose test walks the tree, and for a package that runs that one only
// through the hit of its name (walkers). open are the hits that nobody has reviewed; used gets the reviewed ones.
func (s *inputScanner) inputsOf(p string, reviewed map[string][]string, used map[string]bool) (in map[string]string, open []string, err error) {
	in = map[string]string{p: "the package itself"}
	work := []string{p}
	add := func(k, why string) {
		if _, ok := in[k]; !ok {
			in[k] = why
		}
	}
	for i := 0; i < len(work); i++ {
		if files, err := s.pkg(work[i]); err != nil || len(files) == 0 {
			if err != nil || i == 0 {
				return nil, nil, fmt.Errorf("%s holds no Go package (%v)", work[i], err)
			}
			continue
		}
		r, err := s.scan(work[i])
		if err != nil {
			return nil, nil, err
		}
		for _, k := range slices.Sorted(maps.Keys(r.reads)) {
			add(k, r.reads[k])
		}
		for _, k := range slices.Sorted(maps.Keys(r.runs)) {
			add(k, r.runs[k])
			if !slices.Contains(work, k) {
				work = append(work, k)
			}
		}
		for _, h := range slices.Sorted(maps.Keys(r.hits)) {
			found, ok := reviewed[h]
			if !ok {
				open = append(open, h)
				continue
			}
			used[h] = true
			for _, k := range found {
				if i == 0 || !strings.Contains(k, "*") || r.hits[h] != work[i] {
					add(k, h)
				}
			}
		}
	}
	return in, open, nil
}

// checkGateInputs returns what is wrong with the table and the list of the reviewed hits for the repository at root.
func checkGateInputs(root, module, table, list string) ([]string, error) {
	rows := readGateInputs(table)
	reviewed, err := readReviewed(list)
	if err != nil {
		return nil, err
	}
	s := newInputScanner(root, module)
	s.walkers = map[string]bool{}
	for h, in := range reviewed {
		file, _, _ := strings.Cut(h, " ")
		if strings.HasSuffix(file, "_test.go") && slices.ContainsFunc(in, func(k string) bool { return strings.Contains(k, "*") }) {
			s.walkers[path.Dir(file)] = true
		}
	}
	var bad []string
	used := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(rows)) {
		in, open, err := s.inputsOf(p, reviewed, used)
		if err != nil {
			bad = append(bad, err.Error())
			continue
		}
		for _, k := range slices.Sorted(maps.Keys(in)) {
			if !slices.Contains(rows[p], k) {
				bad = append(bad, fmt.Sprintf("the row of %s lacks %s (%s)", p, k, in[k]))
			}
		}
		for _, h := range open {
			bad = append(bad, "not reviewed: "+h)
		}
	}
	for h := range reviewed {
		if !used[h] {
			bad = append(bad, "reviewed, but no longer in the source: "+h)
		}
	}
	slices.Sort(bad)
	return slices.Compact(bad), nil
}

// TestGateInputs checks hack/gate-inputs.txt, by which hack/gate-carry.py decides that a gate need not run a step
// again, against the source of the tests: the row of a package lists every package whose test files or test data its
// tests name, and those that the tests of a package name that they run. A read whose path the source
// does not tell fails the test until someone has read it and added it to testdata/gate_inputs_reviewed.txt with the
// inputs found there, which the rows then need too. A row may list more than that. A path that a test makes at run time
// from parts that are no path is not seen (see gate-carry.py).
func TestGateInputs(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(moduleRoot, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	table := read(gateInputs)
	bad, err := checkGateInputs(moduleRoot, "syntaxir.dev/sxir", table, read(reviewedFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bad {
		t.Error(b)
	}
	if _, ok := readGateInputs(table)["internal/testing/archtest"]; ok {
		t.Error("internal/testing/archtest has a row, but its tests read the whole repository and check this table")
	}
}

// TestGateInputsScan checks the check itself on a small module: what the tests of package a name must be in its row,
// also through a test-support package and through a package whose tests a's tests run, and a place whose path the source
// does not tell must be reviewed.
func TestGateInputsScan(t *testing.T) {
	base := map[string]string{
		"a/a.go": "package a\n", "a/a_test.go": "package a\n",
		"b/b.go": "package b\n", "b/b_test.go": "package b\n", "b/testdata/x.txt": "x\n",
		"c/c.go": "package c\n", "c/c_test.go": "package c\nvar f = \"../d/testdata/y.txt\"\n",
		"d/d.go": "package d\n", "d/testdata/y.txt": "y\n",
		"w/w.go": "package w\n", "w/w_test.go": "package w\nimport \"path/filepath\"\nfunc TestW() { filepath.WalkDir(\"..\", nil) }\n",
	}
	const walk = "w/w_test.go TestW: filepath.WalkDir(\"..\") => *.txt\n"
	for _, c := range []struct {
		name, test, table, reviewed string
		want                        []string // a part of each problem
	}{
		{"nothing named", "package a\n", "a a", "", nil},
		{"own row missing", "package a\n", "a b", "", []string{"lacks a "}},
		{"a test file", "package a\nvar f = \"../b/b_test.go\"\n", "a a", "", []string{"lacks b "}},
		{"a product file", "package a\nvar f = \"../b/b.go\"\n", "a a", "", nil},
		{"test data", "package a\nvar f = \"../b/testdata/x.txt\"\n", "a a", "", []string{"lacks b "}},
		{"listed", "package a\nvar f = \"../b/testdata/x.txt\"\n", "a a b", "", nil},
		{"a joined path", "package a\nvar f = filepath.Join(root, \"b\", \"testdata\", n)\n", "a a", "", []string{"lacks b "}},
		{"every package below a directory", "package a\nvar f = \"../b/...\"\n", "a a", "", []string{"lacks b "}},
		{"a path that starts above", "package a\nvar f = \"../\" + n\n", "a a", "", []string{"not reviewed: a/a_test.go var: "}},
		{"a test in another package", "package a\nvar f = \"TestB (b)\"\n", "a a", "", []string{"lacks b "}},
		{"a package is read, not run", "package a\nvar f = \"../c/c_test.go\"\n", "a a c", "", nil},
		{"a package is run", "package a\nvar f = \"./c\"\n", "a a c", "", []string{"lacks d "}},
		{"a package is run by its import path", "package a\nvar f = \"example.com/m/c\"\n", "a a c", "", []string{"lacks d "}},
		{"a walk", "package a\nfunc F(d string) { filepath.WalkDir(d, nil) }\n", "a a", "", []string{"not reviewed: a/a_test.go F: filepath.WalkDir(d)"}},
		{"a pattern in a variable directory", "package a\nfunc F(d string) { filepath.Glob(filepath.Join(d, \"*_test.go\")) }\n", "a a", "", []string{"not reviewed: a/a_test.go F: "}},
		{"a walk from the root", "package a\nfunc F() { filepath.WalkDir(\"..\", nil) }\n", "a a", "", []string{"not reviewed: a/a_test.go F: "}},
		{"a reviewed walk", "package a\nfunc F(d string) { filepath.WalkDir(d, nil) }\n", "a a", "a/a_test.go F: filepath.WalkDir(d) => b\n", []string{"lacks b "}},
		{"a review that is stale", "package a\n", "a a", "a/a_test.go F: filepath.WalkDir(d) => -\n", []string{"no longer in the source"}},
		{"the directory of a command", "package a\nfunc F() { cmd.Dir = filepath.Join(root, \"b\") }\n", "a a b", "", []string{"not reviewed: a/a_test.go F: cmd.Dir = "}},
		{"the start of a package path", "package a\nvar f = \"./\" + n\n", "a a", "", []string{"not reviewed: a/a_test.go var: "}},
		{"a package is run that walks the tree", "package a\nvar f = \"./w\"\n", "a a w\nw w *.txt", walk, []string{"not reviewed: a/a_test.go var: \"./w\""}},
		{"a walk needs its pattern", "package a\n", "w w", walk, []string{"lacks *.txt "}},
		{"a support package", "package a\nimport _ \"example.com/m/htest\"\n", "a a", "", []string{"lacks b "}},
		{"an imported package with test data", "package a\nimport _ \"example.com/m/e\"\n", "a a", "", []string{"lacks e "}},
		{"no such package", "package a\n", "z z", "", []string{"z holds no Go package"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for f, src := range base {
				write(t, filepath.Join(root, filepath.FromSlash(f)), src, 0o644)
			}
			write(t, filepath.Join(root, "htest", "h.go"), "package htest\nvar f = \"b/testdata/x.txt\"\n", 0o644)
			write(t, filepath.Join(root, "e", "e.go"), "package e\nvar f = \"testdata/z.txt\"\n", 0o644)
			write(t, filepath.Join(root, "a", "a_test.go"), c.test, 0o644)
			bad, err := checkGateInputs(root, "example.com/m", c.table, c.reviewed)
			if err != nil {
				t.Fatal(err)
			}
			ok := len(bad) == len(c.want)
			for i, w := range c.want {
				ok = ok && strings.Contains(bad[i], w)
			}
			if !ok {
				t.Errorf("problems %q, want %q", bad, c.want)
			}
		})
	}
}
