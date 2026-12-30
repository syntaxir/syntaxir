package print_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// tableOperators generates the parser with every Operators Rule run through the library's table
// interpreter: the setting go-static-operators off.
var tableOperators = common.GenOptions{NoOpt: []string{gobackend.StaticOperators}}

// staticEdgeCases are the grammars of the edges of the Operators Rules printed per rule
// (go-static-operators) that the other operator cases lack: a cut in an operator line of a rule without
// prefix operators, whose start reads the cut failure that the prefix operators clear (the static
// form calls them even when there are none); a cut in an operand line; operands with captures and
// without; a rule without trivia, one with trivia and one without led operators; and recovery and
// insertion in the lines of a rule with every kind of operator.
func staticEdgeCases() []codegentest.Case {
	cases := []codegentest.Case{
		{Name: "cut operator without prefix operators", Src: `rule main = e $$
rule e = #operators {
    operand [0-9]+
    operand "(" e ")"
    level { infix left "+" ^ "+" / "-" }
    level { postfix "!" ^ "?" / "!" }
}`, Inputs: []string{"1", "1++2", "1+2", "1-2", "1!?", "1!", "(1++2)-3", "1++", "(1+2)", "1!!?"}},
		{Name: "cut operand", Src: `rule main = e $$
rule e = #operators {
    operand "[" ^ e "]"
    operand [0-9]+
    level { infix left "," }
}`, Inputs: []string{"[1]", "[1", "1,[2,3]", "[", "1,", "[[1],2]"}},
		{Name: "operands only", Src: `rule main = e ";" $$
rule e = #operators {
    skip [ ]*
    operand x:[a-z]+ => text($x)
    operand "(" y:main ")" => $y
}`, Inputs: []string{"a;", " a ;", "(a;);", "1;", ";", "(;"}},
		{Name: "every kind with recovery and insertion", Src: `@start
rule main = e $$
rule ws = [ ]*
rule e = #operators {
    skip ws
    operand n:[0-9]+ => $n
    operand "(" ws x:e ws ")" #missing => $x
    operand "{" ws x:e ws "}" #recover(skip="}") => $x
    level { infix right "?" ^ ws t:level(e, sum) ws ":" }
    level sum { infix left "+" / "-" }
    level { infix none "==" }
    level { infix left "*" #missing }
    level { prefix "-" / "!" }
    level { postfix "!" / "[" ws e ws "]" }
}`, Inputs: []string{"1", "1 + 2 * 3", "1 ? 2 : 3", "1 ? 2 + 3 : 4 ? 5 : 6", "1 == 2 == 3", "-!1!", "1[2][3]", "(1", "{1 + }", "{ 1 + 2 }", "1 2", "1 ?", "", "((1)", "{", "1 + {2 x} * 3"}},
		// Operators of two levels that match the same text: the one declared first wins a tie, so the
		// order of the unrolled operators shows in the values.
		{Name: "operators of one length in declaration order", Src: `rule main = e $$
rule e = #operators {
    operand [0-9]
    level low { infix left "+" }
    level high { infix left [+*] }
    level { prefix "-" }
    level { prefix [-!] }
}`, Inputs: []string{"1+2*3", "1*2+3", "1+2+3", "-1+2", "!1*-2", "-1"}},
		// The two cases named for a cut above write ^, the beginning of a
		// line, which no text after a character on the line passes; these write the cut.
		{Name: "#cut in operators without prefix operators", Src: `rule main = e $$ / [0-9+!\-()]* $$
rule e = #operators {
    operand [0-9]+
    operand "(" e ")"
    level { infix left "+" #cut "+" / "-" }
    level { postfix "!" #cut "?" / "!" }
}`, Inputs: []string{"1", "1++2", "1+2", "1-2", "1!?", "1!", "(1++2)-3", "1++", "(1+2)", "1!!?"}},
		{Name: "#cut in an operand", Src: `rule main = e $$ / [0-9,\[\]]* $$
rule e = #operators {
    operand "[" #cut e "]"
    operand [0-9]+
    level { infix left "," }
}`, Inputs: []string{"[1]", "[1", "1,[2,3]", "[", "1,", "[[1],2]"}},
	}
	alphabet := strings.Split("0123456789+-*!?:=,()[]{} ab;^", "")
	rng := rand.New(rand.NewSource(550))
	for i := range cases {
		for range 30 {
			var b strings.Builder
			for range rng.Intn(14) {
				b.WriteString(alphabet[rng.Intn(len(alphabet))])
			}
			cases[i].Inputs = append(cases[i].Inputs, b.String())
		}
	}
	return cases
}

