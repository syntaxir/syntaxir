package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// brokenInputs returns the input in cut short at each offset, and with a byte that is no character and with one that
// most grammars do not expect in the place of each byte.
func brokenInputs(in string) []string {
	var out []string
	for i := range len(in) {
		out = append(out, in[:i], in[:i]+"\xff"+in[i+1:], in[:i]+"\x01"+in[i+1:])
	}
	return out
}

// fastNodesCases are the grammars that TestFastNodes compares the tiers of Parse on.
func fastNodesCases(t *testing.T) []fastTierCase {
	small := map[string][]string{
		"json": {`{"a": [1, -2.5e3, "x\n\u00e9"], "é日本": null}`, `[[], {}, [true, false]]`, `"` + strings.Repeat("a日", 40) + `"`, "[" + strings.Repeat("[", 30) + strings.Repeat("]", 30) + "]"},
		"csv":  {"a,b\n", "\"x\"\"y\",é日本\r\n1,2\n", "\ufeffa\rb,,\n\n", strings.Repeat("abcdefgh", 9) + ",\"" + strings.Repeat("日本\"\"", 20) + "\"\nx"},
		"xml":  {`<a b="c">x<d/>&amp;é</a>`},
	}
	// Inputs of many slab chunks and checks of the counter, each also cut short at its end.
	large := map[string]string{
		"json": `[{"k": 0}` + strings.Repeat(`, {"key é": [1, -2.5e3, true, null], "t": "a\\n日本"}`, 300) + "]",
		"csv":  strings.Repeat("a,\"b \"\"é\"\"\",,12345678901234567890,日本\r\n", 300),
		"xml":  "<r>" + strings.Repeat(`<a b="c é" d='e'>x &amp; 日本<d/><!-- c --></a>`, 300) + "</r>",
	}
	cases := []fastTierCase{fastNodesCaptures("captures"), fastNodesSites("sites"), {name: "sites with a literal U+FFFD", src: fastTierGrammar}}
	cases = append(cases, fastNodesNested()...)
	cases = append(cases, fastNodesRuns("runs"), fastNodesActions("actions"), fastNodesFailed("failed calls"))
	for _, c := range codegentest.FastTierCases() {
		cases = append(cases, fastTierCase{name: c.Name, src: c.Src, inputs: c.Inputs})
	}
	for _, name := range []string{"json", "csv", "xml"} {
		c := corpusFastTierCase(t, name, true)
		for _, in := range small[name] {
			c.inputs = slices.Concat(c.inputs, []string{in}, brokenInputs(in))
		}
		in := large[name]
		c.inputs = append(c.inputs, in, in[:len(in)-1], in+"\"")
		cases = append(cases, c)
	}
	// Each case that Parse has a fast tier for, also as a parser without limit controls.
	for _, c := range cases[:len(cases):len(cases)] {
		if c.fast {
			c.name, c.noLimits = c.name+" without limit controls", true
			cases = append(cases, c)
		}
	}
	return cases
}

// fastNodesCaptures returns the case name of a grammar whose captures are set in alternatives that fail and in the
// iterations of a repetition, with actions that show them, and with an action that fails for one length of its match.
func fastNodesCaptures(name string) fastTierCase {
	return fastTierCase{name: name, fast: true, src: `@start
rule main = items:item* tail:tail? $$ => list($items, $tail)
rule item = (a:word "=" b:word ";" / c:word (":" d:word)? ";") => list($a, $b, $c, $d)
rule tail = "[" ps:(k:word ("=" v:word)? ",")* "]" n:size => list(map($ps, (p) => list(p.$k, p.$v)), $n)
rule size int = t:([!é]*) #atomic => 6 / (2 - len($t))
rule word = [a-zé日]+
`, inputs: []string{"", "a=b;", "a=b:c;", "a;", "a:b;é=日;日:é;b;", "éé;a=é;", "[a=b,c,]", "a;[é=日,é,日=a,a,]!", "[]!é", "[]!!", "é;[é,]é!", "é;[é,]!!!", "a=\xff;", "a=b", "[a=b,c"}}
}

