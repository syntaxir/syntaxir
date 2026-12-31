package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// featureCase is a grammar whose parses use the library feature f, with the options it needs and the
// statements of a test that parse with it (in the package of the parser).
type featureCase struct {
	name  string
	f     common.Feature
	src   string
	opts  common.GenOptions
	parse string
}

var featureCases = []featureCase{
	{name: "memo", f: common.FeatureMemo, src: "rule main = a \"x\" / a \"y\" / a \"z\" $$\nrule a = \"(\" a \")\" / \"b\"",
		parse: `for _, in := range []string{"((b))z", "(b)y", "bx"} { Parse(in) }`},
	{name: "left_recursion", f: common.FeatureLeftRecursion, src: "rule main = e $$\nrule e = e \"+\" n / n\nrule n = [0-9]+",
		parse: `Parse("1+2+3")`},
	{name: "recovery", f: common.FeatureRecovery, src: `rule main = x:("q" _|_ #recover(skip="z")) {len($x) == 2} $$`,
		parse: `Parse("qz")`},
	{name: "operators", f: common.FeatureOperators, src: codegentest.Arith, parse: `Parse("1+2*3")`},
	{name: "vars", f: common.FeatureVars, src: codegentest.ActionVariableCases[0].Src, parse: `Parse("ab")`},
	{name: "skip_runs", f: common.FeatureSkipRuns, src: codegentest.SkipRunGrammars[0].Src, parse: `Parse("abxbcxac")`},
	// A run site calls RunBegin, not SkipBegin, once its walks go back over input (the site turns hot
	// after RunHotSpan characters of it): the entry that marks the feature must be on this path too.
	{name: "run_sites", f: common.FeatureSkipRuns, src: codegentest.RunSiteGrammars[0].Src, parse: `Parse(strings.Repeat("x", 300) + "z")`},
	{name: "scan_sites", f: common.FeatureScanSites, src: codegentest.ScanSiteGrammars[0].Src, parse: `Parse(strings.Repeat("ab", 200) + "w" + strings.Repeat("ab", 200) + "!")`},
	{name: "missing", f: common.FeatureMissing, src: `rule main = "(" [a-z]* ")" #missing ";" #missing $$`,
		parse: `Parse("(a", WithMissingTokens(2))`},
	{name: "rule_ends", f: common.FeatureRuleEnds, src: "rule main = x:item $$ => $x\nrule item = a:\"a\" => list($a)",
		opts: common.GenOptions{Opt: map[string]int{flowplan.PassRuleEnds: 1}}, parse: `Parse("a")`},
	{name: "stream", f: common.FeatureStream, src: codegentest.Records, opts: common.GenOptions{Stream: true},
		parse: `ParseStream(strings.NewReader("#records\na=1\n"), func(Node) error { return nil })`},
	{name: "document", f: common.FeatureDocument, src: "rule main = \"a\"+ $$", opts: common.GenOptions{Document: true},
		parse: `d, err := NewDocument("aa"); if err == nil { d.Parse() }`},
	{name: "observe", f: common.FeatureObserve, src: "rule main = \"a\"+ $$", opts: common.GenOptions{Observability: true},
		parse: `Parse("aa", WithTrace(func(TraceEvent) {}))`},
	{name: "budget", f: common.FeatureBudget, src: "rule main = \"a\"+ $$",
		parse: `Parse("aa", WithLimits(Limits{Compute: 1000}))`},
}

