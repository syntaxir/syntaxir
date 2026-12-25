package print_test

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// optimizationCases are grammars on which the optimizations of lean typed Go act, with inputs at their
// edges: guards that skip alternatives, value-free repetitions of classes, runs of classes, classes of
// many ranges, literals around the length that is compared in place, and concat calls that can be
// fused.
func optimizationCases() []codegentest.Case {
	alphabet := append(strings.Split("abcdefghijklmnopqrstuvwxyz0123456789 _é日", ""), "\xff", "\xe6\x97")
	cases := []codegentest.Case{
		{Name: "guards of words", Src: `rule main = (word / num / ident / -" ")* $$
rule word = "if" / "else" / "while" / "fn"
rule num = [0-9]+
rule ident = [a-z] [a-z0-9_]*
`, Inputs: []string{"if else while fn", "if1 x9", "123 abc", "", " ", "else9", "é", "while_", "fn fn fn", "zz 01 if"}},
		{Name: "scans", Src: `rule main = word (-[ ]* word)* -.* $$
rule word = [a-z]+
`, Inputs: []string{"a b c", "abc   def  ", "a  b ~~~ tail", "", "a", " ", "a\xff", "aé b"}},
		{Name: "class runs", Src: `rule main = (-([a-c] [d-f] [g-h] [0-9]) / -([x-z] [é] [日] "!") / -" ")* $$
`, Inputs: []string{"adg1 xé日!", "adg", "ad", "xé", "adh9 cfg0", "x日", "", "adg1adg1", "\xffdg1"}},
		{Name: "class tables", Src: `rule main = ([a-cf-hk-mp-rt-vx-z0-35-7]+ / [^a-cf-hk-mp-rt-vx-z0-35-7 ]+ / -" ")* $$
`, Inputs: []string{"abcfghklm", "defij", "abc def 012", "4 8", "xyz789", "", "é日", "\xff", "a4b"}},
		{Name: "inline literals", Src: `rule main = (l:lit / -" ")* $$
rule lit = "a" / "ab" / "abc" / "abcd" / "abcde" / "abcdef" / "日本" / "日本語日本語"
`, Inputs: []string{"a ab abc abcd abcde abcdef", "abcdefg", "日本 日本語日本語", "日本語", "ab abc", "abcd abcd", "", "x", "abcde"}},
		{Name: "concat fusion", Src: codegentest.ConcatFusion, Inputs: []string{"", ";;", "a;b;c", "a,b;a,bb;xy", "a;a,;x", "a,b,c;ab,c,d;xyz", "a;b;", "a,b;a;\xff"}},
		// The lines of an Operators Rule and a left-recursion leader are scopes without captures that
		// open frames, which the setting empty-scopes decides.
		{Name: "empty scopes", Src: `rule main = (e ";" l ";")* $$
rule e = #operators {
    operand "a"
    operand "(" e ")"
    level { infix left "+" }
}
rule l = l "b" / "b"
`, Inputs: []string{"a;b;", "a+(a+a)+a;bbb;", "(a;b;", "a+;b;", "a;;", "", "a;b;a+a;bb;", "((a));b"}},
	}
	rng := rand.New(rand.NewSource(7))
	for i := range cases {
		for range 120 {
			var b strings.Builder
			for range rng.Intn(14) {
				b.WriteString(alphabet[rng.Intn(len(alphabet))])
			}
			cases[i].Inputs = append(cases[i].Inputs, b.String())
		}
	}
	return append(cases, guardedClassCases()...)
}

