package print_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// parseValueEntry is ParseValue of a parser with the settings opt, whose values the fixtures compare as JSON,
// which holds the text and the range of every node and struct.
func parseValueEntry(opt map[string]int) fastTierEntry {
	return fastTierEntry{
		opts:   common.GenOptions{Types: true, Module: "example.com/generated", Opt: opt},
		entry:  regexp.MustCompile(`TStartFast\(trules\[(\d+)\], input, o\); ok \{\n\t*a := &tslabs\{\}\n\t*if v, err, done := (?:rt\.)?TFinishFast\(p, a, (fastTyped\d+(?:Boxed)?), `),
		off:    "ParseValue has no fast tier: ",
		mutate: print.SetTypedFastLowering,
		calls: `package PKG

import (
	"encoding/json"
	"fmt"

	"fixture/EXACT"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var fastValue, exactValue string

func show(v any) string {
	b, err := json.Marshal(v)
	return fmt.Sprint(string(b), " ", err)
}

func fast(in string, opts ...sxirruntime.ParseOption) error {
	v, err := ParseValue(in, opts...)
	fastValue = show(v)
	return err
}

func exact(in string, opts ...sxirruntime.ParseOption) error {
	v, err := EXACT.ParseValue(in, opts...)
	exactValue = show(v)
	return err
}

func values() (string, string) { return fastValue, exactValue }
`,
		tier: `package PKG

import (
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

func starts(in string, opts ...sxirruntime.ParseOption) bool {
	o, err := libgo.ResolveOptions(sxirGrammar, opts)
	if err != nil {
		return false
	}
	_, ok := libgo.TStartFast(trules[START], in, o)
	return ok
}

func fastOnly(in string, opts ...sxirruntime.ParseOption) (error, bool) {
	o, err := libgo.ResolveOptions(sxirGrammar, opts)
	if err != nil {
		return nil, false
	}
	p, ok := libgo.TStartFast(trules[START], in, o)
	if !ok {
		return nil, false
	}
	_, err, done := libgo.TFinishFast(p, &tslabs{}, RUN, func(v any) any { return v })
	return err, done
}
`,
	}
}

// typedFastSites is fastTierGrammar with typed values: hot scan and run sites whose walks build values, memoized
// calls, a lookahead of a memoized rule, recursion through the memo and a plain rule on a cycle of calls.
const typedFastSites = `type W = node[string]
type R = { Xs []W }
type N = { In *N }
type Item ~ R | N | W
type Out = { Items []Item }
@start
rule main Out = is:(i:item)* $$ => Out{Items: map($is, (e) => e.$i)}
rule item Item = (v:a "y" / "q" v:a / v:w "!" / v:w "?" / v:w "." / &n v:n / v:o / v:k) => $v
rule a R = xs:(v:x)+ => R{Xs: map($xs, (e) => e.$v)}
rule x W = ("x") #atomic
rule w W = ([ab]+) #atomic
rule n N = ("(" v:n? ")" / "(" v:n? "]") => N{In: $v}
rule o W = ("<" (o / "-")* ">") #atomic
rule k W = ("select"i "!" / "\uFFFD" ";" / "é" / "~" [^\n] / [xz ]) #atomic
`

// typedFastValues is a grammar of the values that a typed fast parse makes: string nodes held as offsets, structs,
// lists on the scratch stack, a join, an option, an integer of an action that fails at run time (a value of
// three characters), a predicate over two captures, a memoized rule that three alternatives call, an anchor of a
// line, and expected names, which a fast parse leaves out.
const typedFastValues = `type W = node[string]
type P = { K W; V W }
type Q = { N int }
type L = { Items []I }
type T = { Name W; In *L }
type I ~ P | Q | L | T | W
type Out = { Items []I; Tail node[string] }
@start
rule main Out = is:(-ws i:item -";")* ws t:("." / "é!" / "end"i) $$ => Out{Items: map($is, (e) => e.$i), Tail: $t}
rule item I = pair / size / tag / list / word
rule pair P = k:word "=" v:word => P{K: $k, V: $v}
rule size Q = "%" v:word => Q{N: 100 / (len($v) - 3)}
rule tag T = "<" n:word ">" i:list? "</" e:word {text($e) == text($n)} ">" => T{Name: $n, In: $i}
rule list L = "(" is:(i:item -",")* ")" => L{Items: map($is, (e) => e.$i)}
rule word W = ([a-zé😁]+) #atomic @error("a word")
rule ws = (^ "#" [^\n]* "\n" / [ \n])*
`

