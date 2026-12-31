package print

import (
	"bytes"
	"fmt"
	goast "go/ast"
	"go/format"
	goparser "go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/libsrc"
	"syntaxir.dev/sxir/internal/testing/childexec"
)

// pruneSrc is a library in miniature: guards of each form, a user type, an implicit method, a type
// only a dropped guard names and an import only that guard uses.
const pruneSrc = `package libgo

import (
	"fmt"
	"strings"
)

type feature uint32

const (
	featureDocument feature = 1 << iota
	featureStream
	featureObserve
	featureBudget

	allFeatures = 1<<iota - 1
)

const usedFeatures = allFeatures

type Parser struct{ n int }

type Document struct{ p *Parser }

// Edit is called by users of a Document.
func (d *Document) Edit() *Span { return nil }

type Span struct{}

func (s *Span) Len() int { return 0 }

func (s *Span) private() {}

type budget struct{}

func (b *budget) spend() { fmt.Println(strings.ToUpper("x")) }

func (p *Parser) Run() {
	if usedFeatures&featureBudget != 0 && p.n > 0 {
		var b budget
		b.spend()
	}
	if p.n == 1 {
		p.n++
	} else if usedFeatures&featureStream != 0 {
		p.n--
	}
	if usedFeatures&featureObserve != 0 {
		p.n = 3
	} else {
		p.n = 4
	}
}

func (p *Parser) unused() {}
`

func TestPruneLib(t *testing.T) {
	files := []libFile{{"lib.go", []byte(pruneSrc)}, {"features.go", []byte("package libgo\n")}}
	// usedFeatures lives in lib.go here; move its declaration to features.go, as in the library.
	files[0].data = []byte(strings.Replace(pruneSrc, usedFeaturesDecl, "", 1))
	files[1].data = []byte("package libgo\n\n" + usedFeaturesDecl)
	roots := [][]byte{[]byte("package p\nvar p rt.Parser\nfunc f() { p.Run() }\n"), []byte("package p\ntype Document = rt.Document\n")}
	out, err := pruneLib(files, common.FeatureSet(common.FeatureDocument), roots, roots[1:])
	if err != nil {
		t.Fatal(err)
	}
	var lib string
	for _, f := range out {
		if f.name == "lib.go" {
			lib = string(f.data)
		}
	}
	for _, want := range []string{"func (d *Document) Edit()", "type Span", "func (s *Span) Len()", "p.n = 4", "p.n++\n\t}\n"} {
		if !strings.Contains(lib, want) {
			t.Errorf("the pruned library lacks %q:\n%s", want, lib)
		}
	}
	for _, gone := range []string{"budget", "spend", "\"fmt\"", "\"strings\"", "p.n--", "p.n = 3", "private", "unused()"} {
		if strings.Contains(lib, gone) {
			t.Errorf("the pruned library keeps %q:\n%s", gone, lib)
		}
	}
	// Every feature on: the guards stay, and so does what they name.
	all, err := pruneLib(files, common.FeatureSet(common.AllFeatures), roots, roots[1:])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(all[0].data), "b.spend()") || !strings.Contains(string(all[0].data), "func (b *budget) spend()") {
		t.Errorf("the library with every feature lost a guarded statement:\n%s", all[0].data)
	}
}