// optimizationTests says for each registered optimization the test that shows a parser generated
// without it returns what the engine does, or "" where this file's TestOptimizationDisabledParity does.
// A test of another package names that package's directory from the root of the repository in
// parentheses. A flag that is missing here fails TestOptimizationsHaveTests, so a new optimization comes
// with a test, and so does a test that does not exist.
var optimizationTests = map[string]string{
	"terminals":              "TestTerminalProgramDisabledParity",
	"text-dispatch":          "TestLiteralTextPredicateDispatchDisabledParity",
	"field-compare":          "TestGeneratedTextFieldComparisons",
	"go-list-fields":         "TestTypedListFields",
	"dispatch":               "",
	"guards":                 "",
	"guarded-classes":        "TestGuardedClassDisabledParity",
	"scans":                  "",
	"outline":                "TestOptimizationDisabledTSParity (internal/backend/codegen/typescript/print)",
	"class-runs":             "",
	"class-tables":           "",
	"inline-literals":        "",
	"literal-misses":         "TestLiteralMisses",
	"plain-calls":            "",
	"threshold-store-all":    "",
	"empty-scopes":           "",
	"direct-left-calls":      "TestOptimizationDisabledUnits",
	"operator-terminals":     "TestOperatorTerminalsUnits",
	"trivia-guards":          "TestOptimizationDisabledUnits",
	"concat-fusion":          "",
	"class-forms":            "TestBuildSettingsKeepTheEngines (internal/testing/opttest)",
	"fused-fields":           "TestBuildSettingsKeepTheEngines (internal/testing/opttest)",
	"go-static-operators":    "TestStaticOperatorsUnits",
	"ordinary-modules":       "TestBuildSettingsKeepTheEngines (internal/testing/opttest)",
	"reader-commits":         "TestReaderCommits (internal/runtime/engine)",
	"typed-direct-rules":     "",
	"typed-lowering":         "TestTypedLowering",
	"direct-reads":           "",
	"lazy-input-count":       "TestLazyInputCountDisabledParity",
	"method-sharing":         "TestGeneratedUnsharedParsersMatchEngine",
	"used-features":          "",
	"literal-sharing":        "TestGeneratedUnsharedParsersMatchEngine",
	"ts-guarded-lengths":     "TestGuardedLengthsTS (internal/backend/codegen/typescript/print)",
	"ts-lazy-fields":         "TestLazyFieldsTS (internal/backend/codegen/typescript/print)",
	"ts-carry-fields":        "TestCarryFieldsTS (internal/backend/codegen/typescript/print)",
	"ts-shared-empty-fields": "TestSharedEmptyFieldsTS (internal/backend/codegen/typescript/print)",
	"ts-frame-reuse":         "TestFrameReuseTS (internal/backend/codegen/typescript/print)",
	"ts-pop-shrinks":         "TestPopShrinksTS (internal/backend/codegen/typescript/print)",
	"ts-deep-calls":          "TestDeepCallsSettingTS (internal/backend/codegen/typescript/print)",
	"ts-owned-conversion":    "TestOwnedConversionTS (internal/backend/codegen/typescript/print)",
	"ts-packed-failures":     "TestPackedFailuresTS (internal/backend/codegen/typescript/print)",
	"ts-settled-limit":       "TestSettledLimitTS (internal/backend/codegen/typescript/print)",
	"ts-growth-in-place":     "TestGrowthInPlaceTS (internal/backend/codegen/typescript/print)",
	"ts-literal-sharing":     "TestGeneratedSharingIdentity (internal/backend/codegen/common)",
	"typed-object-slabs":     "TestGeneratedTypedOutputRetentionFixture",
	"typed-list-slabs":       "TestGeneratedTypedOutputRetentionFixture",
	"typed-output-bootstrap": "TestGeneratedTypedOutputRetentionFixture",
	"typed-chunk-growth":     "TestTypedChunkGrowthControl (internal/backend/codegen/golang/print)",
	"sparse-memo":            "TestGeneratedTSSparseMemoControls (internal/backend/codegen/typescript/print)",
	"ts-merged-records":      "TestTSExecPassesKeepResultsAndSpends (internal/backend/codegen/typescript/print)",
	"ts-tested-inits":        "TestTSExecPassesKeepResultsAndSpends (internal/backend/codegen/typescript/print)",
}

// outputFlagTests says for each registered optimization that changes the output (ChangesOutput) the
// test of the contract it changes. Such an optimization is not in optimizationTests: a parser
// generated without it is the ordinary one, and a parser generated with it is not compared with the
// engine as the ordinary one is.
var outputFlagTests = map[string]string{
	"spanless-values": "TestSpanlessValues",
}

