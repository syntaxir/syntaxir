package print_test

import (
	"bytes"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/bench/textcompare"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// ruleEndCases are the cases of the ends of rules: a rule for each form of an end, a line of an Operators
// Rule for each, and the values that recovery, streams of captures and left recursion give a rule.
func ruleEndCases() []codegentest.Case {
	return append(codegentest.FlagParityCases(),
		codegentest.Case{Name: "line ends", Src: codegentest.LineEnds, Inputs: codegentest.LineEndsInputs},
		codegentest.Case{Name: "rule ends", Src: codegentest.RuleEnds, Inputs: codegentest.RuleEndsInputs},
		codegentest.EqualUnitsCases()[0], codegentest.EqualUnitsCases()[1])
}

func ruleEndOptions(opts common.GenOptions) common.GenOptions {
	opts.Opt = nodeSettingValues(0, 0, 1)
	return opts
}

// withoutRuleEnds returns opts with the parser of ruleEndOptions without rule-ends.
func withoutRuleEnds(opts common.GenOptions) common.GenOptions {
	opts.Opt = withoutNodeSettings.Opt
	return opts
}

// TestRuleEnds checks the ends of their own that rule-ends gives the rules of generated Node parsers
// (libgo.Rule.End): the parsers return the values and the errors of the engine and count its units, in
// both position units, with and without source information, for a new Document and with observability.
// Its negative controls are parsers whose ends lose the range of a struct or of a text and the
// conversion of a scope or of a text to a node type, which must not agree.
func TestRuleEnds(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testRuleEnds)
}

// TestRuleEndsThresholdText checks the threshold rules whose value is the text of their match (Threshold
// Entries in spec/runtime/parsing.md): with rule-ends the method of a call holds the body of the rule, which
// makes no value, inside the threshold policy, and without it calls the body. The parsers of both return
// the values and the errors of the engine and count its units.
func TestRuleEndsThresholdText(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	i := slices.IndexFunc(codegentest.EqualUnitsCases(), func(c codegentest.Case) bool { return c.Name == "threshold rule, text" })
	if i < 0 {
		t.Fatal("no case of threshold text rules")
	}
	c := codegentest.EqualUnitsCases()[i]
	for _, v := range []struct {
		name string
		opts common.GenOptions
		flat bool
	}{{"off", withoutRuleEnds(common.GenOptions{}), false}, {"on", ruleEndOptions(common.GenOptions{}), true}} {
		t.Run(v.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			opts := v.opts
			opts.Package = "g"
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, rule := range []string{"w", "v"} {
				_, method, ok := strings.Cut(string(code), "// "+rule+", called as by invokePlain")
				method, _, end := strings.Cut(method, "\n}\n")
				if !ok || !end || !strings.Contains(method, "p.ThresholdStore(") {
					t.Fatalf("rule %s has no method that keeps its threshold entries", rule)
				}
				if flat := strings.Contains(method, "p.ThrReach("); flat != v.flat {
					t.Errorf("rule %s: the method holds the body: %v, want %v", rule, flat, v.flat)
				}
			}
			for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, "go", []codegentest.Case{c}, v.opts, nil) {
				t.Error(m)
			}
		})
	}
}

