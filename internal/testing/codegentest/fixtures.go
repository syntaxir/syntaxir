package codegentest

import (
	"bytes"
	"encoding/json"
	"fmt"
	goast "go/ast"
	goparser "go/parser"
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The generated fixtures are built in two forms: with budget controls, so that the tests of
// cancellation and limits can use them, and without, the form that most parsers have. Tests that
// build fixtures run in both forms (EachMode); tests that use a control (WithContext,
// WithLimits) run with controls only (NeedsBudgetControls); tests of the ordinary-only output
// pin the ordinary form (PinOrdinary).
//
// A form is "0" with budget controls and "1" without. Each test records its form by name, and its
// subtests inherit it, so that tests in either form run in parallel. Set in the environment of go
// test, modeEnv restricts the run to one form: EachMode then runs its body once, in that form,
// and the tests that need controls skip under "1".
const modeEnv = "SXIR_TEST_ORDINARY"

// EnvForm is the form to which the environment restricts the run, or "".
var EnvForm = os.Getenv(modeEnv)

// fixtureForms maps the name of a test to the form it set.
var fixtureForms sync.Map

// SetFixtureForm sets the form of the fixtures of t and its subtests.
func SetFixtureForm(t testing.TB, form string) {
	name := t.Name()
	fixtureForms.Store(name, form)
	t.Cleanup(func() { fixtureForms.Delete(name) })
}

// FixtureForm returns the form of the fixtures of t: the one that t or the nearest test above it
// set, else the one of the environment, else "".
func FixtureForm(t testing.TB) string {
	if form, ok := byTest(&fixtureForms, t); ok {
		return form.(string)
	}
	return EnvForm
}

// byTest returns the value that m holds for t or, failing that, for the nearest test above it.
func byTest(m *sync.Map, t testing.TB) (any, bool) {
	for name := t.Name(); ; {
		if v, ok := m.Load(name); ok {
			return v, true
		}
		i := strings.LastIndexByte(name, '/')
		if i < 0 {
			return nil, false
		}
		name = name[:i]
	}
}

// genHooks maps the name of a test to the hooks of the generator that it set.
var genHooks sync.Map

// SetGenHooks makes the Go parsers that t and its subtests generate use h, so that tests that
// observe the generator run in parallel.
func SetGenHooks(t testing.TB, h *print.Hooks) {
	name := t.Name()
	genHooks.Store(name, h)
	t.Cleanup(func() { genHooks.Delete(name) })
}

// testGenHooks returns the hooks of the generator for t, or nil.
func testGenHooks(t testing.TB) *print.Hooks {
	if h, ok := byTest(&genHooks, t); ok {
		return h.(*print.Hooks)
	}
	return nil
}

// FixtureBudgetControls reports whether the generated fixtures of t have budget controls. A test that
// builds fixtures reaches it inside EachMode, NeedsBudgetControls or a pinned form; one that does
// not is recorded and fails the run (see TestMain), because it would exercise one form only.
func FixtureBudgetControls(t testing.TB) bool {
	switch FixtureForm(t) {
	case "0":
		return true
	case "1":
		return false
	}
	noteUnwrappedFixture(t)
	return true
}

var (
	unwrappedMu    sync.Mutex
	unwrappedTests = map[string]bool{}
)

// noteUnwrappedFixture records the test that asks for a fixture without a form. Benchmarks are
// not recorded.
func noteUnwrappedFixture(t testing.TB) {
	if _, ok := t.(*testing.T); !ok {
		return
	}
	name, _, _ := strings.Cut(t.Name(), "/")
	unwrappedMu.Lock()
	unwrappedTests[name] = true
	unwrappedMu.Unlock()
}

// UnwrappedFixtureTests returns the sorted names of the tests recorded by noteUnwrappedFixture.
func UnwrappedFixtureTests() []string {
	unwrappedMu.Lock()
	defer unwrappedMu.Unlock()
	return slices.Sorted(maps.Keys(unwrappedTests))
}

// fixtureModes are the forms in which EachMode runs a test, by subtest name.
var fixtureModes = []struct{ name, value string }{{"controls", "0"}, {"ordinary", "1"}}

// EachMode runs body once per form of the generated fixtures, as the parallel subtests "controls"
// and "ordinary", so it must be the caller's last statement. When modeEnv is set in the
// environment, it runs body once, in that form. In the default tier (without the sxir_long tag) it
// runs one form per test, the one that the FNV-1a hash of the test name picks, so that the tests
// as a whole still cover both forms; the long tier runs both forms of every test.
func EachMode(t *testing.T, body func(t *testing.T)) {
	t.Helper()
	eachMode(t, body, allCases)
}

// OneMode is EachMode that runs one form per test in the long tier too: the form that the hash of the test name
// picks, as in the default tier. It is for a test of the generated action expression corpus whose size makes a
// second form most of its cost. The negative controls use EachMode: the code that a mutant anchors on can differ
// between the forms, as the calls that a parser counting logical compute units makes under other names do, so the
// long tier proves each mutant against both.
func OneMode(t *testing.T, body func(t *testing.T)) {
	t.Helper()
	eachMode(t, body, false)
}

func eachMode(t *testing.T, body func(t *testing.T), both bool) {
	t.Helper()
	if EnvForm != "" {
		body(t)
		return
	}
	for _, m := range fixtureModes {
		if !both && fixtureModes[hashOf(t.Name())%uint32(len(fixtureModes))] != m {
			continue
		}
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			SetFixtureForm(t, m.value)
			body(t)
		})
	}
}