// typedFastShapes is a grammar whose captures and rules have shapes that the operations of the library evaluate: a
// choice of a tuple and a single value, a captured sequence with a repetition, a repetition of tuples, captures in
// nested alternatives of a rule without an action, and captures without an element, which are the range of their
// match. Each value ends at the position, which a literal moves without a store in the host.
const typedFastShapes = `type Out = { A _; B _; C _ }
@start
rule main Out = a:(w "," w "." / w -";" / w) "|" b:(w (":" w)*) c:(w? "!")* d:item e:(-"+" -w -".")? f:(-"(" -")") $$ => Out{A: $a, B: $b, C: list($c, $d, $e, $f)}
rule item = (k:w "=" / "<" k:w ">") / l:"é" / "-"
rule w = [a-zé]+
`

// typedFastFails is a grammar of memoized rules with a capture that fail after a call that failed past its start, in
// a parse that goes on: the memo holds the position where such a body ended, which is that of the failed call. One of
// the two called rules is printed in its caller.
const typedFastFails = `type W = node[string]
type F = { V W }
type Out = { Items []F }
@start
rule main Out = is:(v:a ";" / v:a ":" / v:b ";" / v:b ":" / v:d)* $$ => Out{Items: map($is, (e) => e.$v)}
rule a F = "-" v:c => F{V: $v}
rule b F = "=" v:(c / e) => F{V: $v}
rule c W = ("x" "y") #atomic
rule e W = ("x" "x" "y") #atomic
rule d F = v:f => F{V: $v}
rule f W = ([-=;:xyz]) #atomic
`

// typedScanCase is the case of codegentest.FastTierCases with the name name for the scan loops of a typed parser. The
// typed table builds a value for each character of a repetition whose value is a list, and such a loop is neither a
// stretch nor a scan that the first byte answers. With atomic the rules below the start rule take their match as
// their value; without it the action of the start rule reads no value, so the loops build none.
func typedScanCase(name string, atomic bool) fastTierCase {
	for _, c := range codegentest.FastTierCases() {
		if c.Name != name {
			continue
		}
		src := regexp.MustCompile(`(?m)^rule [a-z] = .*$`).ReplaceAllString(c.Src, "$0 #atomic")
		if !atomic {
			src = strings.Replace(strings.Replace(c.Src, "rule main =", "rule main int =", 1), " $$\n", " $$ => 1\n", 1)
		}
		return fastTierCase{name: "typed " + name, src: src, inputs: c.Inputs, fast: true}
	}
	panic("no case " + name)
}