func testRuleEnds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := "go"
	cases := ruleEndCases()
	g, err := parseTest(codegentest.RuleEnds)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, ruleEndOptions(common.GenOptions{Package: "g"}))
	if err != nil {
		t.Fatal(err)
	}
	// Each operation of a rule end that the grammar has a rule for.
	for _, want := range []string{"p.FinishMade(", "p.FinishRead(", "p.FinishBox(", "c.Finish(", "c.DropCreated()",
		"c.RuleFailed(", "p.FinishScope(", "p.FinishText(", "p.AttachCaptures("} {
		if !bytes.Contains(code, []byte(want)) {
			t.Errorf("no rule end has %s", want)
		}
	}
	if bytes.Contains(code, []byte("].Action = ")) {
		t.Error("a rule with an end of its own keeps the function of its action")
	}
	for _, c := range []struct {
		name string
		opts common.GenOptions
	}{
		{"plain", common.GenOptions{}},
		{"source information", common.GenOptions{SourceInfo: true}},
		{"document", common.GenOptions{Document: true}},
		{"observability", common.GenOptions{Observability: true}},
		{"no limit controls", common.GenOptions{NoLimitControls: true}},
	} {
		for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, ruleEndOptions(c.opts), nil) {
			t.Errorf("%s: %s", c.name, m)
		}
	}
	if codegentest.FixtureBudgetControls(t) {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, ruleEndOptions(common.GenOptions{}), nil) {
			t.Errorf("units: %s", m)
		}
	}
	ends := cases[len(cases)-3 : len(cases)-2]
	for _, m := range []struct{ name, from, to string }{
		{"the range of a struct", "p.FinishMade(", "endAsIs(p, "},
		{"the node type of a scope", "p.FinishScope(", "endOfScope(p, "},
		{"the node type of a text", "p.FinishText(", "endOfText(p, "},
		{"the start of a text", "(r, p.At(start), p.At(p.Pos), p.Text(", "(r, p.At(p.Pos), p.At(p.Pos), p.Text("},
	} {
		mutate := func(src []byte) []byte {
			out := bytes.ReplaceAll(src, []byte(m.from), []byte(m.to))
			if bytes.Equal(out, src) {
				t.Errorf("the control that loses %s changes nothing", m.name)
			}
			return append(out, []byte(`
func endAsIs(_ *rt.Parser, n *rt.StoredNode, _, _ int32) *rt.StoredNode { return n }
func endOfScope(_ *rt.Parser, _ *rt.Rule, n *rt.StoredNode) *rt.StoredNode {
	if n != nil {
		rt.D(n).SetFresh(false)
	}
	return n
}
func endOfText(p *rt.Parser, _ *rt.Rule, start, end int32, text string) *rt.StoredNode {
	return p.NewTerminal(start, end, text, rt.FlagTerminal)
}
`)...)
		}
		if len(codegentest.GeneratedParsersMismatches(t, goBin, ends, ruleEndOptions(common.GenOptions{}), mutate)) == 0 {
			t.Errorf("a parser whose rule ends lose %s agrees with the engine", m.name)
		}
	}
}

// ruleEndInsertionCases are the cases of the ends of rules in the missing-token mode: staticInsertionCases,
// text rules that fail after an insertion, which the parse undoes (one whose failure another rule follows that
// inserts at the same site and position), and lines whose actions read an operator that was inserted.
func ruleEndInsertionCases(t *testing.T) []codegentest.Case {
	t.Helper()
	return append(staticInsertionCases(t),
		codegentest.Case{Name: "an insertion in a text rule that fails", Src: `rule main = (t / [a-z]+) $$
rule t = ("a" "b" #missing "c") #atomic`, Inputs: []string{"ad", "ac", "abc", "abd", "a", ""}},
		codegentest.Case{Name: "an insertion again after a text rule that fails", Src: `rule main = (t / u) $$
rule t = ("a" b "c") #atomic
rule u = "a" b "d"
rule b = "b" #missing`, Inputs: []string{"ad", "ac", "abc", "abd", "a", ""}},
		codegentest.Case{Name: "an inserted operator that an action reads", Src: `type Bin = { L _; Op _; R _ }
rule main = e $$
rule e = #operators {
    operand x:[0-9] y:"," #missing => ($x, $y)
    operand "(" e ")" #missing
    level { infix left "+" #missing => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix left o:"*" ";" #missing => Bin{L: $lhs, Op: $o, R: $rhs} }
    level { prefix "-" ":" #missing => list($rhs, $op) }
    level { postfix "!" "?" #missing => len(list($lhs)) }
}`, Inputs: []string{"1,", "1", "1,+2,", "1,2,", "12", "1*2", "1*;2,", "-1", "-:1", "1!", "1!?", "(1", "(1)", "-(1!", ""}},
	)
}