// flagTestProblems returns what is wrong with the tests that the flags name: an optimization without
// a test of its disabled form (or, if it changes the output, of its changed contract), an output
// change that is also in the parity tests, a test that names an unregistered optimization, and a
// contract test for a flag that does not change the output.
func flagTestProblems(flags []pass.Flag, keeps, changes map[string]string) []string {
	var out []string
	known := map[string]pass.Flag{}
	for _, f := range flags {
		known[f.Name] = f
		if f.ChangesOutput {
			if changes[f.Name] == "" {
				out = append(out, fmt.Sprintf("the optimization %s changes the output and names no test of its contract", f.Name))
			}
			if _, ok := keeps[f.Name]; ok {
				out = append(out, fmt.Sprintf("the optimization %s changes the output, so the parity tests of the flags that keep behavior do not apply to it", f.Name))
			}
		} else if _, ok := keeps[f.Name]; !ok {
			out = append(out, fmt.Sprintf("the optimization %s has no test of its disabled form", f.Name))
		}
		if f.Doc == "" {
			out = append(out, fmt.Sprintf("the optimization %s has no description", f.Name))
		}
	}
	for _, tests := range []map[string]string{keeps, changes} {
		for name := range tests {
			if _, ok := known[name]; !ok {
				out = append(out, fmt.Sprintf("a test names %s, which is not a registered optimization", name))
			}
		}
	}
	for name := range changes {
		if f, ok := known[name]; ok && !f.ChangesOutput {
			out = append(out, fmt.Sprintf("%s names a contract test but does not change the output", name))
		}
	}
	return out
}

// TestOptimizationsHaveTests fails for an optimization that is registered and has no test of its
// disabled form (or, if it changes the output, of its changed contract), and for a test that names an
// optimization that does not exist.
func TestOptimizationsHaveTests(t *testing.T) {
	for _, p := range flagTestProblems(pass.Flags(), optimizationTests, outputFlagTests) {
		t.Error(p)
	}
	for _, tests := range []map[string]string{optimizationTests, outputFlagTests} {
		for flag, test := range tests {
			if test == "" {
				continue
			}
			if err := testExists(test); err != nil {
				t.Errorf("the test of %s: %v", flag, err)
			}
		}
	}
}

// root is the root of the repository, from the directory of this package.
const root = "../../../../.."

// namedTest matches a test that optimizationTests or outputFlagTests names: "TestName" for a test of
// this package, or "TestName (dir)" for one of the package in dir.
var namedTest = regexp.MustCompile(`^(Test\w+)(?: \(([\w/]+)\))?$`)

// testExists reports an error unless a test file of its package declares the test that test names.
func testExists(test string) error {
	m := namedTest.FindStringSubmatch(test)
	if m == nil {
		return fmt.Errorf("%q is not \"TestName\" or \"TestName (dir)\"", test)
	}
	dir := "."
	if m[2] != "" {
		dir = filepath.Join(root, m[2])
	}
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		return err
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "\nfunc "+m[1]+"(t *testing.T) {") {
			return nil
		}
	}
	return fmt.Errorf("no test file of %s declares %s", dir, m[1])
}

// testExists finds a test of this package and of another, and fails for a test that no file declares,
// for a directory without it, and for a name of another form.
func TestTestExists(t *testing.T) {
	for _, test := range []string{"TestOptimizationsHaveTests", "TestCanonicalizeDecisions (internal/middleend/codepass)"} {
		if err := testExists(test); err != nil {
			t.Errorf("%s: %v", test, err)
		}
	}
	for _, test := range []string{"TestNoSuchTest", "TestCanonicalizePassOff (internal/middleend/flowpass)", "TestCanonicalizePassOff (codepass", "canonicalize"} {
		if err := testExists(test); err == nil {
			t.Errorf("%s: found", test)
		}
	}
}