// fastNodesSites returns the case name of fastTierGrammar with another literal in the place of U+FFFD, which the fast
// tier of Parse leaves to the exact tier.
func fastNodesSites(name string) fastTierCase {
	src := strings.Replace(fastTierGrammar, `"\uFFFD"`, `"ü"`, 1)
	return fastTierCase{name: name, src: src, inputs: append(fastTierInputs(), "ü;", "ü", "\xc3;", "üx"), fast: true}
}

// fastNodesRuns returns the case name of a grammar of scan loops and of run sites that begin with a literal, whose walks
// are empty, short, long enough to make the site hot, and empty at a hot site.
func fastNodesRuns(name string) fastTierCase {
	in := []string{"", "!", "?", ".", "a!", "aé?", "aéa!", "é", "0", "0é日1;", "é1;0", "01"}
	for _, n := range []int{1, 14, 15, 16, 17, 33, 70} {
		walk, digits := strings.Repeat("aé", n), strings.Repeat("0", n)
		in = append(in, walk+"!", walk+"?"+walk+"?"+walk+".?!.", walk+"."+walk+".!", walk, digits+";", digits+"é"+digits+";", digits+";"+digits+"!", "é"+digits, digits)
	}
	return fastTierCase{name: name, fast: true, src: `@start
rule main = (w "!" / w "?" / w "." / w w "," / w w ":" / d ";" / d "!" / d "?" / d "." / d ",")* $$
rule w = ("a" "é")* #atomic
rule d = [0-9é日]+ #atomic
`, inputs: append(in, strings.Repeat("0", 5000)+";", strings.Repeat("aé", 40)+"0;")}
}

// fastNodesActions returns the case name of a grammar of actions that make lists and structs of captures: of plain values
// and lists, of scalars, whose boxes the action makes anew, of lists of boxes, of captures that are not set, and of
// values of either kind. The literals of a struct name its fields in different orders, and one leaves out a field. A
// rule returns a list as it is, which its caller converts to a node type while the memo holds it.
func fastNodesActions(name string) fastTierCase {
	return fastTierCase{name: name, fast: true, src: `@start
rule main = v:(flat / opt / nums / boxes / mixed / either / pass / shared / marked "!" / marked "?" / signs ":" / less)* $$ => $v
type Row = { Items []_ }
type Pair = { A _; B _; L _ }
type Marks = node[[]node[string]]
rule flat = "f" a:word rest:("," f:word)* "." => Row{Items: concat(list($a), map($rest, (r) => r.$f))}
rule opt = "o" a:word? rest:("," f:word)* b:signs? "." => concat(map($rest, (r) => r.$f), list($a), $b, list($a))
rule nums = " n" a:num rest:("," f:num)* " ." => concat(list($a), map($rest, (r) => r.$f))
rule boxes = "b" a:word? ns:item* b:signs? "." => Pair{B: $a, A: $ns, L: concat($ns, list($a), $b)}
rule mixed = "m" a:num b:word? rest:("," f:num)* "." => Pair{A: $a, B: $b, L: concat(list($b), map($rest, (r) => r.$f))}
rule either = "y" a:dyn "." => list($a, $a)
rule dyn _ = v:(num / word) => $v
rule pass = "p" t:("é" / "b" word) => $t
rule shared = "s" r:flat t:pass "." => Pair{A: $r, B: $t, L: list($r, $t)}
rule marked Marks = signs
rule signs = "=" s:(sign)* => $s
rule sign = "+" / "-"
rule less = "l" a:word b:signs? "." => Pair{L: $b, A: $a}
rule item int = ";" t:[0-9]+ => len($t)
rule num int = t:[0-9]+ => len($t)
rule word = [a-zé日]+
`, inputs: []string{"", "fa.", "fé,日,a.", "o.", "oé.", "o,a,é=+-.", "o=.", " n1 .", " n12,3,456 .", "b.", "bé.", "bé;1;22;333.", "b;1;22=+-.",
		"m1.", "m1é,2,33.", "ya.", "y12.", "pé", "pba", "sfé,a.pé.", "sfa.pbé.", "=!", "=+-!", "=+-?=+:", "=+-:", "fa.m1é,2.oé,a=-. n1,2 .=+:pé",
		"f" + strings.Repeat("aé,", 700) + "a.", "fa", "fa,.", "la.", "lé=+-.", "l.", "x"}}
}