// TestLibAnalysesStayBounded checks the cache of library analyses (libAnalyses): over many feature sets
// it keeps at most libAnalysesMax analyses, the one used last stays and is shared, the one used least
// recently goes first, and a pruning whose analysis went and was built again writes the same bytes. The
// test is not parallel, so no other test uses the cache while it runs.
func TestLibAnalysesStayBounded(t *testing.T) {
	files := []libFile{
		{"lib.go", []byte(strings.Replace(pruneSrc, usedFeaturesDecl, "", 1))},
		{"features.go", []byte("package libgo\n\n" + usedFeaturesDecl)},
	}
	roots := [][]byte{[]byte("package p\nvar p rt.Parser\nfunc f() { p.Run() }\n"), []byte("package p\ntype Document = rt.Document\n")}
	prune := func(fs common.FeatureSet) string {
		t.Helper()
		out, err := pruneLib(files, fs, roots, roots[1:])
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, f := range out {
			fmt.Fprintf(&b, "== %s\n%s", f.name, f.data)
		}
		return b.String()
	}
	size := func() int {
		libAnalyses.mu.Lock()
		defer libAnalyses.mu.Unlock()
		if len(libAnalyses.m) != libAnalyses.order.Len() {
			t.Fatalf("the cache indexes %d analyses but orders %d", len(libAnalyses.m), libAnalyses.order.Len())
		}
		return len(libAnalyses.m)
	}
	first := prune(0)
	a0, err := analysisOf(files, 0)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := analysisOf(files, 0); again != a0 {
		t.Error("the analysis used last was built again instead of shared")
	}
	n := 3 * libAnalysesMax
	for i := 1; i <= n; i++ {
		prune(common.FeatureSet(i))
		if got := size(); got > libAnalysesMax {
			t.Fatalf("after %d feature sets the cache holds %d analyses, more than %d", i+1, got, libAnalysesMax)
		}
	}
	if got := size(); got != libAnalysesMax {
		t.Errorf("after %d feature sets the cache holds %d analyses, want %d", n+1, got, libAnalysesMax)
	}
	// The feature set used first went, and its pruning is the same when its analysis is built again.
	if again, _ := analysisOf(files, 0); again == a0 {
		t.Error("the analysis used least recently was kept beyond the bound")
	}
	if got := prune(0); got != first {
		t.Errorf("the pruning changed when its analysis was built again:\n%s\nwant:\n%s", got, first)
	}
	// Using an analysis keeps it: the oldest of the others goes instead.
	keep, _ := analysisOf(files, common.FeatureSet(n))
	for i := n + 1; i < n+libAnalysesMax; i++ {
		prune(common.FeatureSet(i))
		if a, _ := analysisOf(files, common.FeatureSet(n)); a != keep {
			t.Fatalf("the analysis in use went after %d more feature sets", i-n)
		}
	}
}

// TestPruneLibRejectsUnreadableGuards checks that a use of usedFeatures that is not a conjunct
// usedFeatures&featureX != 0, or a guard whose else holds another, is an error rather than a
// guard left in place or copied unpruned.
func TestPruneLibRejectsUnreadableGuards(t *testing.T) {
	for _, body := range []string{
		"if usedFeatures&featureBudget == 0 { p.n = 1 }",
		"if p.n > 0 || usedFeatures&featureBudget != 0 { p.n = 1 }",
		"if usedFeatures&featureBudget != 0 { p.n = 1 } else if usedFeatures&featureStream != 0 { p.n = 2 }",
	} {
		src := "package libgo\n\nfunc (p *Parser) f() {\n\t" + body + "\n}\n"
		files := []libFile{{"lib.go", []byte(src)}, {"features.go", []byte("package libgo\n\n" + usedFeaturesDecl)}}
		if _, err := pruneLib(files, 0, nil, nil); err == nil {
			t.Errorf("%s: no error", body)
		}
	}
}