// A registry with an optimization that changes the output, which no flag of the real one does yet,
// shows the test check on its positive path: such a flag must name a contract test in place of a
// disabled-form test (TestOutputChangingFlagRegistry in internal/driver checks the opt-in rule).
func TestOutputChangingFlagChecks(t *testing.T) {
	fake := pass.Flag{Name: "fake-output", Kind: pass.KindPrinter, Doc: "changes the generated API", ChangesOutput: true}
	flags := append(slices.Clone(pass.Flags()), fake)

	has := func(problems []string, want string) bool {
		return slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, want) })
	}
	if got := flagTestProblems(flags, optimizationTests, outputFlagTests); !has(got, "fake-output changes the output and names no test") {
		t.Errorf("no contract test: %v", got)
	}
	contract := maps.Clone(outputFlagTests)
	contract["fake-output"] = "TestFakeOutputContract"
	if got := flagTestProblems(flags, optimizationTests, contract); len(got) != 0 {
		t.Errorf("with a contract test: %v, want none", got)
	}
	both := maps.Clone(optimizationTests)
	both["fake-output"] = ""
	if got := flagTestProblems(flags, both, contract); !has(got, "parity tests of the flags that keep behavior do not apply") {
		t.Errorf("in the parity tests too: %v", got)
	}
	if got := flagTestProblems(pass.Flags(), optimizationTests, contract); !has(got, "not a registered optimization") {
		t.Errorf("a contract test for an unregistered flag: %v", got)
	}
	if got := flagTestProblems(pass.Flags(), optimizationTests, map[string]string{"guards": "TestX"}); !has(got, "does not change the output") {
		t.Errorf("a contract test for a flag that keeps behavior: %v", got)
	}
}

// A program that links the generators has the flags of every part of the pipeline, listed by kind
// (pass, action pass, flow pass, exec pass, printer, storage) and by name within a kind, which is the
// order of the usage text of -opt and -no-opt and of the errors that list the names. The registry
// and the profiles over it are valid, and the profiles resolve to the values they declare.
func TestRegistryOfTheGenerators(t *testing.T) {
	want := []string{
		"direct-left-calls", "empty-scopes", "operator-terminals", "plain-calls", "threshold-store-all", "dispatch", "guards", "outline", "reader-commits", "scans", "trivia-guards",
		"concat-fusion", "field-compare", "go-list-fields", "text-dispatch",
		"class-runs", "class-tables", "guarded-classes", "inline-literals", "literal-misses", "terminals",
		"ts-merged-records", "ts-tested-inits",
		"class-forms", "fused-fields", "go-static-operators", "ordinary-modules", "typed-direct-rules", "typed-lowering",
		"direct-reads", "lazy-input-count", "literal-sharing", "method-sharing", "spanless-values", "ts-carry-fields", "ts-deep-calls", "ts-frame-reuse", "ts-growth-in-place", "ts-guarded-lengths", "ts-lazy-fields", "ts-literal-sharing", "ts-owned-conversion", "ts-packed-failures", "ts-pop-shrinks", "ts-settled-limit", "ts-shared-empty-fields", "used-features",
		"sparse-memo", "typed-chunk-growth", "typed-list-slabs", "typed-object-slabs", "typed-output-bootstrap",
	}
	if got := pass.Names(); !slices.Equal(got, want) {
		t.Errorf("the registry lists\n%v\nwant\n%v", got, want)
	}
	if err := driver.CheckRegistry(); err != nil {
		t.Error(err)
	}
	mem, err := driver.Profile("memory")
	if err != nil || mem.On("typed-object-slabs") || mem.On("typed-list-slabs") || !mem.On("typed-output-bootstrap") || !mem.On("guards") {
		t.Errorf("memory: %v", err)
	}
	size, err := driver.Profile("size")
	if err != nil || size.Value("inline-literals") != 0 || size.Value("class-tables") != 5 || !size.On("guards") {
		t.Errorf("size: %v", err)
	}
	// A profile is a preset of flags that keep behavior: it never sets one that changes the output.
	for _, name := range driver.Profiles() {
		s, err := driver.Profile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range pass.Flags() {
			if f.ChangesOutput && s.Value(f.Name) != f.Default {
				t.Errorf("profile %s sets %s, which changes the output", name, f.Name)
			}
		}
	}
}

// off returns the options for a lean typed parser with the optimizations off.
func off(names ...string) common.GenOptions {
	return common.GenOptions{Types: true, TypedOnly: true, NoOpt: names}
}

// generateShowingIR returns the code of a parser and the Core IR after the guards pass, which shows
// what the passes up to it did even where the code does not.
func generateShowingIR(t *testing.T, g *ast.Grammar, o common.GenOptions) ([]byte, string) {
	t.Helper()
	var ir strings.Builder
	o.Debug.PrintAfter, o.Debug.Output = []string{"guards"}, &ir
	code, err := codegentest.GenerateCode(t, g, o)
	if err != nil {
		t.Fatal(err)
	}
	return code, ir.String()
}