// TestRuleEndsInsertion compares the parsers with rule-ends with the engine in the missing-token mode: the
// values, the errors and the units.
func TestRuleEndsInsertion(t *testing.T) {
	t.Parallel()
	cases := ruleEndInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		if testing.Short() {
			t.Skip("builds generated code")
		}
		for _, opts := range []common.GenOptions{{}, {SourceInfo: true}} {
			for _, m := range codegentest.GeneratedParsersInsertionMismatches(t, "go", cases, ruleEndOptions(opts), 8, nil) {
				t.Errorf("source information %v: %s", opts.SourceInfo, m)
			}
		}
	})
}

// recognizerEndCases are cases whose recognizers have rules that make a value, which the parse reads.
func recognizerEndCases() []codegentest.Case {
	return []codegentest.Case{
		{Name: "text captures", Src: codegentest.TextCaptures, Inputs: codegentest.TextCaptureInputs},
		{Name: "typed text fields", Src: textcompare.Grammar, Inputs: textcompare.Inputs},
	}
}

// TestRuleEndsRecognizers checks the ends of the rules of a recognizer whose values the parse reads: with
// rule-ends the recognizers have them, and return the errors of the engine and count its units. Its negative
// control is recognizers whose text ends make an empty text, which must not agree.
func TestRuleEndsRecognizers(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		if testing.Short() {
			t.Skip("builds generated code")
		}
		cases := recognizerEndCases()
		ends := 0
		for _, opts := range []common.GenOptions{{}, {SourceInfo: true}, {NoLimitControls: true}} {
			for _, m := range codegentest.GeneratedRecognizersMismatches(t, "go", cases, ruleEndOptions(opts), 0, func(code []byte) []byte {
				if bytes.Contains(code, []byte("recRules[")) && bytes.Contains(code, []byte("].End = ")) {
					ends++
				}
				return code
			}) {
				t.Errorf("%+v: %s", opts, m)
			}
		}
		if want := 3 * len(cases); ends != want {
			t.Errorf("%d recognizers have rule ends, want %d", ends, want)
		}
		const text = "p.Text(start, p.Pos))\n\treturn v\n"
		changed := false
		empty := codegentest.GeneratedRecognizersMismatches(t, "go", cases[:1], ruleEndOptions(common.GenOptions{}), 0, func(code []byte) []byte {
			changed = bytes.Contains(code, []byte(text))
			return bytes.ReplaceAll(code, []byte(text), []byte("p.Text(start, start))\n\treturn v\n"))
		})
		if !changed || len(empty) == 0 {
			t.Errorf("recognizers whose text ends make an empty text (changed: %v) agree with the engine", changed)
		}
	})
}

// TestRuleEndsOnlyWhereMade checks that rule-ends changes no recognizer and no typed-only parser that runs
// no end, the library that it carries included, and changes those that do.
func TestRuleEndsOnlyWhereMade(t *testing.T) {
	codegentest.PinOrdinary(t)
	calculator, texts := codegentest.EqualUnitsCases()[1].Src, codegentest.TextCaptures
	recognizer := common.GenOptions{RecognizeOnly: true}
	typedOnly := common.GenOptions{Types: true, TypedOnly: true}
	for _, c := range []struct {
		name, src string
		opts      common.GenOptions
		ends      bool
	}{
		{"recognizer of the calculator", calculator, recognizer, false},
		{"recognizer of the rule ends", codegentest.RuleEnds, recognizer, false},
		{"recognizer of the text captures", texts, recognizer, true},
		{"typed-only calculator", calculator, typedOnly, false},
		{"typed-only rule ends", codegentest.RuleEnds, typedOnly, false},
		{"typed calculator with nodes", calculator, common.GenOptions{Types: true}, true},
	} {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		var out [2]string
		for i, opts := range []common.GenOptions{withoutRuleEnds(c.opts), ruleEndOptions(c.opts)} {
			opts.Package, opts.Module, opts.Start = "p", "example.com/p", "main"
			files, err := codegentest.GenerateRaw(t, g, opts)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			for _, f := range files {
				out[i] += f.Path + "\n" + string(f.Content)
			}
		}
		if ends := strings.Contains(out[1], "].End = "); ends != c.ends {
			t.Errorf("%s: the parser has rule ends: %v, want %v", c.name, ends, c.ends)
		}
		if changed := out[0] != out[1]; changed != c.ends {
			t.Errorf("%s: rule-ends changes the parser: %v, want %v", c.name, changed, c.ends)
		}
	}
}