// fastNodesFailed returns the case name of a grammar whose memoized rule m fails where the rule p, which is not memoized,
// fails after it advanced, so that the position after a failed call is past its start. The last alternatives begin
// where m began and accept the input, so the fast tier completes the parse and its memo is the one that is compared.
func fastNodesFailed(name string) fastTierCase {
	return fastTierCase{name: name, fast: true, src: `@start
rule main = (m "1" / m "2" / m "3" / n / p "c")* $$
rule m = "é"? p
rule n = "é"? "a" [a-z]*
rule p = "a" "b"
`, inputs: []string{"", "éax", "ax", "éab1", "ab2éab3", "éab4", "éaxéab2éay", "abc", "é"}}
}

// fastNodesNested returns the grammars whose captures lie in a captured choice or optional operand, which an action of
// the rule or a caller reads through the node of the capture.
func fastNodesNested() []fastTierCase {
	return []fastTierCase{
		{name: "captures in a captured choice", fast: true, src: `@start
rule main = v:(x:"a" "z" / x:"é" "z") $$ => list($v, $v.$x)
`, inputs: []string{"az", "éz", "", "bz", "a", "éza"}},
		{name: "captures in a captured optional", fast: true, src: `@start
rule main = v:((x:"é" y:"b"?)? "c") $$ => list($v, $v.$x, $v.$y)
`, inputs: []string{"éc", "ébc", "c", "éb", ""}},
		{name: "captures in captured operands of a repetition", fast: true, src: `@start
rule main = rs:(v:(x:"a" y:"é"? / x:"b" "c") w:((z:"!" "?")? ".") ";")* $$ => map($rs, (r) => list(r.$v.$x, r.$w.$z))
`, inputs: []string{"a.;", "aé.;bc!?.;", "bc.;a!?.;aé!?.;", "aé!?.;a.;x", "", "aé", ";", "a!.;"}},
		{name: "captures that only the caller reads", fast: true, src: `@start
rule main = r:inner ":" s:plain $$ => list($r.$x, $s.$x)
rule inner = v:(x:"a" "z" / x:"é" "z") "!"? => $v
rule plain = x:"b" "c" / x:"c" "b"
`, inputs: []string{"az:bc", "éz!:cb", "éz:bc", "az!", ":bc", "az:"}},
	}
}

// TestFastNodesMutants checks that the comparison of TestFastNodes detects each lowering of the fast tier of Parse left
// out (print.FastNodeLowerings): the parser of one of the grammars, printed without it, fails the checks.
func TestFastNodesMutants(t *testing.T) {
	// The lowerings are switched for the whole package while a mutant is printed, so the parsers are
	// generated before t.Parallel, while no other test runs. Their build and run are in parallel with
	// the other tests.
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	var cases []fastTierCase
	for _, name := range print.FastNodeLowerings() {
		sites, captures := fastNodesSites(name), fastNodesCaptures(name)
		runs, actions := fastNodesRuns(name), fastNodesActions(name)
		sites.mutant, captures.mutant, runs.mutant, actions.mutant = name, name, name, name
		cases = append(cases, sites, captures, runs, actions)
	}
	dir := writeFastNodes(t, cases)
	t.Parallel()
	failed := testFastNodes(t, dir, cases)
	for _, name := range print.FastNodeLowerings() {
		if !slices.Contains(failed, name) {
			t.Errorf("the parser without the lowering %s passes the checks", name)
		}
	}
}