// optInValues is the value that TestOptimizationDisabledParity gives an optimization that the speed
// profile leaves off, and that is not 1.
var optInValues = map[string]int{"class-tables": 5}

// TestOptimizationDisabledParity compares lean typed parsers generated without an optimization with
// the engine, in both position units, for the optimizations that no other test covers; and checks
// that turning it off changes the generated code or the Core IR, so that a flag that does nothing is caught.
// For an optimization that the speed profile leaves off, it compares the parsers generated with it on,
// and checks that turning it on changes them.
func TestOptimizationDisabledParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	cases := optimizationCases()
	for _, f := range pass.Flags() {
		if optimizationTests[f.Name] != "" || f.ChangesOutput {
			continue
		}
		variant := off(f.Name)
		if f.Default == 0 {
			v := 1
			if o, ok := optInValues[f.Name]; ok {
				v = o
			}
			variant = off()
			variant.Opt = map[string]int{f.Name: v}
		}
		t.Run(f.Name, func(t *testing.T) {
			changed := false
			for _, c := range cases {
				g, err := parseTest(c.Src)
				if err != nil {
					t.Fatal(err)
				}
				on, onIR := generateShowingIR(t, g, off())
				without, withoutIR := generateShowingIR(t, g, variant)
				changed = changed || string(on) != string(without) || onIR != withoutIR
			}
			if !changed {
				t.Errorf("generating with the %s setting changes no parser of the cases: the flag does nothing there", f.Name)
			}
			codegentest.GeneratedTypesCorpus(t, filepath.Join(runtime.GOROOT(), "bin", "go"), cases, variant, 0)
		})
	}
}

// unitsExperiments are the experiment controls whose setting changes the units on purpose, so the
// comparison with the engine of the default settings does not hold for them. threshold-store-all
// stores every evaluation of a threshold rule, and its units and Memory count differ from the
// language's (docs/optimizations/logs/229-the-threshold-store-all-control.md); it is compared within
// its own mode, which no engine here takes, so that comparison is not made by this test.
var unitsExperiments = map[string]bool{"threshold-store-all": true}

// TestOptimizationDisabledUnits compares the compute units of generated Go parsers, Node and typed,
// with those of the engine of the default settings, with each setting that acts on generated Go
// away from its default and with every such setting off: a setting changes no units on any backend
// (Compute Units in spec/runtime/parsing.md). The cases include memoized rules called both for their
// values and as value-free twins, where a setting that changed which calls evaluate twins would
// change the units.
func TestOptimizationDisabledUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	var all []string
	type variant struct {
		name string
		opts common.GenOptions
	}
	var variants []variant
	for _, f := range pass.Flags() {
		if f.Backends&pass.GeneratedGo == 0 || f.ChangesOutput || unitsExperiments[f.Name] {
			continue
		}
		o := common.GenOptions{NoOpt: []string{f.Name}}
		if f.Default == 0 {
			v := 1
			if x, ok := optInValues[f.Name]; ok {
				v = x
			}
			o = common.GenOptions{Opt: map[string]int{f.Name: v}}
		} else {
			all = append(all, f.Name)
		}
		variants = append(variants, variant{f.Name, o})
	}
	variants = append(variants, variant{"all", common.GenOptions{NoOpt: all}})
	// The grammars of design record 083 hold the shapes of its settings, which the parity cases lack.
	cases := append(codegentest.FlagParityCases(), codegentest.EqualUnitsCases()...)
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}

// TestIntegerOptimizationValuesParity compares parsers generated with other values of the optimizations
// that take a count with the engine: any value is correct, and a profile may pick it.
func TestIntegerOptimizationValuesParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	cases := optimizationCases()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, f := range pass.Flags() {
		if !f.Int || f.ChangesOutput {
			continue
		}
		for _, v := range []int{1, 2, 3, 5, 8} {
			if v == f.Default {
				continue
			}
			t.Run(fmt.Sprintf("%s=%d", f.Name, v), func(t *testing.T) {
				opts := off()
				opts.Opt = map[string]int{f.Name: v}
				codegentest.GeneratedTypesCorpus(t, goBin, cases, opts, 0)
			})
		}
	}
}