// TestRuleEndsShared checks that rules whose ends do the same have one function: two text rules, two rules
// with captures of the same shape, and the rules of the recognizer with those of the Node table. A rule
// whose action differs has a function of its own.
func TestRuleEndsShared(t *testing.T) {
	codegentest.PinOrdinary(t)
	g, err := parseTest(`rule main = a:first b:second c:left d:right e:other {text($c[0]) == text($d[0])} $$
rule first = [a-z]+ #atomic
rule second = [0-9]+ #atomic
rule left = x:first "," => list($x)
rule right = x:second ";" => list($x)
rule other = x:first "." => list($x, $x)
`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, ruleEndOptions(common.GenOptions{Package: "g", Start: "main", Recognize: true}))
	if err != nil {
		t.Fatal(err)
	}
	ends := map[string]map[string]string{}
	for _, m := range regexp.MustCompile(`\t(\w+)\[(\d+)\]\.End = (\w+)\n`).FindAllStringSubmatch(string(code), -1) {
		if ends[m[1]] == nil {
			ends[m[1]] = map[string]string{}
		}
		ends[m[1]][m[2]] = m[3]
	}
	node := ends["rules"]
	if len(node) != 6 {
		t.Fatalf("the Node table has the ends %v, want those of 6 rules", node)
	}
	if node["1"] != node["2"] {
		t.Error("two text rules have ends of their own")
	}
	if node["3"] != node["4"] {
		t.Error("two rules with the same action have ends of their own")
	}
	if node["5"] == node["3"] {
		t.Error("two rules with different actions share an end")
	}
	if len(ends["recRules"]) == 0 {
		t.Error("the recognizer has no ends")
	}
	for id, end := range ends["recRules"] {
		if node[id] != end {
			t.Errorf("rule %s: the end %s in the recognizer, %s in the Node table", id, end, node[id])
		}
	}
}

// TestTextRulesUndoInsertions checks that the method of a text rule that runs flat with rule-ends restores the
// insertions on the path where its match fails, as the call of a rule that builds its value does. Every caller
// that goes on after a failed call restores them too, so a method that kept them would give the same results,
// and TestRuleEndsInsertion could not tell.
func TestTextRulesUndoInsertions(t *testing.T) {
	codegentest.PinOrdinary(t)
	cases := ruleEndInsertionCases(t)
	g, err := parseTest(cases[len(cases)-2].Src)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, ruleEndOptions(common.GenOptions{Package: "g", Start: "main"}))
	if err != nil {
		t.Fatal(err)
	}
	const save, restore = "start, rec, mm = p.Pos, len(p.Recovered), p.MissingLen()", "\n\tp.RestoreMissing(start, rec, mm)\n"
	// The method of the table of the parses without insertion records none.
	inserting := 0
	for _, f := range regexp.MustCompile(`(?s)\n// t, [^\n]*\(body inlined\)\nfunc .*?\n\}\n`).FindAllString(string(code), -1) {
		if saves := strings.Contains(f, save); saves != strings.Contains(f, restore) {
			t.Errorf("the method saves the insertions: %v, and does not restore what it saves\n%s", saves, f)
		} else if saves {
			inserting++
		}
	}
	if inserting != 1 {
		t.Errorf("%d flat methods of the text rule restore the insertions, want the one of the insertion table", inserting)
	}
}