// TestFastNodes checks the fast tier of Parse (go-fast-tier, design record 092) against the exact tier
// (fixtureFastNodes) on corpus grammars, with inputs that fail at each of their offsets and inputs that are no UTF-8.
func TestFastNodes(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	if failed := runFastNodes(t, fastNodesCases(t)); len(failed) > 0 {
		t.Fatalf("fast tier of Parse: %v failed", failed)
	}
}

// fastNodesEntry finds the start rule and the function of the fast tier in the code of Parse.
var fastNodesEntry = regexp.MustCompile(`StartFast\(rules\[(\d+)\], input, o\); ok \{\n\t*if n, err, done := (?:rt\.)?FinishFastNode\(p, (fastN\d+)\)`)

// fastNodesFunc matches a function of the fast tier of Parse, fastNodesFrames what reads or writes a capture frame, and
// fastNodesFuncs a function literal, with the call of the predicate that it is the expression of.
var (
	fastNodesFunc   = regexp.MustCompile(`(?ms)^func fastN(?:Body)?\d+\(.*?^}`)
	fastNodesFrames = regexp.MustCompile(`\bp\.Frame\b|CaptureFrame|SetCapture|\.Vals\b|\.Trail\b|\bc\.Cap\(|NewFrame`)
	fastNodesFuncs  = regexp.MustCompile(`(p\.Predicate\()?\bfunc\(`)
)

// checkFastNodesText checks that the captures of the fast tier in code are locals of its functions, which use no
// capture frame, that no function literal but the expression of a predicate is in them, and that they make the memo
// effects of skipped calls without the exact tier's SkipCall and SkipCalls, which store the placeholder of an
// expectation.
func checkFastNodesText(t *testing.T, name, code string) {
	t.Helper()
	fns := fastNodesFunc.FindAllString(code, -1)
	if len(fns) == 0 {
		t.Errorf("%s: no function of the fast tier found", name)
	}
	for _, fn := range fns {
		head, _, _ := strings.Cut(fn, "\n")
		if strings.Contains(fn, "p.SkipCall") {
			t.Errorf("%s: %s makes a skipped call as the exact tier does", name, head)
		}
		if use := fastNodesFrames.FindString(fn); use != "" {
			t.Errorf("%s: %s uses a capture frame: %s", name, head, use)
		}
		for _, m := range fastNodesFuncs.FindAllStringSubmatch(fn[len(head):], -1) {
			if m[1] == "" {
				t.Errorf("%s: %s holds a function literal that is no predicate", name, head)
			}
		}
	}
}

// runFastNodes generates a parser with a fast tier of Parse for each case and runs fixtureFastNodes on its inputs. It
// returns the names of the cases whose checks failed, and fails the test if a parser does not build.
func runFastNodes(t *testing.T, cases []fastTierCase) []string {
	t.Helper()
	return testFastNodes(t, writeFastNodes(t, cases), cases)
}