// NeedsBudgetControls makes the fixtures of a test that passes a control option have budget
// controls, and skips it when they are restricted to the ordinary form.
func NeedsBudgetControls(t testing.TB) {
	t.Helper()
	if EnvForm == "1" {
		t.Skip("uses budget controls; the fixtures are generated without them")
	}
	SetFixtureForm(t, "0")
}

// PinOrdinary makes the fixtures of a test of the ordinary-only output have no budget controls.
func PinOrdinary(t testing.TB) {
	SetFixtureForm(t, "1")
}

var (
	libCopyOnce sync.Once
	libCopyDir  string
)

// LibCopy returns the directory of a module syntaxir.dev/sxir that holds a copy of the packages
// generated code imports (copiedPackages), with the identifiers that testdata/export_names.txt
// lists renamed in the library package (see ExportNames).
func LibCopy() string {
	libCopyOnce.Do(func() {
		dir, err := os.MkdirTemp("", "sxirlib-copy")
		if err != nil {
			panic(err)
		}
		writeLibCopy(dir, nil, nil)
		libCopyDir = dir
	})
	return libCopyDir
}

// LibCopyWith returns a copy of the library like LibCopy that has patch applied to the
// source of each file (by name) of the library package and the extra files of that package, which
// are given as name and source.
func LibCopyWith(t testing.TB, patch func(name, src string) string, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	writeLibCopy(dir, patch, extra)
	return dir
}

// LibFramePoison returns a copy of the library like LibCopy whose capture frames are poisoned as in
// its test build sxir_frame_poison (pkg/runtime/libgo, framePoison), without the tag: every frame
// is storage of its own, a frame given back is marked dead and its slots hold a value no parse
// builds, and the library panics where it uses such a frame or reads such a value. Generated parsers
// built against it fail where a frame is used after the call that took it gave it back, which the
// reuse of the default build can hide. patch, if not nil, changes the source of the files of the
// library package further (LibCopyWith).
func LibFramePoison(t testing.TB, patch func(name, src string) string) string {
	t.Helper()
	const on, off = "frame_poison_on.go", "frame_poison_off.go"
	for name, tag := range map[string]string{on: "//go:build sxir_frame_poison\n", off: "//go:build !sxir_frame_poison\n"} {
		data, err := os.ReadFile(filepath.Join(moduleRoot(), "pkg", "runtime", "libgo", name))
		if err != nil || !strings.HasPrefix(string(data), tag) {
			t.Fatalf("pkg/runtime/libgo/%s does not begin with %q: %v", name, tag, err)
		}
	}
	return LibCopyWith(t, func(name, src string) string {
		switch name {
		case on:
			src = strings.TrimPrefix(src, "//go:build sxir_frame_poison\n")
		case off:
			src = "package libgo\n"
		}
		if patch != nil {
			src = patch(name, src)
		}
		return src
	}, nil)
}

// LibRunHotSpan returns a copy of the library like LibCopy whose run sites turn hot at span instead
// of at the constant RunHotSpan of the charge model, for the tests that run the hot path of
// generated parsers on short inputs. It changes the model, so only results, not charges, may be
// compared with those of the library.
func LibRunHotSpan(t testing.TB, span int) string {
	t.Helper()
	return LibCopyWith(t, RunHotSpanPatch(t, span), nil)
}