// TestTextRulesRunFlat checks the printed text rules (core.TextRule): with rule-ends the method of a plain
// one holds its body and calls its end without a value of the body, in the table and in its traced copy,
// and no function of its own body saves a mark; without it the method calls a body that does.
func TestTextRulesRunFlat(t *testing.T) {
	codegentest.PinOrdinary(t)
	g, err := parseTest(`rule main = field ("," field)* $$
rule field = ("\"" ([^"] / "\"\"")* "\"" / [^,\n]*) #atomic
`)
	if err != nil {
		t.Fatal(err)
	}
	// The methods of the recognizer have another prefix.
	inlined := regexp.MustCompile(`(?s)\n// field, called as by invokePlain \(body inlined\)\nfunc r(\d.*?)\n\}\n`)
	for _, observed := range []bool{false, true} {
		opts := common.GenOptions{Package: "g", Start: "main", Observability: observed}
		off, err := codegentest.GenerateCode(t, g, withoutRuleEnds(opts))
		if err != nil {
			t.Fatal(err)
		}
		if len(inlined.FindAll(off, -1)) > 0 {
			t.Errorf("observed %v: field runs flat without rule-ends", observed)
		}
		on, err := codegentest.GenerateCode(t, g, ruleEndOptions(opts))
		if err != nil {
			t.Fatal(err)
		}
		found := inlined.FindAllSubmatch(on, -1)
		if want := map[bool]int{false: 1, true: 2}[observed]; len(found) != want {
			t.Errorf("observed %v: field runs flat in %d tables, want %d", observed, len(found), want)
		}
		for _, m := range found {
			if body := string(m[1]); !strings.Contains(body, "EmptyFrame, nil, start)") {
				t.Errorf("observed %v: the method of field does not end with its end\n%s", observed, body)
			} else if strings.Contains(body, "p.Mark()") {
				t.Errorf("observed %v: the method of field saves a mark\n%s", observed, body)
			}
		}
		if a, b := bytes.Count(on, []byte("p.Mark()")), bytes.Count(off, []byte("p.Mark()")); a >= b {
			t.Errorf("observed %v: %d marks with rule-ends and %d without", observed, a, b)
		}
	}
}

// memoryOfForm matches the smallest Memory limit in a line of formsMain, and the kind of the error under
// the limit below it.
var memoryOfForm = regexp.MustCompile(` \| memory (\d+) \(([^)]*)\)`)

// TestRuleEndsAgree compares the parsers of ruleEndCases with and without rule-ends on what the
// comparison with the engine leaves out: reader parses, the smallest Compute and Depth limits that a
// parse completes under and the error below them, the trace of an observed parse, and the results, the
// units and the reuse of a Document over edits. The smallest Memory limit with rule-ends is at most the
// one without, as an end records no struct that is the result of the action.
func TestRuleEndsAgree(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	cases := ruleEndCases()
	if !codegentest.Long() {
		cases = cases[len(cases)-4:]
	}
	// One rule and a thousand: what an action records besides its result must not stay.
	var sizes []string
	for _, item := range []string{"nab ", "qhab ", "zhab ", "bhab ", "Aa,b ", "(ab c) ", "[[]] ", "Bab! "} {
		sizes = append(sizes, item, strings.Repeat(item, 1000))
	}
	cases = append(cases, codegentest.Case{Name: "rule ends by size", Src: codegentest.RuleEnds, Inputs: sizes})
	// The same for the applications of one operator and of a thousand, in one Operators Rule.
	sizes = nil
	for _, item := range [][2]string{{"m1", "+2"}, {"m1", "!"}, {"ma", "^b"}, {"r1a", ",A"}, {"s1", "+a"}, {"c1", "+2"}, {"c1", "*a"}, {"n1", "+2"}, {"e", "+1"}} {
		sizes = append(sizes, item[0]+item[1], item[0]+strings.Repeat(item[1], 1000))
	}
	cases = append(cases, codegentest.Case{Name: "line ends by size", Src: codegentest.LineEnds, Inputs: sizes})
	eachForm(t, cases, [2]common.GenOptions{ruleEndOptions(common.GenOptions{}), withoutNodeSettings}, func(c codegentest.Case, k int, parser string) {
		if ends := strings.Contains(parser, "].End = "); ends != (k == 0) {
			t.Fatalf("%s: the parser of form %d has rule ends: %v", c.Name, k, ends)
		}
	}, sameButMemory(t))
}