// staticCases are the cases of the comparisons of the Operators Rules printed per rule: the operator
// cases of design record 087, the carry cases, the nullable operands, the whole-rule actions, the
// operators that consume no input after a recorded failure and staticEdgeCases.
func staticCases() []codegentest.Case {
	cases := append(codegentest.OperatorCases(), codegentest.CarryCorpus()...)
	cases = append(cases, codegentest.NullableOperandCases()...)
	cases = append(cases, codegentest.OperatorsRuleWholeActionCases...)
	cases = append(cases, codegentest.EmptyRecordCases()...)
	return append(cases, staticEdgeCases()...)
}

// TestStaticOperatorsUnits compares the generated Go parsers, Node, recognizer and typed, with the
// engine on staticCases, with the Operators Rules printed per rule and through the table interpreter:
// results, expectations, errors and compute units; and the typed values of each form with those of
// the other and of the engine.
func TestStaticOperatorsUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
	cases := staticCases()
	for _, v := range []struct {
		name string
		opts common.GenOptions
	}{{"static", common.GenOptions{}}, {"static, a shared carry", withoutNodeSettings}, {"table", tableOperators}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, v.opts, nil) {
				t.Error(m)
			}
		})
	}
	t.Run("typed values", func(t *testing.T) {
		t.Parallel()
		codegentest.GeneratedTypesCorpus(t, goBin, cases, tableOperators)
	})
}

// TestStaticOperatorsInsertion compares the generated Go parsers with the engine in the missing-token
// mode on the cases with insertions, in both forms of the Operators Rules: results, errors and units,
// and the typed values.
func TestStaticOperatorsInsertion(t *testing.T) {
	t.Parallel()
	goBin := "go"
	cases := staticInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, o := range []common.GenOptions{{}, withoutNodeSettings, tableOperators} {
			for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, goBin, cases, o, 8, nil) {
				t.Error(m)
			}
		}
		for _, m := range codegentest.GeneratedTypesInsertionMismatches(t, goBin, cases, tableOperators, 8) {
			t.Error(m)
		}
	})
}

// TestStaticOperatorsRecognizeOnly compares the recognize-only parsers of the cases with insertions,
// in both forms of the Operators Rules, with the engine's recognition in the missing-token mode: the
// error and the units. A recognize-only parser inserts tokens through the recognizer's tables alone,
// so the functions printed per rule must make the insertion events for those tables too.
func TestStaticOperatorsRecognizeOnly(t *testing.T) {
	t.Parallel()
	goBin := "go"
	cases := staticInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, o := range []common.GenOptions{{}, withoutNodeSettings, tableOperators} {
			for _, m := range codegentest.GeneratedRecognizersMismatches(t, goBin, cases, o, 8, nil) {
				t.Errorf("%v %v: %s", o.Opt, o.NoOpt, m)
			}
		}
	})
}

// staticInsertionCases returns the cases of staticCases and of the nullable operand insertions whose
// grammars insert tokens (#missing).
func staticInsertionCases(t *testing.T) []codegentest.Case {
	t.Helper()
	var cases []codegentest.Case
	for _, c := range append(staticCases(), codegentest.NullableOperandInsertionCases()...) {
		if strings.Contains(c.Src, "#missing") {
			cases = append(cases, c)
		}
	}
	if len(cases) < 3 {
		t.Fatalf("%d cases with insertions", len(cases))
	}
	return cases
}