// TestOptimizationCombinationsParity compares parsers generated with every optimization of the Core
// passes and of lowering off, and with a seeded sample of pairs off, with the engine.
func TestOptimizationCombinationsParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	var names []string
	for _, f := range pass.Flags() {
		if f.Kind != pass.KindStorage && !f.ChangesOutput {
			names = append(names, f.Name)
		}
	}
	cases := optimizationCases()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	t.Run("all", func(t *testing.T) { codegentest.GeneratedTypesCorpus(t, goBin, cases, off(names...), 0) })
	rng := rand.New(rand.NewSource(11))
	pairs := 3
	if codegentest.Long() {
		pairs = 12
	}
	for range pairs {
		a, b := names[rng.Intn(len(names))], names[rng.Intn(len(names))]
		t.Run(a+"+"+b, func(t *testing.T) { codegentest.GeneratedTypesCorpus(t, goBin, cases, off(a, b), 0) })
	}
}

// nodeRouteModes are the ways a Node or recognizer parser is generated, which take routes other than
// lean typed Go: the ordinary Node parser, one with observability, one with limit controls, and the
// recognizer.
var nodeRouteModes = []struct {
	name string
	opts common.GenOptions
}{
	{"plain", common.GenOptions{NoLimitControls: true}},
	{"observability", common.GenOptions{NoLimitControls: true, Observability: true}},
	{"limits", common.GenOptions{}},
	{"recognize", common.GenOptions{NoLimitControls: true, Recognize: true}},
}

// TestOptimizationDisabledNodeRouteParity compares Node and recognizer parsers generated with an
// optimization off with the engine, in every mode of nodeRouteModes. The flag tests above generate
// lean typed Go; these are the other routes, where a pass applies in some modes and not in others.
func TestOptimizationDisabledNodeRouteParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	var all []string
	for _, f := range pass.Flags() {
		if f.Kind != pass.KindStorage && !f.ChangesOutput {
			all = append(all, f.Name)
		}
	}
	sets := [][]string{{"guards"}, {"scans"}, {"text-dispatch"}, {"inline-literals"}, {"guarded-classes"}, all}
	for _, mode := range nodeRouteModes {
		for _, set := range sets {
			name := mode.name + "/" + strings.Join(set, "+")
			if len(set) == len(all) {
				name = mode.name + "/all"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.NoOpt = set
				codegentest.GeneratedParsersCorpus(t, goBin, codegentest.FlagParityCases(), o)
			})
		}
	}
}

// TestOptimizationDisabledNodeRouteNegativeControl shows that the comparison of the test above
// fails for a parser that is wrong: with the guards off and a literal of the grammar changed in the
// generated code, the parser differs from the engine on the inputs that contain the literal.
func TestOptimizationDisabledNodeRouteNegativeControl(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, mode := range nodeRouteModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			o := mode.opts
			o.NoOpt = []string{"guards"}
			var changed atomic.Bool
			mutate := func(code []byte) []byte {
				out := strings.ReplaceAll(string(code), `"while"`, `"whilx"`)
				if out != string(code) {
					changed.Store(true)
				}
				return []byte(out)
			}
			if got := codegentest.GeneratedParsersMismatches(t, goBin, codegentest.FlagParityCases(), o, mutate); len(got) == 0 {
				t.Errorf("a parser with a changed literal matches the engine")
			}
			if !changed.Load() {
				t.Errorf("the generated code has no literal \"while\" to change: the control proves nothing")
			}
		})
	}
}

// TestProfilesParity compares lean typed parsers generated with each profile with the engine, in both
// position units: a profile only fixes flag values, so it changes the code and never the results.
func TestProfilesParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	cases := optimizationCases()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, name := range driver.Profiles() {
		t.Run(name, func(t *testing.T) {
			opts := off()
			opts.Optimize = name
			codegentest.GeneratedTypesCorpus(t, goBin, cases, opts, 0)
		})
	}
}

