package print_test

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"go/types"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// localErrors type-checks the Go files of a generated package against empty stand-ins for its
// imports and returns the type errors, such as a variable that is declared and not used or a name
// that is undefined (a removed variable). The imported packages are empty, so errors about names
// taken from them, and about fields and methods of the types built from them, are not reported.
func localErrors(t *testing.T, files []common.GeneratedFile) []string {
	t.Helper()
	fset := token.NewFileSet()
	var parsed []*goast.File
	for _, f := range files {
		if !strings.HasSuffix(f.Path, ".go") || strings.Contains(f.Path, "/") {
			continue
		}
		pf, err := goparser.ParseFile(fset, f.Path, f.Content, 0)
		if err != nil {
			t.Fatalf("%s: %v", f.Path, err)
		}
		parsed = append(parsed, pf)
	}
	var out []string
	// The imported packages are empty, so a name taken from one is undefined.
	fromStandIn := regexp.MustCompile(`undefined: \w+\.\w+|has no field or method`)
	conf := types.Config{
		Importer: importerFunc(func(path string) (*types.Package, error) {
			name := path[strings.LastIndex(path, "/")+1:]
			p := types.NewPackage(path, name)
			p.MarkComplete()
			return p, nil
		}),
		Error: func(err error) {
			msg := err.Error()
			if !fromStandIn.MatchString(msg) {
				out = append(out, msg)
			}
		},
	}
	conf.Check("p", fset, parsed, nil)
	return out
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// blankLinesInFunctions returns the headers of the functions, other than init functions, that
// contain a blank line.
func blankLinesInFunctions(src string) []string {
	var out []string
	fn := ""
	for _, line := range strings.Split(src, "\n") {
		switch {
		case strings.HasPrefix(line, "func "):
			fn = ""
			if strings.HasSuffix(line, "{") && !strings.HasPrefix(line, "func init") {
				fn = line
			}
		case strings.HasPrefix(line, "}"):
			fn = ""
		case fn != "" && strings.TrimSpace(line) == "":
			out = append(out, fn)
			fn = ""
		}
	}
	return out
}

// The generated parsers of every test grammar, in the forms with and without budget controls, declare
// every local variable they use and use every local variable they declare.
func TestGeneratedLocalVariables(t *testing.T) {
	t.Parallel()
	forms := []struct {
		name  string
		opts  common.GenOptions
		blank bool // the form has no blank lines inside functions
	}{
		{"ordinary", common.GenOptions{NoLimitControls: true, Types: true}, true},
		{"budget controls", common.GenOptions{Types: true}, false},
		{"document", common.GenOptions{NoLimitControls: true, Types: true, Document: true}, false},
		{"nodes", common.GenOptions{NoLimitControls: true}, true},
		{"typed only", common.GenOptions{NoLimitControls: true, Types: true, TypedOnly: true}, true},
		{"recognize", common.GenOptions{NoLimitControls: true, Types: true, Recognize: true}, true},
		{"observability", common.GenOptions{NoLimitControls: true, Types: true, Observability: true}, true},
	}
	var checked atomic.Int64
	cases := codegentest.Representative(codegentest.GenCorpus(t))
	codegentest.EachParallel(t, cases, func(t *testing.T, c codegentest.Case) {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, f := range forms {
			opts := f.opts
			opts.Package, opts.Start, opts.Lib, opts.Module = "p", "main", common.LibImport, "example.com/p"
			files, err := codegentest.Generate(t, g, opts)
			if err != nil {
				// Every test grammar generates in every form.
				t.Errorf("%s (%s): %v", c.Name, f.name, err)
				continue
			}
			checked.Add(1)
			for _, e := range localErrors(t, files) {
				t.Errorf("%s (%s): %s", c.Name, f.name, e)
			}
			for _, fl := range files {
				if fl.Path == "parser.go" && f.blank {
					for _, fn := range blankLinesInFunctions(string(fl.Content)) {
						t.Errorf("%s (%s): blank line in %s", c.Name, f.name, fn)
					}
				}
			}
		}
	})
	if want := len(cases) * len(forms); int(checked.Load()) != want {
		t.Errorf("checked %d generated packages, want %d", checked.Load(), want)
	}
}

// fastLocalCases are rules whose captures no text of the fast tier reads: a predicate and an action that read none of
// the captures of their scope, or one of them, in a rule and in a repetition.
var fastLocalCases = []codegentest.Case{
	{Name: "predicate without its capture", Src: "@start\nrule main = x:\"a\" ({!false} \"b\" / \"\") $$ => 1\n"},
	{Name: "typed predicate without its capture", Src: "@start\nrule main int = x:\"a\" ({!false} \"b\" / \"\") $$ => 1\n"},
	{Name: "predicate of one capture of two", Src: "@start\nrule main = x:[a-z] y:[a-z] {text($x) == \"a\"} \"b\" $$ => 1\n"},
	{Name: "action without its captures", Src: "type R = { N int }\n@start\nrule main R = x:[a-z] y:[a-z]* $$ => R{N: 1}\n"},
	{Name: "action of one capture of two", Src: "type R = { S string }\n@start\nrule main R = x:[a-z] y:[a-z]* $$ => R{S: text($y)}\n"},
	{Name: "list action", Src: "@start\nrule main = first:word rest:(\",\" w:word => $w)* $$ => concat(list($first), $rest)\nrule word = [a-z]+ #atomic\n"},
	{Name: "comparison of texts", Src: "@start\nrule main = (x:[a-z]+ {text($x) == \"ab\"} \";\")* $$\n"},
	{Name: "captures of a repetition", Src: "@start\nrule main = (x:[a-z] y:[0-9] {!false} => $y)* $$\n"},
}

// TestFastTierLocalVariables is TestGeneratedLocalVariables for the parsers with a fast tier, with limit controls and
// without them, of the test grammars, of the rules of the fast tier's tests and of the generated action expressions.
// The parsers without limit controls count no units and have no blank lines inside functions.
func TestFastTierLocalVariables(t *testing.T) {
	t.Parallel()
	cases := slices.Concat(fastLocalCases, codegentest.Representative(codegentest.GenCorpus(t)))
	for _, c := range slices.Concat(codegentest.FastTierCases(), codegentest.FastGrowthCases()) {
		cases = append(cases, c.Case)
	}
	for _, set := range [][]codegentest.ActionCase{codegentest.ActionCases(1, 150, true), codegentest.ActionCasesWide(1, 150, true), codegentest.MemberActionCases(),
		codegentest.ConvertActionCases(), codegentest.StructActionCases(), codegentest.CastActionCases(), codegentest.ScalarActionCases(), codegentest.HullActionCases(), codegentest.IterActionCases(), codegentest.PushActionCases()} {
		for _, c := range set {
			cases = append(cases, c.Case)
		}
	}
	var fast atomic.Int64
	codegentest.EachParallel(t, cases, func(t *testing.T, c codegentest.Case) {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, noLimits := range []bool{false, true} {
			files, err := codegentest.Generate(t, g, common.GenOptions{Package: "p", Start: "main", Lib: common.LibImport, Module: "example.com/p", Types: true, Recognize: true, NoLimitControls: noLimits, Opt: map[string]int{print.FastTier: 1}})
			if err != nil {
				t.Errorf("%s (no limits %v): %v", c.Name, noLimits, err)
				continue
			}
			if strings.Contains(string(codegentest.MergeGenerated(files)), "StartFast(") {
				fast.Add(1)
			}
			for _, e := range localErrors(t, files) {
				t.Errorf("%s (no limits %v): %s", c.Name, noLimits, e)
			}
			for _, f := range files {
				if !noLimits || f.Path != "parser.go" {
					continue
				}
				if strings.Contains(string(f.Content), ".Units") {
					t.Errorf("%s: a parser without limit controls counts units", c.Name)
				}
				for _, fn := range blankLinesInFunctions(string(f.Content)) {
					t.Errorf("%s: blank line in %s", c.Name, fn)
				}
			}
		}
	})
	if n := int(fast.Load()); n < len(cases) {
		t.Errorf("%d of %d parsers have a fast tier: the check covers too few", n, 2*len(cases))
	}
}

// The check reports a variable that is declared and not used (negative control).
func TestLocalErrorsDetectsUnusedVariable(t *testing.T) {
	t.Parallel()
	files := []common.GeneratedFile{{Path: "p.go", Content: []byte("package p\n\nfunc f() {\n\tvar x int\n\ty := 1\n\t_ = z\n}\n")}}
	got := localErrors(t, files)
	if len(got) != 3 {
		t.Fatalf("errors = %q, want an unused x, an unused y and an undefined z", got)
	}
}

// TestShakeVarsMutantFailsToCompile is the negative control of the shaking: dropping every
// shakable variable, as a shaking that kept nothing would, leaves the generated code of each
// corpus grammar that declares one with an undefined name.
func TestShakeVarsMutantFailsToCompile(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	var declared, failed atomic.Int64
	codegentest.EachParallel(t, codegentest.Representative(codegentest.GenCorpus(t)), func(t *testing.T, c codegentest.Case) {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		files, err := codegentest.Generate(t, g, common.GenOptions{Types: true, Package: "p", Start: "main", Lib: common.LibImport, Module: "example.com/p"})
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			return
		}
		var mutated []common.GeneratedFile
		dropped := 0
		for _, f := range files {
			if f.Path == "parser.go" {
				var keep []string
				for _, l := range strings.SplitAfter(string(f.Content), "\n") {
					if print.ShakableVar.MatchString(l) {
						dropped++
						continue
					}
					keep = append(keep, l)
				}
				f.Content = []byte(strings.Join(keep, ""))
			}
			mutated = append(mutated, f)
		}
		if dropped == 0 {
			return
		}
		declared.Add(1)
		if len(localErrors(t, mutated)) > 0 {
			failed.Add(1)
		} else {
			t.Errorf("%s: dropping %d shakable variables left code that compiles: the shaking keeps nothing that it needs to keep", c.Name, dropped)
		}
	})
	if declared.Load() == 0 || failed.Load() != declared.Load() {
		t.Errorf("%d of %d grammars with shakable variables failed to compile after dropping them", failed.Load(), declared.Load())
	}
}