// sameButMemory returns the comparison of the lines of a form with rule-ends and of one without it (eachForm):
// they are equal but for the smallest Memory limit, which is at most that of the form without it.
func sameButMemory(t *testing.T) func(input, on, off string) {
	return func(input, on, off string) {
		a, b := memoryOfForm.FindStringSubmatch(on), memoryOfForm.FindStringSubmatch(off)
		if a == nil || b == nil {
			t.Errorf("%s: no memory limit\n with    %s\n without %s", input, codegentest.Clip(on, 2000), codegentest.Clip(off, 2000))
			return
		}
		with, err1 := strconv.ParseUint(a[1], 10, 64)
		without, err2 := strconv.ParseUint(b[1], 10, 64)
		if err1 != nil || err2 != nil || with > without || a[2] != b[2] {
			t.Errorf("%s: the smallest memory limit is%s with rule ends and%s without", input, a[0], b[0])
		}
		if on, off := memoryOfForm.ReplaceAllString(on, ""), memoryOfForm.ReplaceAllString(off, ""); on != off {
			t.Errorf("%s: the forms differ\n with    %s\n without %s", input, codegentest.Clip(on, 2000), codegentest.Clip(off, 2000))
		}
	}
}

// TestRuleEndsVerifyEveryPass generates parsers of RuleEnds with rule-ends in the option sets of
// codegentest.VerifyVariants with the verification after every pass, so that the form of a struct that
// is the result of its rule (action.Site.Result) is checked where the passes make it.
func TestRuleEndsVerifyEveryPass(t *testing.T) {
	codegentest.PinOrdinary(t)
	g, err := parseTest(codegentest.RuleEnds)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range codegentest.VerifyVariants() {
		if v.Stream {
			continue // the grammar has no #stream repetition
		}
		opts := v.Opts
		opts.Opt = maps.Clone(opts.Opt)
		if opts.Opt == nil {
			opts.Opt = map[string]int{}
		}
		opts.Opt[flowplan.PassRuleEnds] = 1
		opts.Package, opts.Start, opts.Debug.VerifyEach = "verifyeach", "main", true
		if _, err := codegentest.GenerateCode(t, g, opts); err != nil {
			t.Errorf("%s: %v", v.Name, err)
		}
	}
}

// TestRuleEndsAreShared checks that rules with equal ends call one function: the local that holds the
// result of an action has no name of its own in the end of a rule (Generator.actionStmts). Rules whose
// actions differ keep an end each.
func TestRuleEndsAreShared(t *testing.T) {
	codegentest.PinOrdinary(t)
	// The actions cannot fail: an end that reports a failure names its rule.
	g, err := parseTest(`type Item = { Key node[string]; N int }
rule main = a:one b:two c:three $$
rule one Item = "1" x:word => Item{Key: $x, N: 1}
rule two Item = "2" x:word => Item{Key: $x, N: 1}
rule three Item = "3" x:word => Item{Key: $x, N: 2}
rule word = [a-z]+ #atomic
`)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, ruleEndOptions(common.GenOptions{Package: "g", Start: "main"}))
	if err != nil {
		t.Fatal(err)
	}
	ends := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)\nfunc (\w+)\(p \*(?:rt\.)?Parser, \w+ \*(?:rt\.)?Rule, \w+ \*(?:rt\.)?CaptureFrame, [^\n]*\{\n(.*?)\n\}\n`).FindAllSubmatch(code, -1) {
		if name, ok := ends[string(m[2])]; ok {
			t.Errorf("the ends %s and %s have the same text", name, m[1])
		}
		ends[string(m[2])] = string(m[1])
	}
	count := func(text string) (n int) {
		for body := range ends {
			if strings.Contains(body, text) {
				n++
			}
		}
		return n
	}
	// One end for one and two, and one for three.
	if n := count("p.FinishMade("); n != 2 {
		t.Errorf("%d functions end the three rules that make a struct, want 2", n)
	}
	if n := strings.Count(string(code), "].End = "); n < 4 {
		t.Errorf("%d rules have an end of their own, want at least the three and main", n)
	}
}