// typedFastCases are the cases of the typed fast tier that TestTypedFastTierMutants prints without a lowering.
func typedFastCases() map[string]fastTierCase {
	sites := []string{"", "x", "xy", "qx", "q", "ab!", "ab?ab!z x", "()", "(()]", "((()])", "(", "<>", "<<>>", "<-<->->",
		"SELECT!", "SeLeCt!", "selec!", "\xff;", "\uFFFD;", "é", "\xc3", "~é", "~\xff", "~\U0001F600x", "~",
		strings.Repeat("<", 40) + strings.Repeat("-", 10) + strings.Repeat(">", 40)}
	for _, n := range []int{15, 16, 17, 40, 150} {
		xs, ab := strings.Repeat("x", n), strings.Repeat("ab", n)
		sites = append(sites, xs+"y", "q"+xs, xs, xs+"y"+xs+"y", ab+"!", ab+"?", ab+".", ab+"?"+ab+".", ab, ab+"?"+ab+"!"+xs+"y q"+xs, ab+"c",
			strings.Repeat("(", n)+strings.Repeat(")", n), strings.Repeat("(", n)+strings.Repeat("]", n), strings.Repeat("<", n)+strings.Repeat(">", n-1))
	}
	values := []string{"", ".", "é!", "END", "a;.", "a=b;.", "é=😁é;.", "a=abc;.", "%ab;%abcde;.", "%abc;.", "a=ab;%é😁é;.", "%é😁;.", "(a,%abc", "(a,%abc;.", "%", "a=é😁;(a,b=c,(),);end",
		"<a>(b)</a>;.", "<é></é>;<a>(<b>(c=d,)</b>,e)</a>;.", "<a>(b)</b>;.", "<a>(%abc)</b>;.", "<a>(%ab)</b>;.", "<a>(%ab)</a>;.", "<a>(b)</a", "(a,b;.", "(a,(b,(c,),),);.",
		"# é\na;\n#x\n b=c;\n.", "a; #x\n.", "a", "a;", "=;.", "a=;.", "a=b\xff;.", "é;😁;é😁=😁é;é!",
		strings.Repeat("(", 30) + "a," + strings.Repeat("),", 29) + ");.", strings.Repeat("a=b;", 50) + "."}
	shapes := []string{"a,b.|c-()", "a|bc:é:de-()", "é,é.|é!-()", "a|b!é!!ké=()", "a|b!<é>+éé.()", "a,b.|c:d!é+a.()", "ab|c!é()", "a,|b-()", "a,b|b-()", "a|b:-()", "a|b", "", "a|b!a=+()", "a|b!<a+b.()", "a|b-(", "a|b-+a()", "é;|b-()", "a;b|c-()"}
	fails := []string{"", "-xy;", "-xz", "=xy:", "=xz", "=xxz", "=xxy:-xx", "-xz=xz-xy;", "-x", "=x", "=xx", "-xy", "-", "a"}
	// A run of ASCII members that a character past ASCII goes on from, which the stretch of a negated class must take.
	read := typedScanCase("characters read as bytes", true)
	read.inputs = slices.Concat(read.inputs, []string{"<abcé>", "<abéc>", "<ab\xff>"})
	return map[string]fastTierCase{
		"fails":     {name: "typed fails", src: typedFastFails, inputs: fails, fast: true},
		"empty":     typedScanCase("empty scans", false),
		"bytes":     read,
		"stretches": typedScanCase("stretches of scan loops", true),
		"sites":     {name: "typed sites", src: typedFastSites, inputs: sites, fast: true},
		"values":    {name: "typed values", src: typedFastValues, inputs: values, fast: true},
		"shapes":    {name: "typed shapes", src: typedFastShapes, inputs: shapes, fast: true},
	}
}

// typedFastModes are the settings of the typed parsers whose fast tiers are checked: with the registers of static
// types, with the values of the library, with registers of values without ranges, and the first two with rule-ends and
// the settings of the Operators Rules, which change the bodies and the calls that the tier is printed from. With
// recognize the parsers also have Recognize, whose fast tier shares the package with that of ParseValue.
var typedFastModes = []struct {
	name      string
	opt       map[string]int
	recognize bool
}{
	{name: "lowered", opt: typedLoweringOn},
	{name: "library values, with Recognize", recognize: true},
	{name: "without ranges", opt: map[string]int{typedlower.TypedLowering: 1, "spanless-values": 1}},
	{name: "lowered, rule ends and operators", opt: map[string]int{typedlower.TypedLowering: 1, "rule-ends": 1, "operator-line-state": 1, "returned-operators": 1}},
	{name: "library values, rule ends and operators", opt: map[string]int{"rule-ends": 1, "operator-line-state": 1, "returned-operators": 1}},
}