// formsMain is the program of eachForm: for each input of each case, in each
// unit, it prints a line of the parse of each of the two forms of the case's parser. The lines
// hold the Node result and its units; the typed result's error and units; the result of ParseReader
// over a reader of one byte at a time; the smallest Compute, Memory and Depth limits under which the
// parse ends as it does without limits, and the error at the limit below; the trace of the rule calls
// of the observed parse; the result in the missing-token mode when the grammar has insertions; and the
// results, units and statistics of a Document's parse of the input, of an edit that deletes its first
// unit, and of the edit that puts it back.
const formsMain = `package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing/iotest"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
IMPORTS)

type form struct {
	parse    func(s string, opts ...sxirruntime.ParseOption) (value.Node, error)
	value    func(s string, opts ...sxirruntime.ParseOption) error
	reader   func(s string, opts ...sxirruntime.ParseOption) (value.Node, error)
	document func(s string, opts ...sxirruntime.ParseOption) []string
	missing  bool
}

var forms = [][2]form{
FORMS}

func result(n value.Node, err error) string {
	b, _ := json.Marshal(map[string]any{"node": n, "err": fmt.Sprint(err)})
	return string(b)
}

// smallest returns the smallest limit under which the parse ends as it does without limits, and the
// error of the parse under the limit below it.
func smallest(f form, s string, u sxirruntime.ParseOption, limits func(uint64) sxirruntime.Limits) string {
	want := result(f.parse(s, u))
	lo, hi := uint64(0), uint64(1)
	for result(f.parse(s, u, sxirruntime.WithLimits(limits(hi)))) != want {
		lo, hi = hi, hi*2
		if hi > 1<<32 {
			return "none"
		}
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if result(f.parse(s, u, sxirruntime.WithLimits(limits(mid)))) == want {
			hi = mid
		} else {
			lo = mid
		}
	}
	_, err := f.parse(s, u, sxirruntime.WithLimits(limits(hi-1)))
	var le *sxirruntime.LimitError
	kind := "-"
	if errors.As(err, &le) {
		kind = fmt.Sprint(le.Kind)
	}
	return fmt.Sprintf("%d (%s)", hi, kind)
}

func line(f form, s string, bytes bool) string {
	u := sxirruntime.WithUnit(CODEPOINTS)
	if bytes {
		u = sxirruntime.WithUnit(BYTES)
	}
	var b strings.Builder
	var units uint64
	n, err := f.parse(s, u, sxirruntime.WithComputeReport(&units))
	fmt.Fprintf(&b, "parse %s units %d", result(n, err), units)
	var vunits uint64
	verr := f.value(s, u, sxirruntime.WithComputeReport(&vunits))
	fmt.Fprintf(&b, " | value %v units %d", verr, vunits)
	var runits uint64
	rn, rerr := f.reader(s, u, sxirruntime.WithComputeReport(&runits))
	fmt.Fprintf(&b, " | reader %s units %d", result(rn, rerr), runits)
	fmt.Fprintf(&b, " | compute %s", smallest(f, s, u, func(l uint64) sxirruntime.Limits { return sxirruntime.Limits{Compute: l} }))
	fmt.Fprintf(&b, " | memory %s", smallest(f, s, u, func(l uint64) sxirruntime.Limits { return sxirruntime.Limits{Memory: l} }))
	fmt.Fprintf(&b, " | depth %s", smallest(f, s, u, func(l uint64) sxirruntime.Limits { return sxirruntime.Limits{Depth: l} }))
	var events []instrument.TraceEvent
	f.parse(s, u, sxirruntime.WithTrace(func(e instrument.TraceEvent) { events = append(events, e) }))
	tr, _ := json.Marshal(events)
	fmt.Fprintf(&b, " | trace %s", tr)
	if f.missing {
		var munits uint64
		mn, merr := f.parse(s, u, sxirruntime.WithMissingTokens(8), sxirruntime.WithComputeReport(&munits))
		fmt.Fprintf(&b, " | missing %s units %d", result(mn, merr), munits)
	}
	fmt.Fprintf(&b, " | document %s", strings.Join(f.document(s, u), "; "))
	// A form takes one line of the output, and the message of joined errors has several.
	return strings.ReplaceAll(b.String(), "\n", "\\n")
}

func main() {
	var inputs [][][]byte // bytes, as an input may not be UTF-8
	data, err := os.ReadFile(os.Args[1])
	if err == nil {
		err = json.Unmarshal(data, &inputs)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for i, in := range inputs {
		for _, input := range in {
			s := string(input)
			for _, bytes := range []bool{false, true} {
				fmt.Printf("%d %q %v\n%s\n%s\n", i, s, bytes, line(forms[i][0], s, bytes), line(forms[i][1], s, bytes))
			}
		}
	}
}
`

// formSource is the source of a form of a case's parser, the package PKG, in formsMain.
const formSource = `{
		parse:  PKG.Parse,
		value:  func(s string, opts ...sxirruntime.ParseOption) error { _, err := PKG.ParseValue(s, opts...); return err },
		reader: func(s string, opts ...sxirruntime.ParseOption) (value.Node, error) { return PKG.ParseReader(iotest.OneByteReader(strings.NewReader(s)), opts...) },
		document: func(s string, opts ...sxirruntime.ParseOption) []string {
			d, err := PKG.NewDocument(s, opts...)
			if err != nil {
				return []string{err.Error()}
			}
			var out []string
			step := func() {
				var units uint64
				n, err := d.Parse(sxirruntime.WithComputeReport(&units))
				st := d.Stats()
				out = append(out, fmt.Sprintf("%s units %d evaluated %d reused %d", result(n, err), units, st.Evaluated, st.Reused))
				_, verr := d.ParseValue()
				out = append(out, fmt.Sprint(verr))
			}
			step()
			if s != "" {
				first := string([]rune(s)[:1])
				end := 1
				if d.Unit() == PKG.Bytes {
					end = len(first)
				}
				d.Edit(0, end, "")
				step()
				d.Edit(0, 0, first)
				step()
			}
			return out
		},
		missing: MISSING,
	}`