// RunHotSpanPatch returns the patch of the library source (LibCopyWith) that makes its run sites
// turn hot at span. It fails the test if the library does not declare the constant as the patch
// expects.
func RunHotSpanPatch(t testing.TB, span int) func(name, src string) string {
	return func(name, src string) string {
		if name != "skip_runs_lib.go" {
			return src
		}
		const decl = "const RunHotSpan = 64\n"
		if !strings.Contains(src, decl) {
			t.Fatalf("libgo/skip_runs_lib.go declares no %q", decl)
		}
		return strings.Replace(src, decl, fmt.Sprintf("const RunHotSpan = %d\n", span), 1)
	}
}

// copiedPackages are the directories of the packages that generated code imports, relative to the
// module root: the library first, then the packages it imports, which are copied
// unchanged. A copy holds only them, so a test module that requires it builds generated code
// against them and nothing else of this module.
var copiedPackages = []string{"pkg/runtime/libgo", "pkg/runtime", "pkg/runtime/input", "pkg/runtime/value", "pkg/runtime/value/impl", "pkg/runtime/instrument", "pkg/runtime/schema"}

func writeLibCopy(dir string, patch func(name, src string) string, extra map[string]string) {
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module syntaxir.dev/sxir\n\ngo 1.27.1\n"), 0o644))
	for i, pkg := range copiedPackages {
		src, dst := filepath.Join(moduleRoot(), filepath.FromSlash(pkg)), filepath.Join(dir, filepath.FromSlash(pkg))
		must(os.MkdirAll(dst, 0o755))
		entries, err := os.ReadDir(src)
		must(err)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(src, e.Name()))
			must(err)
			if i == 0 {
				if patch != nil {
					data = []byte(patch(e.Name(), string(data)))
				}
				data = ExportNames(data)
			}
			must(os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644))
		}
	}
	rt := filepath.Join(dir, filepath.FromSlash(copiedPackages[0]))
	must(os.WriteFile(filepath.Join(rt, "zz_testing.go"), ExportNames([]byte(libTestingShim)), 0o644))
	for name, data := range extra {
		must(os.WriteFile(filepath.Join(rt, name), ExportNames([]byte(data)), 0o644))
	}
}

// GoMod returns the go.mod of a test module that imports the library from a copy of this
// checkout's library package.
func GoMod(module string) string {
	return GoModAt(module, LibCopy())
}

// GoModAt returns the go.mod of a test module that imports the library from the copy of this
// module in dir (LibCopy, LibCopyWith).
func GoModAt(module, dir string) string {
	return "module " + module + "\n\ngo 1.27.1\n\nrequire syntaxir.dev/sxir v0.0.0\n\nreplace syntaxir.dev/sxir => " + dir + "\n"
}