// TestTypedFastTierParity checks the fast tier of ParseValue against the exact tier (fixtureFastTier): the values
// with their ranges, the errors, the units, the memo and the limits, on the cases of typedFastCases, on JSON, CSV and
// XML, which must have a fast tier, on the grammars of the recognizer's fast tier (codegentest.FastTierCases), and on those of typedLoweringCases
// and of spanlessCases, whose actions read the ranges of nodes or only move them. Those outside the subset say why.
func TestTypedFastTierParity(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	own := typedFastCases()
	cases := []fastTierCase{own["sites"], own["values"], own["shapes"], own["fails"], own["empty"], own["bytes"], own["stretches"]}
	for _, name := range []string{"json", "csv", "xml"} {
		cases = append(cases, corpusFastTierCase(t, name, true))
	}
	xml := &cases[len(cases)-1]
	xml.inputs = append(xml.inputs, xmlPredicateInputs()...)
	for _, c := range typedLoweringCases {
		cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs})
	}
	for _, c := range codegentest.FastTierCases() {
		cases = append(cases, fastTierCase{name: "recognizer: " + c.Name, src: c.Src, inputs: c.Inputs})
	}
	for _, c := range spanlessCases {
		if c.cells != "none" { // a parser that converts the Node tree has no typed table
			cases = append(cases, fastTierCase{name: "spanless: " + c.name, src: c.grammar, inputs: c.inputs})
		}
	}
	for _, m := range typedFastModes {
		t.Run(m.name, func(t *testing.T) {
			e := parseValueEntry(m.opt)
			e.opts.Recognize = m.recognize
			if failed := e.run(t, cases, codegentest.LibCopy()); len(failed) > 0 {
				t.Fatalf("typed fast tier fixture: %v failed", failed)
			}
		})
	}
}

// typedFastMutants are the lowerings whose absence TestTypedFastTierMutants detects, each with the case that
// shows it, of typedFastCases or of codegentest.FastTierCases: those that the typed printer shares with that of the
// recognizer and those that it makes alone. The lowerings of the captures and predicates and of the growth of a
// leader (fastLowerings) are the recognizer's only.
var typedFastMutants = map[string]string{
	"sync": "sites", "readBack": "sites", "units": "sites", "nesting": "sites", "door": "sites",
	"doorPoll": "sites", "doorIndex": "sites", "doorSync": "sites",
	"storeEnd": "sites", "storeBegin": fastTierMutantCases["failBegin"], "silent": "sites", "wideRead": "sites", "fold": "sites",
	"valueEnd":    "values",
	"captureSync": "shapes", "scopeSync": "shapes",
	"poll":      fastTierMutantCases["poll"],
	"failBegin": "fails", "failDepth": fastTierMutantCases["failDepth"],
	"emptyUnit": "empty", "emptyPoll": "empty", "emptyWide": "empty",
	"skipFirst": fastTierMutantCases["skipFirst"], "skipMemo": fastTierMutantCases["skipMemo"],
	"byteMembers": "bytes",
	"inlineUnit":  fastTierMutantCases["inlineUnit"], "inlinePoll": fastTierMutantCases["inlinePoll"], "inlineMemo": fastTierMutantCases["inlineMemo"],
	"stretchPoll": "stretches", "stretchSpan": "stretches", "stretchWide": "stretches",
	"stretchLate": "stretches", "stretchAll": "stretches", "stretchSite": "stretches",
	"stretchEnd": "stretches",
}

// TestTypedFastTierMutants checks that the fixture of TestTypedFastTierParity detects each lowering of
// typedFastMutants left out.
func TestTypedFastTierMutants(t *testing.T) {
	// The lowerings are switched for the whole package while a mutant is printed (TestFastTierMutants).
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	for _, name := range print.TypedFastLowerings() {
		if typedFastMutants[name] == "" {
			t.Errorf("the lowering %s has no case", name)
		}
	}
	own := typedFastCases()
	for _, c := range codegentest.FastTierCases() {
		own[c.Name] = fastTierCase{src: c.Src, inputs: c.Inputs, fast: true}
	}
	var cases []fastTierCase
	for name, of := range typedFastMutants {
		c, ok := own[of]
		if !ok {
			t.Fatalf("the case %q of the mutant %s does not exist", of, name)
		}
		c.name, c.mutant = name, name
		cases = append(cases, c)
	}
	failed := parseValueEntry(typedLoweringOn).run(t, cases, codegentest.LibCopy())
	for _, c := range cases {
		if !slices.Contains(failed, c.name) {
			t.Errorf("ParseValue without the lowering %s passes the parity checks", c.name)
		}
	}
}

