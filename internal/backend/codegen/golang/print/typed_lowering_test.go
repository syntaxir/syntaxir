package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedLoweringOn turns typed-lowering on.
var typedLoweringOn = map[string]int{typedlower.TypedLowering: 1}

// typedLoweringCases are grammars for the registers of static types: rules that make a struct with and without the
// context of their action, pass on the struct of another rule, join two struct types in a choice, are memoized,
// called in loops, as options and in predicates, and fail after a part that made a struct.
var typedLoweringCases = []codegentest.Case{
	{Name: "static structs", Src: `type W = node[string]
type P = { Name W; Value W }
type L = { Items []P }
type Out = { Head P; Opt *P; Rest L }
@start
rule main Out = h:pair o:(";" p:pair => $p)? r:list $$ => Out{Head: $h, Opt: $o, Rest: $r}
rule list L = "[" xs:(x:pair -","?)* "]" => L{Items: map($xs, (e) => e.$x)}
rule pair P = n:word "=" v:word => P{Name: $n, Value: $v}
rule word W = ([a-zé😁]+) #atomic`, Inputs: []string{"a=b[]", "a=b;c=d[e=f,g=h]", "é=😁;é=é[😁=é]", "a=b;[]", "a=b;c=d[e=f,g=]", "a=b[e=f", "a", ""}},
	{Name: "static joins", Src: `type W = node[string]
type A = { X W }
type B = { Y W; Z W }
type C = { Es []E }
type E ~ A | B
type Out = { First E; Rest C }
@start
rule main Out = f:elem r:many $$ => Out{First: $f, Rest: $r}
rule many C = xs:(-"," x:elem)* => C{Es: map($xs, (e) => e.$x)}
rule elem E = (b / a)
rule a A = "a" x:word => A{X: $x}
rule b B = &("b" word) "b" y:word "." z:word => B{Y: $y, Z: $z}
rule word W = ([c-z]+) #atomic`, Inputs: []string{"ac", "bd.e", "ac,bd.e,af", "bd,ac", "bd.", "ac,", ""}},
	{Name: "static memoized", Src: `type W = node[string]
type P = { Name W }
type Q = { P P; T W }
type R = { Qs []Q }
@start
rule main R = qs:(x:q)* $$ => R{Qs: map($qs, (e) => e.$x)}
rule q Q = (p:pair t:bang / p:pair t:dot) => Q{P: $p, T: $t}
rule pair P = "(" n:word ")" => P{Name: $n}
rule bang W = ("!") #atomic
rule dot W = (".") #atomic
rule word W = ([a-z]+) #atomic`, Inputs: []string{"(a)!(b).", "(a).(b)!(c).", "(a)", "(a).(b", ""}},
}

// TestTypedLowering compares the typed Go parsers generated with typed-lowering on with the engine: errors and the
// compute units of the typed parse, on typedLoweringCases and the corpus of the typed parsers.
func TestTypedLowering(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...)
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{Opt: typedLoweringOn}, nil) {
		t.Error(m)
	}
	// The unfused form of an action gives another function to lower.
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, typedLoweringCases, common.GenOptions{Opt: typedLoweringOn, NoOpt: []string{"concat-fusion"}}, nil) {
		t.Errorf("without concat-fusion: %s", m)
	}
}

// TestTypedLoweringSpanless compares parsers generated with spanless-values with typed-lowering on and off: the
// values, which hold no range in either, and the errors are equal.
func TestTypedLoweringSpanless(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testTypedLoweringSpanless)
}