// writeFastNodes writes the module of runFastNodes to a temporary directory and returns it.
func writeFastNodes(t *testing.T, cases []fastTierCase) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, source string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		start := ""
		if !strings.Contains(c.src, "@start") {
			start = "main"
		}
		pkg := fmt.Sprintf("nodecase%d", i)
		restore := func() {}
		if c.mutant != "" {
			restore = print.SetFastNodeLowering(c.mutant, false)
		}
		files, err := codegentest.GenerateRaw(t, g, common.GenOptions{Package: pkg, Start: start, Lib: common.LibImport, KeepComments: true, NoLimitControls: c.noLimits, Opt: map[string]int{print.FastTier: 1, flowplan.PassRuleEnds: 1}})
		restore()
		if err != nil {
			t.Fatal(err)
		}
		code := codegentest.MergeGenerated(files)
		m := fastNodesEntry.FindSubmatch(code)
		switch {
		case m == nil && c.fast:
			t.Fatalf("%s: Parse has no fast tier: %s", c.name, regexp.MustCompile(`Parse has no fast tier: .*`).Find(code))
		case m == nil && !strings.Contains(string(code), "Parse has no fast tier: "):
			t.Fatalf("%s: Parse has no fast tier and does not say why", c.name)
		case m == nil:
			continue
		}
		if c.mutant == "" {
			checkFastNodesText(t, c.name, string(code))
		}
		var inputs strings.Builder
		for _, in := range c.inputs {
			fmt.Fprintf(&inputs, "\t%q,\n", in)
		}
		write(pkg+"/parser.go", string(code))
		// A mutant is found by its first difference. A parse after it could go on without an end, since one of the
		// parses of an input has no limit.
		most := "20"
		if c.mutant != "" {
			most = "1"
		}
		write(pkg+"/fast_test.go", strings.NewReplacer("MOST", most, "CONTROLS", fmt.Sprint(!c.noLimits), "PKG", pkg, "START", string(m[1]), "RUN", string(m[2]), "INPUTS", inputs.String()).Replace(fixtureFastNodes))
	}
	write("go.mod", codegentest.GoMod("fixture"))
	return dir
}

// testFastNodes runs the module that writeFastNodes wrote for cases to dir, and returns what
// runFastNodes does.
func testFastNodes(t *testing.T, dir string, cases []fastTierCase) []string {
	t.Helper()
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "[build failed]") || strings.Contains(string(out), "[setup failed]") {
		t.Fatalf("the fixture does not build: %v\n%s", err, out)
	}
	var failed []string
	for i, c := range cases {
		if regexp.MustCompile(`(?m)^FAIL\tfixture/nodecase` + fmt.Sprint(i) + `\t`).Match(out) {
			failed = append(failed, c.name)
		}
	}
	if err != nil && len(failed) == 0 {
		t.Fatalf("the fixture: %v\n%s", err, out)
	}
	if len(failed) > 0 && cases[0].mutant == "" {
		t.Logf("%s", out)
	}
	return failed
}