// TestFastTierReasons checks that the comment of an entry point without a fast tier names the construct of the
// grammar that is outside the subset, and not an operation of the lowering.
func TestFastTierReasons(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const typed = "type W = node[string]\ntype Out = { A W }\n@start\n"
	const word = "\nrule word W = [a-z]+ #atomic"
	nodes := ""
	for _, c := range spanlessCases {
		if c.cells == "none" { // the parser converts the Node tree
			nodes = c.grammar
		}
	}
	for _, c := range []struct {
		name, src, recognize, parse, value string
		convert                            bool // typed-direct-rules is off
	}{
		{"recovery", typed + "rule main Out = a:word more \";\" $$ => Out{A: $a}\nrule more = (\",\" word) #recover(skip=[^;]*)" + word,
			"#recover in rule more is", "#recover in rule more is", "#recover in rule more is", false},
		{"recovery of an expression that cannot fail", typed + "rule main Out = a:word more \";\" $$ => Out{A: $a}\nrule more = (\",\" word)* #recover(skip=[^;]*)" + word,
			"", "", "rule more: a body with the frame of #recover is", false},
		{"recovery that cannot fail beside a cut", typed + "rule main Out = a:word #cut more \";\" $$ => Out{A: $a}\nrule more = (\",\" word)* #recover(skip=[^;]*)" + word,
			"#cut in rule main", "rule main: a cut is", "#cut in rule main", false},
		{"recovery that only another start rule reaches", strings.Replace(typed, "@start", "@start(default)", 1) + "rule main Out = a:word (\",\" word)? $$ => Out{A: $a}\n@start\nrule other = (\",\" word) #recover(skip=[^;]*) $$" + word,
			"rule main: the mark of the errors that #recover or #missing records is", "", "rule main: the mark of the errors that #recover or #missing records is", false},
		{"a missing token", typed + "rule main Out = a:word semi $$ => Out{A: $a}\nrule semi = \";\" #missing" + word,
			"#missing in rule semi", "", "#missing in rule semi", false},
		{"a missing token in a lookahead", "@start\nrule main = &(\"b\" #missing) \"a\"",
			"#missing in rule main", "rule main: the mark of the errors that #recover or #missing records is", "#missing in rule main", false},
		{"a cut", typed + "rule main Out = a:word #cut \";\" $$ => Out{A: $a}" + word, "#cut in rule main", "rule main: a cut is", "#cut in rule main", false},
		{"a stream", "@start\nrule main = word* #stream $$\nrule word = [a-z]+ \";\"", "", "", "", false},
		{"a line anchor", typed + "rule main Out = (^ \"#\" \"\\n\")* a:word $$ => Out{A: $a}" + word, "rule main: a line anchor is", "rule main: a line anchor is", "", false},
		{"a variable", "var n int\n" + typed + "rule main Out = {n := 1} a:word {n == 1} $$ => Out{A: $a}" + word, "variable in rule main", "rule main: a binding is", "variable in rule main", false},
		{"values that need the nodes", nodes, "", "", "it converts the nodes of the exact tier, as the typed parser cannot build every value of the grammar.", false},
		{"values that need the nodes, without typed-direct-rules", nodes, "", "", "it converts the nodes of the exact tier, as the typed parser cannot build every value of the grammar.", true},
		{"typed-direct-rules off", typed + "rule main Out = a:word $$ => Out{A: $a}" + word, "", "", "it converts the nodes of the exact tier, as the setting typed-direct-rules is off for its rule.", true},
	} {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: "p", Module: "example.com/generated", Lib: common.LibImport, Types: true,
			Recognize: true, Stream: strings.Contains(c.src, "#stream"), KeepComments: true, NoOpt: codegentest.ConvertIf(c.convert), Opt: map[string]int{print.FastTier: 1, "rule-ends": 1}})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		code := string(codegentest.MergeGenerated(files))
		for entry, want := range map[string]string{"Recognize": c.recognize, "Parse": c.parse, "ParseValue": c.value} {
			got := regexp.MustCompile(`// ` + entry + ` has no fast tier: (.*)`).FindStringSubmatch(code)
			if want == "" && got != nil || want != "" && (got == nil || !strings.HasPrefix(got[1], want)) {
				t.Errorf("%s: the reason of %s is %q, not %q", c.name, entry, got, want)
			}
		}
	}
}

// TestTypedFastTierOff checks that a parser without go-fast-tier has no trace of the typed fast tier.
func TestTypedFastTierOff(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest(typedFastValues)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Opt: typedLoweringOn})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"fastTyped", "TStartFast", "fast tier"} {
		if strings.Contains(string(code), s) {
			t.Errorf("the parser without go-fast-tier holds %q", s)
		}
	}
}
