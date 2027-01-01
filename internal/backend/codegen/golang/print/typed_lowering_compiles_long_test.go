//go:build sxir_long

package print_test

import (
	"bytes"
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/typecheck"
)

// writtenGrammars returns the grammars that stand in the files of this repository: its .sxir files, and every string
// literal of a Go file that contains "rule ", most of which are those of the tests. A grammar that a test puts together,
// or that stands in a page of the documentation, is not among them.
func writtenGrammars(t *testing.T) []codegentest.Case {
	t.Helper()
	var out []codegentest.Case
	seen := map[string]bool{}
	add := func(where, src string) {
		if !seen[src] {
			seen[src] = true
			out = append(out, codegentest.Case{Name: where, Src: src})
		}
	}
	root := codegentest.ModuleRoot()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		where, _ := filepath.Rel(root, p)
		switch {
		case d.IsDir() && (strings.HasPrefix(d.Name(), ".") && p != root || d.Name() == "node_modules"):
			return fs.SkipDir
		case strings.HasSuffix(p, ".sxir"):
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			add(where, string(b))
		case strings.HasSuffix(p, ".go"):
			fset := token.NewFileSet()
			f, err := goparser.ParseFile(fset, p, nil, goparser.SkipObjectResolution)
			if err != nil {
				return nil // a template or a file of another version
			}
			goast.Inspect(f, func(n goast.Node) bool {
				if l, ok := n.(*goast.BasicLit); ok && l.Kind == token.STRING {
					if s, err := strconv.Unquote(l.Value); err == nil && strings.Contains(s, "rule ") {
						add(where+":"+strconv.Itoa(fset.Position(l.Pos()).Line), s)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// packageImporter imports the package own, and every other one with its Importer.
type packageImporter struct {
	types.Importer
	own *types.Package
}

func (i packageImporter) Import(path string) (*types.Package, error) {
	if path == i.own.Path() {
		return i.own, nil
	}
	return i.Importer.Import(path)
}

// checkGenerated type-checks the files of a parser generated as module, its package of types apart, and returns the
// first error.
func checkGenerated(imp types.Importer, module string, files []common.GeneratedFile) error {
	fset := token.NewFileSet() // one for each parser, so that nothing of the last one stays in memory
	var own, parser []*goast.File
	for _, file := range files {
		f, err := goparser.ParseFile(fset, file.Path, file.Content, goparser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if file.Path == "types/types.go" {
			own = append(own, f)
		} else {
			parser = append(parser, f)
		}
	}
	if len(own) > 0 {
		pkg, err := (&types.Config{Importer: imp}).Check(module+"/types", fset, own, nil)
		if err != nil {
			return err
		}
		imp = packageImporter{imp, pkg}
	}
	_, err := (&types.Config{Importer: imp}).Check(module, fset, parser, nil)
	return err
}

// TestTypedLoweringCompiles generates the typed parser of every written grammar with typed-lowering on and type-checks
// it if it differs from the parser without the setting: with each profile, in the ordinary form, with observability and
// with limit controls. No grammar may give a parser that fails the check that typed-rules makes of its table, or that Go
// refuses: a comparison of results finds a local that nothing reads, or a name that nothing declares, only for the
// grammars of its cases.
func TestTypedLoweringCompiles(t *testing.T) {
	t.Parallel()
	const module = "example.com/generated"
	forms := []common.GenOptions{{NoLimitControls: true}, {NoLimitControls: true, Observability: true}, {}}
	var checking, mu sync.Mutex
	imp := typecheck.Importer(token.NewFileSet()) // one type check at a time
	check := func(files []common.GeneratedFile) error {
		checking.Lock()
		defer checking.Unlock()
		return checkGenerated(imp, module, files)
	}
	unread := []common.GeneratedFile{{Path: "parser.go", Content: []byte("package p\n\nfunc f() {\n\tx := 1\n}\n")}}
	if err := check(unread); err == nil || !strings.Contains(err.Error(), "declared and not used") {
		t.Fatalf("the check of a local that nothing reads gives %v", err)
	}
	typed, lowered, gathering := 0, 0, 0
	count := func(numbers ...*int) {
		mu.Lock()
		defer mu.Unlock()
		for _, n := range numbers {
			*n++
		}
	}
	sameFile := func(a, b common.GeneratedFile) bool { return a.Path == b.Path && bytes.Equal(a.Content, b.Content) }
	codegentest.EachParallel(t, writtenGrammars(t), func(t *testing.T, c codegentest.Case) {
		g, err := parseTest(c.Src)
		if err != nil {
			return // no grammar, or one that a test wants refused
		}
		changed, pushes := false, false
		for _, profile := range driver.Profiles() {
			for i, opts := range forms {
				opts.Package, opts.Types, opts.Optimize, opts.Opt = "p", true, profile, typedLoweringOn
				opts.Lib, opts.Module = common.LibImport, module
				files, err := codegentest.GenerateRaw(t, g, opts)
				if err != nil {
					if s := err.Error(); strings.Contains(s, "internal error") || strings.Contains(s, "typed-rules") {
						t.Errorf("%s (%s, form %d): %v", c.Name, profile, i, err)
					}
					return // a grammar without typed results
				}
				if !changed {
					// Every grammar whose parser the setting changes in some form or with some profile is one of those that
					// it changes here, in the ordinary form with the first profile; a later form may still be unchanged.
					opts.Opt = typedLoweringOff
					off, err := codegentest.GenerateRaw(t, g, opts)
					if err != nil {
						t.Errorf("%s (%s, form %d) without typed-lowering: %v", c.Name, profile, i, err)
						return
					}
					if changed = !slices.EqualFunc(files, off, sameFile); !changed {
						count(&typed)
						return
					}
				}
				for _, f := range files {
					pushes = pushes || strings.Contains(string(f.Content), ".Push(")
				}
				if err := check(files); err != nil {
					t.Errorf("%s (%s, form %d): %v", c.Name, profile, i, err)
				}
			}
		}
		count(&typed, &lowered)
		if pushes {
			count(&gathering)
		}
	})
	t.Logf("%d typed grammars, %d that the setting changes, %d that gather lists on scratch stacks", typed, lowered, gathering)
	if lowered < 1000 || gathering < 90 {
		t.Errorf("the setting changes %d grammars and %d gather lists: the test does not find the grammars of the tests", lowered, gathering)
	}
}