// fixtureFastNodes checks Parse, which runs the fast tier first, against ParseRule, which runs the exact tier, on
// each input in both position units:
//   - both return the same error, count the same units, return equal nodes with the same ranges and leave the same memo
//     (SetMemoReport), less the diagnostics of the entries (memo);
//   - the fast tier itself completes every input that the exact tier accepts and whose bytes are valid UTF-8, and
//     none that has a syntax error or whose action fails;
//   - under each Compute limit up to the units of the input (the units and one less past 4096 units), and under the
//     Depth limit of its deepest nesting and one less, both return the same error or equal nodes.
//
// A parser without limit controls (CONTROLS) takes no compute limit, no compute report and no memo report, so the
// checks of the units, the memo and the compute limits are left out for it.
//
// It stops at the difference number MOST.
const fixtureFastNodes = `package PKG

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

var inputs = []string{
INPUTS}

// dump writes the node n with the ranges, names and texts of all it holds.
func dump(b *strings.Builder, n sxirvalue.Node) {
	if !n.IsValid() {
		b.WriteString("nil")
		return
	}
	fmt.Fprintf(b, "%s/%s/%v/%t[%d:%d]", n.Type(), n.Rule(), n.Kind(), n.IsTerminal(), n.Start(), n.End())
	if n.IsTerminal() {
		fmt.Fprintf(b, "%q", n.Text())
	}
	if n.Len() == 0 {
		fmt.Fprintf(b, "=%v", n.Value())
	}
	for _, x := range n.Elems() {
		b.WriteString("(")
		dump(b, x)
		b.WriteString(")")
	}
	for name, x := range n.Fields() {
		b.WriteString("{" + name + ":")
		dump(b, x)
		b.WriteString("}")
	}
}

func outcome(n sxirvalue.Node, err error) string {
	var b strings.Builder
	dump(&b, n)
	return fmt.Sprint(b.String(), " error ", err)
}

func short(s string) string {
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}

// diagnostics are the farthest failure and the expectations of a memo entry, which the fast tier does not record.
var diagnostics = regexp.MustCompile(" far \\d+ expected \\[[^\\]]*\\]")

// memo returns a memo report without the diagnostics of its entries.
func memo(report string) string { return diagnostics.ReplaceAllString(report, "") }

func TestFastNodes(t *testing.T) {
	completed, differences := 0, 0
	for _, in := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			u := sxirruntime.WithUnit(unit)
			// compare compares the tiers under the options opts and returns the units and the error.
			compare := func(name string, opts ...sxirruntime.ParseOption) (uint64, error) {
				var fu, eu uint64
				var fm, em string
				fo, eo := append(opts[:len(opts):len(opts)], u), append(opts[:len(opts):len(opts)], u)
				if CONTROLS {
					fo, eo = append(fo, sxirruntime.WithComputeReport(&fu)), append(eo, sxirruntime.WithComputeReport(&eu))
				}
				libgo.SetMemoReport(&fm)
				fn, ferr := Parse(in, fo...)
				libgo.SetMemoReport(&em)
				en, eerr := ParseRule("", in, eo...)
				libgo.SetMemoReport(nil)
				if len(opts) == 0 && memo(fm) != memo(em) {
					t.Errorf("%q %v: the memo of the fast tier\n%s\nthe memo of the exact tier\n%s", short(in), unit, short(memo(fm)), short(memo(em)))
					if differences++; differences == MOST {
						t.FailNow()
					}
				}
				if f, e := outcome(fn, ferr), outcome(en, eerr); f != e || fu != eu || !sxirvalue.Equal(fn, en) {
					t.Errorf("%q %v%s:\nfast  %d units %s\nexact %d units %s", short(in), unit, name, fu, short(f), eu, short(e))
					if differences++; differences == MOST {
						t.FailNow()
					}
				}
				return eu, eerr
			}
			units, err := compare("")
			compare(", no limit", sxirruntime.WithLimits(sxirruntime.Limits{Compute: sxirruntime.Unlimited}))
			done := false
			o, refused := libgo.ResolveOptions(sxirGrammar, []sxirruntime.ParseOption{u})
			if refused != nil {
				t.Fatal(refused)
			}
			if p, ok := libgo.StartFast(rules[START], in, o); ok {
				_, _, done = libgo.FinishFastNode(p, RUN)
			}
			if want := err == nil; done != want && (utf8.ValidString(in) || done) {
				t.Errorf("%q %v: the fast tier completed the parse: %t, and the exact tier returned %v", short(in), unit, done, err)
			}
			if done {
				completed++
			}
			first := uint64(1)
			if units > 4096 {
				first = units - 1
			}
			for l := first; CONTROLS && l <= units; l++ {
				compare(fmt.Sprintf(", compute limit %d of %d", l, units), sxirruntime.WithLimits(sxirruntime.Limits{Compute: l}))
			}
			if err != nil {
				continue
			}
			peak := uint64(1)
			for {
				if _, err := ParseRule("", in, u, sxirruntime.WithLimits(sxirruntime.Limits{Depth: peak})); err == nil {
					break
				}
				peak++
			}
			for depth := max(peak-1, 1); depth <= peak; depth++ {
				compare(fmt.Sprintf(", depth limit %d of %d", depth, peak), sxirruntime.WithLimits(sxirruntime.Limits{Depth: depth}))
			}
		}
	}
	if completed == 0 {
		t.Fatal("the fast tier completed no input: its checks are void")
	}
}
`