func testTypedLoweringSpanless(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("typedspanless"))
	type form struct{ src, start string }
	var forms []form
	var inputs [][]string
	for _, c := range typedLoweringCases {
		forms, inputs = append(forms, form{src: c.Src}), append(inputs, c.Inputs)
	}
	for _, c := range spanlessCases {
		forms, inputs = append(forms, form{c.grammar, "main"}), append(inputs, c.inputs)
	}
	lowered := 0
	for i, c := range forms {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		for pkg, on := range map[string]int{"off": 0, "on": 1} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: c.start, Types: true,
				Opt: map[string]int{"spanless-values": 1, typedlower.TypedLowering: on}})
			if err != nil {
				t.Fatal(err)
			}
			if on == 1 && strings.Contains(string(code), "func tnew_") {
				lowered++
			}
			write(fmt.Sprintf("c%d/%s/parser.go", i, pkg), string(code))
		}
		write(fmt.Sprintf("c%d/cmp_test.go", i), fmt.Sprintf(`package c
import ("encoding/json"; "fmt"; "testing"; off "typedspanless/c%[1]d/off"; on "typedspanless/c%[1]d/on")
func TestEqual(t *testing.T) {
	for _, in := range %#[2]v {
		a, ea := off.ParseValue(in)
		b, eb := on.ParseValue(in)
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		if string(ja) != string(jb) || fmt.Sprint(ea) != fmt.Sprint(eb) {
			t.Errorf("%%q: off %%s (%%v), on %%s (%%v)", in, ja, ea, jb, eb)
		}
	}
}
`, i, inputs[i]))
	}
	if lowered < len(typedLoweringCases) {
		t.Errorf("%d parsers have static constructors, want at least %d", lowered, len(typedLoweringCases))
	}
	cmd := childexec.Command("go", "test", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestTypedLoweringValues compares the typed values and the errors of the same parsers with the engine and with the
// conversion of the Node result, with and without limit controls. In the long tier, parsers whose constructors
// set another range, whose memo gives another value or whose joins hold another member must be caught.
func TestTypedLoweringValues(t *testing.T) {
	t.Parallel()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	on := common.GenOptions{Opt: typedLoweringOn}
	codegentest.EachMode(t, func(t *testing.T) {
		codegentest.GeneratedTypesCorpusTyped(t, goBin, append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...), on, codegentest.ConvertRoute())
		observed := common.GenOptions{Opt: typedLoweringOn, Observability: true}
		for _, m := range codegentest.GeneratedTypesMismatchesTyped(t, goBin, typedLoweringCases, observed, codegentest.ConvertRoute(), nil, len(typedLoweringCases)) {
			t.Errorf("with observability: %s", m)
		}
		if !codegentest.Long() {
			return
		}
		for _, c := range []struct{ name, old, new string }{
			{"a struct whose range starts at its end", `p\.At\(start\), p\.At\(p\.Pos\)`, "p.At(start+p.Pos-start), p.At(p.Pos)"},
			{"a struct whose range is in offsets", `p\.At\(start\), p\.At\(p\.Pos\)`, "int32(start), int32(p.Pos)"},
			{"a constructor that leaves the range out", `\tv\.Span = sxirinput\.Span\{Start: start, End: end\}\n`, "\t_, _ = start, end\n"},
			{"a memo answer that gives another struct", `return v\.\(\*(types\.\w+)\), true`, "_ = v\n\t\treturn new($1), true"},
			{"a memo adapter that reports a failed call as a match", `(func \w+Boxed\(p \*\w+\.TParser\) \(any, bool\) \{\n\tv, )ok( := \w+\(p\)\n)\tif !ok \{\n\t\treturn nil, false\n\t\}\n`, "${1}_${2}"},
			{"a join conversion that gives another member", `any\((v\d+)\)\.\(types\.E\)`, "func() types.E { _ = $1; return types.E(&types.A{}) }()"},
		} {
			changed, re := 0, regexp.MustCompile(c.old)
			mutate := func(b []byte) []byte {
				out := re.ReplaceAllString(string(b), c.new)
				if out != string(b) {
					changed++
				}
				return []byte(out)
			}
			if got := codegentest.GeneratedTypesMismatchesTyped(t, goBin, typedLoweringCases, on, codegentest.ConvertRoute(), mutate, len(typedLoweringCases)); len(got) == 0 || changed == 0 {
				t.Errorf("%s (%d parsers changed) agrees with the engine", c.name, changed)
			}
		}
	})
}

// typedLoweringArtifacts matches what the setting adds to a parser: the constructors that return static types and the
// adapters of the rules that return them.
var typedLoweringArtifacts = regexp.MustCompile(`\btnewc?_\w+\(|\bi\d+Boxed\(`)

// TestTypedLoweringShape checks the code of typed-lowering: on, each case has constructors of static types and a rule
// that returns one, and a rule whose action reads no context takes none; off, nothing of it is printed, and a
// parser with typed Documents is the same byte for byte.
func TestTypedLoweringShape(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	gen := func(src string, opts common.GenOptions) string {
		t.Helper()
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		opts.Package, opts.Start, opts.Types = "p", "main", true
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		return string(code)
	}
	for _, c := range typedLoweringCases {
		on, off := gen(c.Src, common.GenOptions{Opt: typedLoweringOn}), gen(c.Src, common.GenOptions{})
		if !strings.Contains(on, "tnew_") {
			t.Errorf("%s: no constructor makes a struct without a context", c.Name)
		}
		if typedLoweringArtifacts.MatchString(off) {
			t.Errorf("%s: off, the parser has constructors or adapters of static types", c.Name)
		}
		if a, b := gen(c.Src, common.GenOptions{Document: true, Opt: typedLoweringOn}), gen(c.Src, common.GenOptions{Document: true}); a != b {
			t.Errorf("%s: typed-lowering changes a parser with typed Documents", c.Name)
		}
	}
}

// TestTypedLoweringLimitBoundary checks that typed-lowering keeps every event where it was: for each input of
// typedLoweringCases, the parsers with it on and off succeed at the same least compute limit and fail alike below it.
func TestTypedLoweringLimitBoundary(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated typed consumers")
	}
	limitBoundary(t, typedlower.TypedLowering, typedLoweringCases, common.GenOptions{Opt: typedLoweringOn}, common.GenOptions{})
}