// TestImplicitMethodsCoverCore checks that implicitMethods names every method of the interfaces of
// the runtime packages and value/impl, which the library's types may satisfy without naming the methods.
// runtime.Parser and runtime.Document are left out: the VM and the reference parser implement
// them, and neither the library nor generated code does.
func TestImplicitMethodsCoverCore(t *testing.T) {
	notLibrary := map[string]bool{"Parser": true, "Document": true}
	for _, dir := range []string{"../../../../../pkg/runtime", "../../../../../pkg/runtime/input", "../../../../../pkg/runtime/value", "../../../../../pkg/runtime/value/impl", "../../../../../pkg/runtime/instrument"} {
		pkgs, err := goparser.ParseDir(token.NewFileSet(), dir, func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pkgs {
			goast.Inspect(p, func(n goast.Node) bool {
				ts, ok := n.(*goast.TypeSpec)
				if !ok {
					return true
				}
				it, ok := ts.Type.(*goast.InterfaceType)
				if !ok || p.Name == "runtime" && notLibrary[ts.Name.Name] {
					return true
				}
				for _, m := range it.Methods.List {
					for _, name := range m.Names {
						if name.IsExported() && !implicitMethods[name.Name] {
							t.Errorf("%s: interface method %s is not in implicitMethods", dir, name.Name)
						}
					}
				}
				return true
			})
		}
	}
}

// writeAll writes src, a formatted file, through the writer of a pruning that keeps all its
// declarations and drops the imports that they do not select from (libAnalysis.write), and through the
// reference that formats the file instead (dropUnusedImportsReference). It fails the test unless the two
// agree.
func writeAll(t *testing.T, src string) string {
	t.Helper()
	a, err := parseLibUnits([]libFile{{"x.go", []byte(src)}})
	if err != nil {
		t.Fatal(err)
	}
	kept := map[*libUnit]bool{}
	for _, u := range a.units {
		kept[u] = true
	}
	got := a.write(kept)
	want, err := dropUnusedImportsReference("x.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !bytes.Equal(got[0].data, want) {
		t.Fatalf("the writer and the reference differ:\n%s\nreference:\n%s", got[0].data, want)
	}
	return string(want)
}

// The writer cuts whole lines and leaves at most one blank line, between two groups, in the import
// blocks that it shortens: a cut that leaves indentation, a trailing comment or the blank line of an
// emptied group behind splits or pads the import group (the import rule of docs/development.md, "Go
// Style").
func TestDropUnusedImportsKeepsGroups(t *testing.T) {
	t.Parallel()
	const body = "\nvar _, _ = fmt.Sprint, strings.ToUpper\n" // the source never names os
	for _, c := range []struct{ name, src, want string }{
		{"indented import in a group", "import (\n\t\"fmt\"\n\t\"os\"\n\t\"strings\"\n)\n", "import (\n\t\"fmt\"\n\t\"strings\"\n)\n"},
		{"first group emptied", "import (\n\t\"os\"\n\n\t\"fmt\"\n)\n", "import (\n\t\"fmt\"\n)\n"},
		{"last group emptied", "import (\n\t\"fmt\"\n\n\t\"os\"\n)\n", "import (\n\t\"fmt\"\n)\n"},
		{"middle group emptied", "import (\n\t\"fmt\"\n\n\t\"os\"\n\n\t\"strings\"\n)\n", "import (\n\t\"fmt\"\n\n\t\"strings\"\n)\n"},
		{"trailing comment goes with the import", "import (\n\t\"fmt\"\n\t\"os\" // for the tests\n\t\"strings\"\n)\n", "import (\n\t\"fmt\"\n\t\"strings\"\n)\n"},
		{"trailing comment of an emptied group", "import (\n\t\"os\" // for the tests\n\n\t\"fmt\"\n)\n", "import (\n\t\"fmt\"\n)\n"},
		{"single import", "import \"os\"\nimport \"fmt\"\nimport \"strings\"\n", "import \"fmt\"\nimport \"strings\"\n"},
		{"block emptied", "import (\n\t\"os\"\n)\n", "import ()\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := writeAll(t, "package x\n\n"+c.src+body)
			want := "package x\n\n" + c.want + body
			if got != want {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// Only the import declarations are rewritten: a line "import (" in a raw string, and the blank lines
// of a function or of the raw string, stay as they are.
func TestDropUnusedImportsLeavesOtherText(t *testing.T) {
	t.Parallel()
	src := "package x\n\nimport (\n\t\"fmt\"\n)\n\nvar text = `\nimport (\n\n\n)\n`\n\nvar _ = fmt.Sprint\n"
	if got := writeAll(t, src); got != src {
		t.Errorf("got:\n%s\nwant it unchanged", got)
	}
}

// importNames lists exactly the imports of the library whose package name is not their last path element.
// A pruning drops the import of a package that is missing there, since no selector uses the last path
// element, and a parser with its own copy of the library then does not compile. The other tests of this
// file cannot show it: their reference reads the same table.
func TestImportNamesCoverTheLibrary(t *testing.T) {
	t.Parallel()
	entries, err := fs.ReadDir(libsrc.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	imports := map[string]bool{}
	for _, e := range entries {
		src, err := fs.ReadFile(libsrc.FS, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		file, err := goparser.ParseFile(token.NewFileSet(), e.Name(), src, goparser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, im := range file.Imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			imports[p] = true
		}
	}
	args := []string{"list", "-f", "{{.ImportPath}} {{.Name}}"}
	for p := range imports {
		args = append(args, p)
	}
	cmd := childexec.Command("go", args...)
	// The packages are those of this module, not of a generated one, whose flags the tests set.
	cmd.Env = append(os.Environ(), childexec.ModuleGoFlags())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, stderr.Bytes())
	}
	want := map[string]string{}
	listed := 0
	for line := range strings.Lines(string(out)) {
		p, name, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || !imports[p] {
			t.Fatalf("go list printed %q", line)
		}
		listed++
		if name != path.Base(p) {
			want[p] = name
		}
	}
	if listed != len(imports) {
		t.Fatalf("go list named %d of %d packages", listed, len(imports))
	}
	if !maps.Equal(importNames, want) {
		t.Errorf("importNames is %v, the imports of the library need %v", importNames, want)
	}
}

// shakeReference is the pruning of the library that formats what it writes: it drops the declarations
// that keep does not keep from the files with the features fs, unformatted, then the imports that
// the rest does not select from, and formats each file (dropUnusedImportsReference). pruneLib must
// write the same bytes without formatting (checkShake).
func shakeReference(files []libFile, fs common.FeatureSet, roots, api [][]byte) ([]libFile, error) {
	out, err := setFeatures(files, fs)
	if err != nil {
		return nil, err
	}
	a, err := parseLibUnits(out)
	if err != nil {
		return nil, err
	}
	kept := a.keep(roots, api)
	var res []libFile
	for i, f := range a.files {
		var b bytes.Buffer
		last := 0
		any := false
		for _, u := range a.units {
			if u.file != i {
				continue
			}
			if kept[u] {
				any = true
				continue
			}
			b.Write(f.data[last:u.start])
			last = u.end
		}
		if !any {
			continue
		}
		b.Write(f.data[last:])
		data, err := dropUnusedImportsReference(f.name, b.Bytes())
		if err != nil {
			return nil, err
		}
		res = append(res, libFile{f.name, data})
	}
	return res, nil
}

// checkShake returns an error unless pruneLib and shakeReference write the same files, byte for byte,
// for the features fs and the roots and api, and gofmt leaves each file of pruneLib unchanged.
func checkShake(files []libFile, fs common.FeatureSet, roots, api [][]byte) error {
	got, err := pruneLib(files, fs, roots, api)
	if err != nil {
		return err
	}
	want, err := shakeReference(files, fs, roots, api)
	if err != nil {
		return err
	}
	if len(got) != len(want) {
		return fmt.Errorf("features %s: %d files, the reference %d", fs, len(got), len(want))
	}
	for i := range got {
		if got[i].name != want[i].name {
			return fmt.Errorf("features %s: file %d is %s, the reference %s", fs, i, got[i].name, want[i].name)
		}
		if !bytes.Equal(got[i].data, want[i].data) {
			return fmt.Errorf("features %s: %s differs from the reference at %s", fs, got[i].name, firstDifference(got[i].data, want[i].data))
		}
		formatted, err := format.Source(got[i].data)
		if err != nil {
			return fmt.Errorf("features %s: %s: %w", fs, got[i].name, err)
		}
		if !bytes.Equal(formatted, got[i].data) {
			return fmt.Errorf("features %s: gofmt changes %s at %s", fs, got[i].name, firstDifference(got[i].data, formatted))
		}
	}
	return nil
}

// firstDifference describes where a and b first differ, with the lines around it.
func firstDifference(a, b []byte) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(0, bytes.LastIndexByte(a[:i], '\n')-200)
	line := bytes.Count(a[:i], []byte("\n")) + 1
	return fmt.Sprintf("line %d:\n%q\nwant:\n%q", line, a[from:min(len(a), i+200)], b[from:min(len(b), i+200)])
}

// dropUnusedImportsReference returns src without the imports whose package it no longer names, and
// formatted: the step of shakeReference that libAnalysis.write replaces.
func dropUnusedImportsReference(name string, src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := goparser.ParseFile(fset, name, src, goparser.ParseComments|goparser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	goast.Inspect(file, func(n goast.Node) bool {
		if s, ok := n.(*goast.SelectorExpr); ok {
			if id, ok := s.X.(*goast.Ident); ok {
				used[id.Name] = true
			}
		}
		return true
	})
	type cut struct{ start, end int }
	var cuts []cut
	single := map[*goast.ImportSpec]*goast.GenDecl{}
	for _, d := range file.Decls {
		if g, ok := d.(*goast.GenDecl); ok && g.Tok == token.IMPORT && !g.Lparen.IsValid() {
			single[g.Specs[0].(*goast.ImportSpec)] = g
		}
	}
	for _, im := range file.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		n := path.Base(p)
		if alt, ok := importNames[p]; ok {
			n = alt
		}
		if im.Name != nil {
			if im.Name.Name == "_" || im.Name.Name == "." {
				continue
			}
			n = im.Name.Name
		}
		if !used[n] {
			var node goast.Node = im
			if g, ok := single[im]; ok {
				node = g
			}
			start, end := fset.Position(node.Pos()).Offset, fset.Position(node.End()).Offset
			if ls := bytes.LastIndexByte(src[:start], '\n') + 1; len(bytes.TrimSpace(src[ls:start])) == 0 {
				start = ls
				le := len(src)
				if i := bytes.IndexByte(src[end:], '\n'); i >= 0 {
					le = end + i
				}
				if rest := bytes.TrimSpace(src[end:le]); len(rest) == 0 || bytes.HasPrefix(rest, []byte("//")) {
					end = min(le+1, len(src))
				}
			}
			cuts = append(cuts, cut{start, end})
		}
	}
	for i := len(cuts) - 1; i >= 0; i-- {
		c := cuts[i]
		src = append(append([]byte(nil), src[:c.start]...), src[c.end:]...)
	}
	return format.Source(src)
}