// profileRouteModes are the Go routes on which the profiles are compared with the engine beyond lean
// typed Go: the ordinary Node parser, with observability, with limit controls, the recognizer, and the
// Document runner.
var profileRouteModes = append(slices.Clone(nodeRouteModes), struct {
	name string
	opts common.GenOptions
}{"document", common.GenOptions{Document: true}})

// TestProfilesRouteParity compares Node, recognizer and Document parsers generated with each profile
// other than speed with the engine, in every mode of profileRouteModes and in both position units. A
// profile only fixes flag values, so it must change the code and never the results on any route;
// TestProfilesParity does the same for lean typed Go, TestProfilesStreamParity for ParseStream, and
// the print package for TypeScript.
func TestProfilesRouteParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	for _, name := range driver.Profiles()[1:] {
		for _, mode := range profileRouteModes {
			t.Run(name+"/"+mode.name, func(t *testing.T) {
				t.Parallel()
				o := mode.opts
				o.Optimize = name
				codegentest.GeneratedParsersCorpus(t, goBin, codegentest.FlagParityCases(), o)
			})
		}
	}
}

// TestProfilesRouteNegativeControl shows that the comparison of the test above notices a wrong parser
// on the Document route, which only this file's tests compare: a changed literal differs from the
// engine, and the unchanged parsers do not.
func TestProfilesRouteNegativeControl(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	o := common.GenOptions{Document: true, Optimize: "size"}
	if got := codegentest.GeneratedParsersMismatches(t, goBin, codegentest.FlagParityCases(), o, nil); len(got) != 0 {
		t.Fatalf("the unchanged Document parsers differ from the engine:\n%s", got[0])
	}
	var changed atomic.Bool
	mutate := func(code []byte) []byte {
		out := strings.ReplaceAll(string(code), `"while"`, `"whilx"`)
		if out != string(code) {
			changed.Store(true)
		}
		return []byte(out)
	}
	got := codegentest.GeneratedParsersMismatches(t, goBin, codegentest.FlagParityCases(), o, mutate)
	if !changed.Load() {
		t.Fatal(`the generated code has no literal "while" to change: the control proves nothing`)
	}
	if len(got) == 0 {
		t.Errorf("a Document parser with a changed literal matches the engine")
	}
}

// TestProfilesStreamParity compares ParseStream generated with each profile other than speed with the
// engine's: the elements, the reads before each and the final error, as TestGeneratedStreamMatchesEngine does.
func TestProfilesStreamParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		if testing.Short() {
			t.Skip("builds generated code")
		}
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		cases := append([]codegentest.Case(nil), streamCorpus...)
		for _, c := range codegentest.GenCorpus(t) {
			if strings.Contains(c.Src, "#stream") {
				cases = append(cases, c)
			}
		}
		for _, name := range driver.Profiles()[1:] {
			t.Run(name, func(t *testing.T) { testGeneratedStreams(t, goBin, cases, common.GenOptions{Optimize: name}) })
		}
	})
}

// Each profile other than speed changes the generated code, so that a profile that sets nothing is caught.
func TestProfilesChangeTheCode(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	for _, name := range driver.Profiles()[1:] {
		changed := false
		for _, c := range optimizationCases() {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			base, _ := generateShowingIR(t, g, off())
			o := off()
			o.Optimize = name
			got, _ := generateShowingIR(t, g, o)
			changed = changed || string(base) != string(got)
		}
		if !changed {
			t.Errorf("the profile %s generates the same parsers as speed for every case", name)
		}
	}
}

// The guide lists every profile with the flags it sets.
func TestProfilesAreInTheGuide(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "docs", "guide", "code-generation.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range driver.Profiles() {
		if !strings.Contains(string(doc), "| `"+n+"` | ") {
			t.Errorf("the guide has no row for the profile %s", n)
		}
		for flag := range driver.ProfileValues(n) {
			row := ""
			for _, line := range strings.Split(string(doc), "\n") {
				if strings.HasPrefix(line, "| `"+n+"` | ") {
					row = line
				}
			}
			if !strings.Contains(row, "`"+flag+"`") {
				t.Errorf("the guide row of the profile %s does not name the flag %s that it sets", n, flag)
			}
		}
	}
}