// WriteGenerated writes the files of a generated package into dir. A go.mod for the module is
// written when dir has none.
func WriteGenerated(t testing.TB, dir, module string, files []common.GeneratedFile) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mod := filepath.Join(dir, "go.mod")
	if _, err := os.Stat(mod); err != nil {
		if err := os.WriteFile(mod, []byte(GoMod(module)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// GeneratePackage generates a parser that imports the library from this module as the package
// codegentest/<pkg>, writes its files (parser.go, api.go and types/types.go) below dir/<pkg> in the
// module of dir, and returns its parser.go. Unlike GenerateCode, it keeps the types package
// apart, so that grammar types named like the names of the parser package compile.
func GeneratePackage(t testing.TB, dir, pkg string, g *ast.Grammar, opts common.GenOptions) string {
	t.Helper()
	return GeneratePackageIn(t, dir, "codegentest", pkg, g, opts)
}

// GeneratePackageIn is GeneratePackage for a test module whose path is root.
func GeneratePackageIn(t testing.TB, dir, root, pkg string, g *ast.Grammar, opts common.GenOptions) string {
	t.Helper()
	return generatePackage(t, dir, root, pkg, g, opts, Generate)
}

// GeneratePackageRaw is GeneratePackage with the options as given: the parser records
// expectations only with opts.Expectations.
func GeneratePackageRaw(t testing.TB, dir, pkg string, g *ast.Grammar, opts common.GenOptions) string {
	t.Helper()
	return generatePackage(t, dir, "codegentest", pkg, g, opts, GenerateRaw)
}

func generatePackage(t testing.TB, dir, root, pkg string, g *ast.Grammar, opts common.GenOptions, generate func(testing.TB, *ast.Grammar, common.GenOptions) ([]common.GeneratedFile, error)) string {
	t.Helper()
	opts.Lib = common.LibImport
	opts.NoLimitControls = !FixtureBudgetControls(t)
	opts.Package, opts.Module = pkg, root+"/"+pkg
	opts.KeepComments = true
	files, err := generate(t, g, opts)
	if err != nil {
		t.Fatal(err)
	}
	var parser string
	for _, f := range files {
		path := filepath.Join(dir, pkg, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
		if f.Path == "parser.go" {
			parser = string(f.Content)
		}
	}
	return parser
}

// GenerateCode generates a parser that imports the library from this module and returns its
// parser.go and api.go as one source file, which tests write as parser.go.
func GenerateCode(t testing.TB, g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
	opts.Lib = common.LibImport
	opts.KeepComments = true
	opts.NoLimitControls = !FixtureBudgetControls(t)
	if opts.Module == "" && opts.Types {
		opts.Module = "example.com/generated"
	}
	files, err := Generate(t, g, opts)
	if err != nil {
		return nil, err
	}
	code := MergeGenerated(files)
	if MutateCode != nil {
		code = MutateCode(code)
	}
	return code, nil
}

// MergeGenerated joins the Go files of a generated package into one file. The types package of
// a typed parser (types/types.go) joins the file too, with the references to it unqualified, so
// that the fixtures of the tests name the types without importing the package.
func MergeGenerated(files []common.GeneratedFile) []byte {
	var parts []common.GeneratedFile
	for _, f := range files {
		switch {
		case f.Path == "types/types.go":
			parts = append(parts, f)
		case strings.HasSuffix(f.Path, ".go") && !strings.Contains(f.Path, "/"):
			f.Content = unqualifyTypes(f.Content)
			parts = append(parts, f)
		}
	}
	if len(parts) == 1 {
		return parts[0].Content
	}
	var imports []string
	seen := map[string]bool{}
	var bodies [][]byte
	var head []byte
	for i, f := range parts {
		fset := token.NewFileSet()
		file, err := goparser.ParseFile(fset, f.Path, f.Content, goparser.ImportsOnly|goparser.ParseComments)
		if err != nil {
			panic(err)
		}
		src := f.Content
		type span struct{ lo, hi int }
		var cut []span
		for _, imp := range file.Imports {
			if imp.Name != nil && imp.Name.Name == print.TypesAlias {
				continue
			}
			text := string(src[fset.Position(imp.Pos()).Offset:fset.Position(imp.End()).Offset])
			if !seen[text] {
				seen[text] = true
				imports = append(imports, text)
			}
		}
		// The import declarations occupy the region from the first to the last import spec,
		// widened to the declaration keywords and parentheses.
		pkgEnd := fset.Position(file.Name.End()).Offset
		rest := src[pkgEnd:]
		start, end := importRegion(rest)
		cut = append(cut, span{pkgEnd + start, pkgEnd + end})
		if i == 0 {
			head = append(head, src[:pkgEnd]...)
		}
		var body []byte
		body = append(body, src[pkgEnd:cut[0].lo]...)
		body = append(body, src[cut[0].hi:]...)
		bodies = append(bodies, body)
	}
	var out bytes.Buffer
	out.Write(head)
	out.WriteString("\n\nimport (\n")
	for _, s := range imports {
		out.WriteString("\t" + s + "\n")
	}
	out.WriteString(")\n")
	for _, b := range bodies {
		out.Write(b)
		out.WriteString("\n")
	}
	return out.Bytes()
}

// unqualifyTypes removes the qualifier of the references to the types package (types.Name) from
// the source of a file of the parser package.
func unqualifyTypes(src []byte) []byte {
	fset := token.NewFileSet()
	file, err := goparser.ParseFile(fset, "src.go", src, goparser.ParseComments)
	if err != nil {
		panic(err)
	}
	var cuts [][2]int
	goast.Inspect(file, func(n goast.Node) bool {
		if sel, ok := n.(*goast.SelectorExpr); ok {
			if id, ok := sel.X.(*goast.Ident); ok && id.Name == print.TypesAlias && id.Obj == nil {
				cuts = append(cuts, [2]int{fset.Position(id.Pos()).Offset, fset.Position(sel.Sel.Pos()).Offset})
			}
		}
		return true
	})
	for i := len(cuts) - 1; i >= 0; i-- {
		src = append(src[:cuts[i][0]:cuts[i][0]], src[cuts[i][1]:]...)
	}
	return src
}

// importRegion returns the offsets of the run of import declarations at the start of rest, which
// follows the package clause.
func importRegion(rest []byte) (lo, hi int) {
	s := string(rest)
	i := strings.Index(s, "import")
	if i < 0 {
		return 0, 0
	}
	lo = i
	pos := i
	for {
		trimmed := strings.TrimLeft(s[pos:], " \t\r\n")
		if !strings.HasPrefix(trimmed, "import") {
			break
		}
		at := len(s) - len(trimmed)
		after := strings.TrimLeft(s[at+len("import"):], " \t")
		if strings.HasPrefix(after, "(") {
			close := strings.Index(s[at:], "\n)")
			pos = at + close + 2
		} else {
			nl := strings.Index(s[at:], "\n")
			pos = at + nl
		}
		hi = pos
	}
	return lo, hi
}

// exportedNames returns the identifiers that testdata/export_names.txt lists. Fixtures that check
// the internals of the library refer to them with the prefix X_.
func exportedNames() map[string]bool {
	data, err := os.ReadFile(filepath.Join(moduleRoot(), "internal", "testing", "codegentest", "testdata", "export_names.txt"))
	if err != nil {
		panic(err)
	}
	names := map[string]bool{}
	for _, f := range strings.Fields(string(data)) {
		names[f] = true
	}
	return names
}

// ExportNames renames the identifiers of src that exportedNames lists to X_name, which makes the
// package-level declarations, fields and methods of the library copy reachable from the
// fixtures. The renaming is consistent within the package, so it does not change what the code does.
func ExportNames(src []byte) []byte {
	names := exportedNames()
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var sc scanner.Scanner
	sc.Init(file, src, nil, scanner.ScanComments)
	var out bytes.Buffer
	last := 0
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.IDENT && names[lit] {
			off := file.Offset(pos)
			out.Write(src[last:off])
			out.WriteString("X_" + lit)
			last = off + len(lit)
		}
	}
	out.Write(src[last:])
	return out.Bytes()
}

// libTestingShim is added to every library copy for the tests that set the options of a parse
// directly.
const libTestingShim = `package libgo

import "context"

// SetContext sets the context of the parse.
func (o *parseOptions) SetContext(c context.Context) { o.context = c }
`

// GoLibPatchEnv names the environment variable through which the mutants of the observation tests
// change the library that generated Go parsers import in the tests that build them in a module of
// their own: a mutanttest.Edit as JSON, whose File is a file of the library (relative to the module
// root, under pkg/runtime/libgo). Those tests import a copy of the library
// (LibCopy), which the go command's overlay does not reach, so they build the copy changed as the
// variable says (GoLibPatch, PatchedLib).
const GoLibPatchEnv = "SXIR_GO_LIB_PATCH"

// GoLibPatch returns the patch of GoLibPatchEnv, applied after then (if not nil), for LibCopyWith,
// and a function that fails t unless Old occurred in the file as many times as the edit says
// (mutanttest.Edit.Copies), every copy being replaced. Without the variable
// it returns then and a check that passes.
func GoLibPatch(t testing.TB, then func(name, src string) string) (func(name, src string) string, func()) {
	t.Helper()
	spec := os.Getenv(GoLibPatchEnv)
	if spec == "" {
		return then, func() {}
	}
	var m mutanttest.Edit
	if err := json.Unmarshal([]byte(spec), &m); err != nil {
		t.Fatalf("%s: %v", GoLibPatchEnv, err)
	}
	if m.Old == "" {
		t.Fatalf("%s: the edit of %s has no text to replace", GoLibPatchEnv, m.File)
	}
	dir, name := filepath.Split(filepath.FromSlash(m.File))
	if filepath.ToSlash(filepath.Clean(dir)) != copiedPackages[0] {
		t.Fatalf("%s: %s is not a file of the library", GoLibPatchEnv, m.File)
	}
	patched := 0
	patch := func(file, src string) string {
		if file == name {
			patched += strings.Count(src, m.Old)
			src = strings.ReplaceAll(src, m.Old, m.New)
		}
		if then != nil {
			src = then(file, src)
		}
		return src
	}
	return patch, func() {
		t.Helper()
		if patched != m.Copies() {
			t.Fatalf("%s: %q occurs %d times in %s, want %d", GoLibPatchEnv, m.Old, patched, m.File, m.Copies())
		}
	}
}

// PatchedLib returns the library for GoModAt: the copy of LibCopy, changed as GoLibPatchEnv says if it
// is set.
func PatchedLib(t testing.TB) string {
	t.Helper()
	if os.Getenv(GoLibPatchEnv) == "" {
		return LibCopy()
	}
	patch, check := GoLibPatch(t, nil)
	lib := LibCopyWith(t, patch, nil)
	check()
	return lib
}