// TestStaticOperatorsAgree compares the parsers of staticCases generated with the Operators Rules
// printed per rule and through the table interpreter (operatorFormsAgree).
func TestStaticOperatorsAgree(t *testing.T) {
	t.Parallel()
	// Without the settings of nodeSettings, so that the smallest Memory limits are equal too.
	table := common.GenOptions{Opt: withoutNodeSettings.Opt, NoOpt: tableOperators.NoOpt}
	operatorFormsAgree(t, withoutNodeSettings, table, func(name, first, second string) {
		if !strings.Contains(first, "func operatorsParseOf") || strings.Contains(second, "func operatorsParseOf") {
			t.Fatalf("%s: the first parser must print the Operators Rules per rule, and the second not", name)
		}
	})
}

// operatorFormsAgree compares the parsers of staticCases generated with the options first and second,
// typed, with Documents and observability, on what the comparisons with the engine leave out: reader
// parses, the smallest Compute, Memory and Depth limits that a parse completes under and the error
// below them, the trace of an observed parse, the missing-token mode, and a Document's parses and
// edits. forms checks the sources of the two parsers of each case.
func operatorFormsAgree(t *testing.T, first, second common.GenOptions, forms func(name, first, second string)) {
	t.Helper()
	codegentest.NeedsBudgetControls(t)
	cases := staticCases()
	if !codegentest.Long() {
		// Every case runs in the long tier; the default tier keeps the edges and every third case.
		var some []codegentest.Case
		for i, c := range cases {
			if i%3 == 0 || strings.Contains(c.Src, "#missing") || strings.Contains(c.Src, "^") {
				some = append(some, c)
			}
		}
		cases = some
	}
	var source string // of the first parser of the case
	eachForm(t, cases, [2]common.GenOptions{first, second}, func(c codegentest.Case, k int, parser string) {
		if k == 0 {
			source = parser
		} else {
			forms(c.Name, source, parser)
		}
	}, func(input, a, b string) {
		if a != b {
			t.Errorf("%s: the forms differ\n first  %s\n second %s", input, codegentest.Clip(a, 2000), codegentest.Clip(b, 2000))
		}
	})
}

// eachForm generates two parsers of each case, one with each of opts, typed, with Documents and
// observability, and calls compare for each input in each unit with the lines that formsMain prints of
// their parses. check, called with the source of each parser and the index of its options, fails the
// test if the parser does not have the form that the options ask for.
func eachForm(t *testing.T, cases []codegentest.Case, opts [2]common.GenOptions, check func(c codegentest.Case, k int, parser string), compare func(input, a, b string)) {
	t.Helper()
	goBin := "go"
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("codegentest"))
	var imports, forms strings.Builder
	var inputs [][][]byte
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		missing := fmt.Sprint(strings.Contains(c.Src, "#missing"))
		forms.WriteString("\t{")
		for k, o := range opts {
			pkg := fmt.Sprintf("p%d%c", i, "ab"[k])
			o.Start, o.Types, o.Document, o.Observability = "main", true, true, true
			parser := codegentest.GeneratePackageIn(t, dir, "codegentest", pkg, g, o)
			check(c, k, parser)
			fmt.Fprintf(&imports, "\t%s \"codegentest/%s\"\n", pkg, pkg)
			forms.WriteString(strings.NewReplacer("PKG", pkg, "MISSING", missing).Replace(formSource) + ", ")
		}
		forms.WriteString("},\n")
		var data [][]byte
		for _, in := range c.Inputs {
			data = append(data, []byte(in))
		}
		inputs = append(inputs, data)
	}
	write("main/main.go", strings.NewReplacer("IMPORTS", imports.String(), "FORMS", forms.String(),
		"CODEPOINTS", "p0a.CodePoints", "BYTES", "p0a.Bytes").Replace(formsMain))
	data, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", "./main", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, codegentest.Clip(string(out), 4000))
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines)%3 != 0 || len(lines) == 0 {
		t.Fatalf("unexpected output:\n%s", codegentest.Clip(string(out), 4000))
	}
	for k := 0; k < len(lines); k += 3 {
		compare(lines[k], lines[k+1], lines[k+2])
	}
}