// TestFeatureWitness checks the witness of the feature analysis: a parser of each grammar whose
// parses use a feature runs with the features the analysis finds, and the same parser generated with
// that feature removed from the recorded set (the negative control) panics in its first use, so that
// the check every generated-parser test runs under the tag sxir_feature_witness can fail.
func TestFeatureWitness(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.PinOrdinary(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("feattest")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range featureCases {
		g, err := compiletest.Parse(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, drop := range []bool{false, true} {
			pkg := c.name
			if drop {
				pkg += "_dropped"
			}
			t.Run(pkg, func(t *testing.T) {
				opts := c.opts
				opts.NoLimitControls = c.f != common.FeatureBudget
				found := common.FeatureSet(0)
				codegentest.SetGenHooks(t, &print.Hooks{Features: func(s common.FeatureSet) common.FeatureSet {
					found = s
					if drop {
						return s &^ common.FeatureSet(c.f)
					}
					return s
				}})
				opts.Lib = common.LibImport
				opts.Package, opts.Module, opts.Start = pkg, "feattest/"+pkg, "main"
				files, err := codegentest.Generate(t, g, opts)
				if err != nil {
					t.Fatal(err)
				}
				if !found.Has(c.f) {
					t.Fatalf("the analysis found %s, without %s", found, common.FeatureSet(c.f))
				}
				for _, f := range files {
					path := filepath.Join(dir, pkg, filepath.FromSlash(f.Path))
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, f.Content, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				program := "package " + pkg + "\n\nimport (\n\t\"strings\"\n\t\"testing\"\n)\n\nvar _ = strings.NewReader\n\nfunc TestUse(t *testing.T) {\n\t" + c.parse + "\n}\n"
				if err := os.WriteFile(filepath.Join(dir, pkg, "use_test.go"), []byte(program), 0o644); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	results := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && (f[0] == "ok" || f[0] == "FAIL") && strings.HasPrefix(f[1], "feattest/") {
			results[strings.TrimPrefix(f[1], "feattest/")] = f[0]
		}
	}
	for _, c := range featureCases {
		if got := results[c.name]; got != "ok" {
			t.Errorf("%s: the parser with the analysed features: %q, want ok\n%s", c.name, got, out)
		}
		if got := results[c.name+"_dropped"]; got != "FAIL" || !strings.Contains(string(out), fmt.Sprintf("uses feature %#x outside", uint32(c.f))) {
			t.Errorf("%s: the parser without %s: %q, want the panic of the witness (the negative control)", c.name, common.FeatureSet(c.f), got)
		}
	}
}

// TestAnalyzeFeatures checks the features that the analysis finds for small grammars, as the Go
// printer records them in a parser generated with FeatureWitness: none of the grammar's for a grammar
// without memoized, recursive-left, recovering or Operators rules, and those of the options, of which
// the limit controls are on unless NoLimitControls turns them off. By default the rules of each case have ends
// of their own (rule-ends), whose feature is absent without that setting.
func TestAnalyzeFeatures(t *testing.T) {
	t.Parallel()
	const budget = common.FeatureBudget
	for i, tc := range []struct {
		src  string
		opts common.GenOptions
		want common.FeatureSet
	}{
		{src: `rule main = "a" "b"* $$`, want: common.FeatureSet(budget)},
		{src: `rule main = "a" "b"* $$`, opts: common.GenOptions{NoLimitControls: true}},
		{src: `rule main = "a" $$`, opts: common.GenOptions{Document: true, Stream: false, Observability: true},
			want: common.FeatureSet(common.FeatureDocument | common.FeatureObserve | budget)},
		{src: "rule main = e $$\nrule e = e \"+\" n / n\nrule n = [0-9]+", want: common.FeatureSet(budget | common.FeatureMemo | common.FeatureLeftRecursion | common.FeatureScanSites)},
		// The repetitions in the skip of the Operators Rule are run sites.
		{src: codegentest.Arith, want: common.FeatureSet(budget | common.FeatureOperators | common.FeatureSkipRuns)},
		// A rule that no entry point reaches adds nothing.
		{src: "@start\nrule main = \"a\" $$\nrule unused = (\"q\" #recover(skip=\"z\")) e\nrule e = e \"+\" / \"n\"", opts: common.GenOptions{NoLimitControls: true}},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			g, err := compiletest.Parse(tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got := map[bool]common.FeatureSet{}
			ends := true
			codegentest.SetGenHooks(t, &print.Hooks{Features: func(s common.FeatureSet) common.FeatureSet {
				got[ends] = s
				return s
			}})
			opts := tc.opts
			opts.FeatureWitness, opts.Package, opts.Module, opts.Start = true, "feat", "example.com/feat", "main"
			for _, ends = range []bool{true, false} {
				want := tc.want
				if ends {
					want |= common.FeatureSet(common.FeatureRuleEnds)
				} else {
					opts.NoOpt = []string{flowplan.PassRuleEnds}
				}
				if _, err := codegentest.Generate(t, g, opts); err != nil {
					t.Fatal(err)
				}
				// Memoization follows the compiler's choice for the rules; compare it only where the case names it.
				if !tc.want.Has(common.FeatureMemo) {
					got[ends] &^= common.FeatureSet(common.FeatureMemo)
				}
				if got[ends] != want {
					t.Errorf("%q %+v: features %q, want %q", tc.src, opts, got[ends], want)
				}
			}
		})
	}
}
