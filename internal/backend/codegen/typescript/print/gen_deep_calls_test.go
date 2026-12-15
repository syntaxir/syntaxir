package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// deepFromText is the text of the library that sets the nesting from which a rule's body runs on the stack of
// generators, and deepAlways the text that makes every body run there.
const (
	deepFromText = "deepAt = deepFrom;"
	deepAlways   = "deepAt = -1;"
)

// deepAlwaysMutation returns a mutation of a generated parser that makes every rule body run on the stack of generators, and
// reports through changed that it changed some parser.
func deepAlwaysMutation(changed *atomic.Bool) func(string) string {
	return func(src string) string {
		out := strings.ReplaceAll(src, deepFromText, deepAlways)
		if out != src {
			changed.Store(true)
		}
		return out
	}
}

// TestDeepCallsParityTS compares the TypeScript parsers whose every rule body runs on the stack of generators of
// Parser.drive (ts-deep-calls, with the nesting from which it runs there set to zero) with the engine, in every mode of
// tsParseModes, on the corpus of the flag parity tests, and in the mode with limit controls also their units. The
// resumable forms are the parser's second printed form, which the default nesting leaves unused in these inputs.
func TestDeepCallsParityTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := append(codegentest.FlagParityCases(), codegentest.EqualUnitsCases()...)
	for _, mode := range tsParseModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			var changed atomic.Bool
			mutate := deepAlwaysMutation(&changed)
			var got []string
			if mode.opts.NoLimitControls {
				got = codegentest.TSParsersMismatches(t, node, cases, mode.opts, mutate)
			} else {
				got = codegentest.TSParsersUnitsMismatches(t, node, cases, mode.opts, mutate)
			}
			if !changed.Load() {
				t.Fatalf("the generated library has no %q to change: the test proves nothing", deepFromText)
			}
			for _, m := range got {
				t.Error(m)
			}
		})
	}
}

// TestDeepCallsParityMissingTS is TestDeepCallsParityTS for the parses that insert missing tokens, which run the
// tables of the insertion program.
func TestDeepCallsParityMissingTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := insertionCases()
	var changed atomic.Bool
	for _, o := range []common.GenOptions{{NoLimitControls: true}, {}} {
		for _, m := range codegentest.TSParsersInsertionMismatches(t, node, cases, o, 2, deepAlwaysMutation(&changed)) {
			t.Error(m)
		}
	}
	if !changed.Load() {
		t.Fatalf("the generated library has no %q to change: the test proves nothing", deepFromText)
	}
}

// deepGrammar nests one rule in itself, with the shapes of the rules that call it: a rule that only calls it, a left
// recursive rule, a rule with captures and a rule whose call is plain.
const deepGrammar = `rule main = items:item* #stream $$
rule item = e:expr ";"
rule expr = "(" e:expr ")" / n:[0-9]+
`

// deepNestingScript parses, in each way the modes below have, the input of each depth in ks, and prints the message of the
// error of each parse, or ok.
func deepNestingScript(open, body, closing string, ks []int, extra string) string {
	var b strings.Builder
	list := make([]string, len(ks))
	for i, k := range ks {
		list[i] = fmt.Sprint(k)
	}
	fmt.Fprintf(&b, "import * as p from \"./parser.ts\";\nconst ks = [%s];\n", strings.Join(list, ", "))
	fmt.Fprintf(&b, "const input = k => %q.repeat(k) + %q + %q.repeat(k);\n", open, body, closing)
	b.WriteString(`const show = e => e === null || e === undefined ? "ok" : String(e.message).slice(0, 90);
for (const k of ks) {
  const s = input(k);
  console.log(k, "parse", show(p.parse(s).error));
  console.log(k, "recognize", typeof p.recognize === "function" ? show(p.recognize(s)) : "-");
` + extra + `}
`)
	return b.String()
}

// deepWant returns the output that the parses of a grammar nested in itself to each depth of ks give: ok up to the
// limit and the error of the limit after it, as every backend reports the depth.
func deepWant(ks []int, limit int, extra []string) string {
	var b strings.Builder
	for _, k := range ks {
		res := "ok"
		if k+1 > limit {
			res = fmt.Sprintf("nesting too deep: more than %d nested recursive rule calls", limit)
		}
		fmt.Fprintf(&b, "%d parse %s\n", k, res)
		fmt.Fprintf(&b, "%d recognize %s\n", k, res)
		for _, e := range extra {
			fmt.Fprintf(&b, "%d %s %s\n", k, e, res)
		}
	}
	return b.String()
}

// TestDeepCallsNestingTS checks that the generated TypeScript parser reaches the same nesting as the Go parsers, the
// default limit of 100,000 nested recursive calls, in each mode that has its own forms of the call, and that the
// parse that goes past it ends with the error of the limit and not of the JavaScript stack.
func TestDeepCallsNestingTS(t *testing.T) {
	t.Parallel()
	const src = "rule main = n $$\nrule n = \"(\" n \")\" / \"a\"\n"
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	ks := []int{3, 400, 50000, 99998, 99999, 100000}
	extra := `  if (p.parseValue) console.log(k, "parseValue", show(p.parseValue(s).error));
`
	trace := `  if (p.createDocument === undefined) console.log(k, "trace", show(p.parseWithOptions(s, { trace: () => {} }).error));
`
	doc := `  if (p.createDocument) { const d = p.createDocument(s).document; console.log(k, "document", show(d.parse().error)); }
`
	for _, mode := range []struct {
		name  string
		opts  common.GenOptions
		extra string
		names []string
	}{
		{"plain", common.GenOptions{Start: "main", Recognize: true, NoLimitControls: true}, "", nil},
		{"types", common.GenOptions{Start: "main", Recognize: true, Types: true}, extra, nil},
		{"limits", common.GenOptions{Start: "main", Recognize: true}, "", nil},
		{"observability", common.GenOptions{Start: "main", Recognize: true, Observability: true}, trace, []string{"trace"}},
		{"document", common.GenOptions{Start: "main", Recognize: true, Document: true}, doc, []string{"document"}},
	} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			out := codegentest.RunTSGrammarScriptWith(t, g, deepNestingScript("(", "a", ")", ks, mode.extra), mode.opts)
			// The grammar nests one recursive call per level, and the start rule is not recursive.
			want := deepWant(ks, 100000, mode.names)
			if mode.name == "types" {
				want = deepWant(ks, 100000, []string{"parseValue"})
			}
			if out != want {
				t.Errorf("nesting results differ:\n got:\n%s\nwant:\n%s", out, want)
			}
		})
	}
}

// TestDeepCallsStreamTS checks the same for the stream: a deep nesting in the middle of a chunked input reaches the limit
// and fails with its error, whatever the chunks are.
func TestDeepCallsStreamTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(deepGrammar)
	if err != nil {
		t.Fatal(err)
	}
	script := `import * as p from "./parser.ts";
for (const k of [3, 400, 50000, 99998, 100001]) {
  for (const chunk of [1, 7, 4096, 1 << 20]) {
    const s = Buffer.from("(".repeat(k) + "7" + ")".repeat(k) + ";");
    const { stream } = p.createStream();
    let res, first = null;
    for (let i = 0; i < s.length; i += chunk) {
      res = stream.feed(s.subarray(i, i + chunk), i + chunk >= s.length);
      if (first === null && res.error) first = res.error;
      if (res.state !== "waiting") break;
    }
    const e = first ?? res.error;
    console.log(k, chunk, res.state, res.elements.length, e ? String(e.message).slice(0, 90) : "ok");
  }
}
`
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle)
	var want strings.Builder
	for _, k := range []int{3, 400, 50000, 99998, 100001} {
		for _, chunk := range []int{1, 7, 4096, 1 << 20} {
			if k+1 > 100000 {
				fmt.Fprintf(&want, "%d %d failed 0 nesting too deep: more than 100000 nested recursive rule calls\n", k, chunk)
			} else {
				fmt.Fprintf(&want, "%d %d done 1 ok\n", k, chunk)
			}
		}
	}
	if out != want.String() {
		t.Errorf("stream results differ:\n got:\n%s\nwant:\n%s", out, want.String())
	}
}

// TestDeepCallsSettingTS pins the setting ts-deep-calls: with it off the printed parser has no resumable form of its rules, and the
// library has no switch to it (deepBody, drive); with it on both are there. The library's own resumable methods are not
// the setting's: the parsers of Documents and observed parses keep them, as a stream does.
func TestDeepCallsSettingTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = n $$\nrule n = \"(\" n \")\" / \"a\"\n")
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-deep-calls"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{".gen = ", "function*", "this.deepBody(", "this.enter("} {
		if !strings.Contains(string(on), text) {
			t.Errorf("with the setting on the parser has no %q", text)
		}
	}
	for _, text := range []string{".gen = ", "this.deepBody(", "DeepGens", "drive("} {
		if strings.Contains(string(off), text) {
			t.Errorf("with the setting off the parser has %q", text)
		}
	}
}

// TestDeepCallsDocumentEditTS checks that a Document reuses the nodes of a tree as deep as the default limit allows:
// moving the nodes of a reused result by an edit before them walks the tree without the host stack, and the edited
// document parses to the tree that a parse from scratch of the edited text makes.
func TestDeepCallsDocumentEditTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = l $$\nrule l = n \",\" l / n\nrule n = [0-9]+\n")
	if err != nil {
		t.Fatal(err)
	}
	script := `import * as p from "./parser.ts";
const show = e => e === null || e === undefined ? "ok" : String(e.message).slice(0, 90);
for (const k of [400, 20000, 49000]) {
  const s = Array(k).fill("1").join(",");
  const { document } = p.createDocument(s);
  const first = document.parse();
  console.log(k, "first", show(first.error));
  let text = s;
  for (const [a, b, ins] of [[0, 0, "9,"], [0, 1, "22"], [text.length - 1, text.length, "3"]]) {
    text = text.slice(0, a) + ins + text.slice(b);
    document.edit(a, b, ins);
    const r = document.parse();
    const fresh = p.parse(text);
    console.log(k, a, show(r.error), String(r.node) === String(fresh.node) ? "same" : "DIFFERENT");
  }
}
`
	out := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Document: true, NoLimitControls: true})
	var want strings.Builder
	for _, k := range []int{400, 20000, 49000} {
		fmt.Fprintf(&want, "%d first ok\n", k)
		for _, a := range []int{0, 0, 2*k - 2} {
			fmt.Fprintf(&want, "%d %d ok same\n", k, a)
		}
	}
	if out != want.String() {
		t.Errorf("document edit results differ:\n got:\n%s\nwant:\n%s", out, want.String())
	}
}

// TestDeepCallsCyclesTS checks the rules that stay on the host stack: a long chain of rules off every cycle above and
// between two cycles of recursive rules adds a bounded nesting, and the nesting of the two cycles, each on its own heap
// stack, reaches the limit of 100,000 calls of both together.
func TestDeepCallsCyclesTS(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	const chain = 300
	src.WriteString("rule main = c0 $$\n")
	for i := 0; i < chain; i++ {
		fmt.Fprintf(&src, "rule c%d = c%d\n", i, i+1)
	}
	fmt.Fprintf(&src, "rule c%d = a\nrule a = \"(\" a \")\" / \"x\" / m\n", chain)
	for i := 0; i < chain; i++ {
		fmt.Fprintf(&src, "rule m%d = m%d\n", i, i+1)
	}
	fmt.Fprintf(&src, "rule m%d = b\nrule m = m0\nrule b = \"[\" b \"]\" / \"y\"\n", chain)
	g, err := parseTest(src.String())
	if err != nil {
		t.Fatal(err)
	}
	script := `import * as p from "./parser.ts";
const show = e => e === null || e === undefined ? "ok" : String(e.message).slice(0, 90);
for (const [k, j] of [[3, 3], [400, 400], [50000, 49000], [60000, 39000], [50000, 50001]]) {
  const s = "(".repeat(k) + "[".repeat(j) + "y" + "]".repeat(j) + ")".repeat(k);
  console.log(k, j, show(p.parse(s).error));
}
`
	for _, opts := range []common.GenOptions{{Start: "main", NoLimitControls: true}, {Start: "main", Document: true}, {Start: "main", Observability: true}} {
		out := codegentest.RunTSGrammarScriptWith(t, g, script, opts)
		var want strings.Builder
		for _, kj := range [][2]int{{3, 3}, {400, 400}, {50000, 49000}, {60000, 39000}, {50000, 50001}} {
			res := "ok"
			if kj[0]+kj[1]+2 > 100000 {
				res = "nesting too deep: more than 100000 nested recursive rule calls"
			}
			fmt.Fprintf(&want, "%d %d %s\n", kj[0], kj[1], res)
		}
		if out != want.String() {
			t.Errorf("%+v: nesting results differ:\n got:\n%s\nwant:\n%s", opts, out, want.String())
		}
	}
}

// TestDeepCallsEveryCycleRuleHasAFormTS checks, on the grammars of testdata/grammars with the options that have their own
// tables, that every rule on a cycle of the call graph that a table runs has a resumable form: the printer fails the
// generation of a parser in which a cycle could nest on the host stack (Generator.genRules).
func TestDeepCallsEveryCycleRuleHasAFormTS(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	withForms := 0
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".sxir")
		if !codegentest.Long() && len(codegentest.RepresentativeNames([]string{name})) == 0 {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		g, err := parseTest(string(src))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		for _, opts := range []common.GenOptions{{}, {Recognize: true, NoLimitControls: true}, {Types: true}, {Document: true}, {Observability: true}} {
			code, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil {
				t.Errorf("%s %+v: %v", name, opts, err)
				continue
			}
			// A grammar without a cycle of rule calls has no resumable form; the generation error of a cyclic rule
			// without one is what this test guards.
			if strings.Contains(string(code), ".gen = ") || strings.Contains(string(code), "DeepGens") {
				withForms++
			}
		}
	}
	if withForms == 0 {
		t.Error("no grammar of the corpus printed a resumable form: the test checks nothing")
	}
}

// TestDeepCallsDriverMutantsTS checks that each part of the driver (Parser.drive) and of the switch to it is needed: a
// library without the hand-over of a result to the body that asked for it, without the delivery of an exception to
// that body, or without the switch past deepFrom gives a different output on deep nestings, and the unchanged library
// the expected one. A mutation that applies nowhere fails the test, as it would prove nothing.
func TestDeepCallsDriverMutantsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = n $$\nrule n = \"(\" n \")\" / \"a\"\n")
	if err != nil {
		t.Fatal(err)
	}
	ks := []int{3, 5000, 50000, 100001}
	// The size of the tree shows the result that a body hands to the one that asked for it.
	script := deepNestingScript("(", "a", ")", ks, "  { const r = p.parse(s); console.log(k, \"size\", r.node === null || r.node === undefined ? \"none\" : String(r.node).length); }\n")
	opts := common.GenOptions{Start: "main", Recognize: true, NoLimitControls: true}
	want := deepWant(ks, 100000, nil)
	run := func(mutate func(string) string) string {
		return codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil || mutate == nil {
				return code, err
			}
			return []byte(mutate(string(code))), nil
		})
	}
	base := run(nil)
	var kept []string
	for _, line := range strings.Split(base, "\n") {
		if !strings.Contains(line, " size ") {
			kept = append(kept, line)
		}
	}
	if got := strings.Join(kept, "\n"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	for _, m := range []struct{ name, old, new string }{
		{"no hand-over of the result", "this.ret = step.value;", ""},
		{"no delivery of the exception", "thrown = true;\n        error = e;", "thrown = false;\n        error = undefined;"},
		{"no switch to the heap stack", deepFromText, "deepAt = Infinity;"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			got := run(func(src string) string {
				if strings.Count(src, m.old) != 1 {
					t.Fatalf("the library has %d copies of %q, want 1", strings.Count(src, m.old), m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			})
			if got == base {
				t.Errorf("the library with %s gives the output of the unchanged one", m.name)
			}
		})
	}
}

// deepOperatorsGrammar has the recursion of an Operators Rule that does not pass through a call of a rule: the operand
// of a prefix operator, the right operand of a right-associative infix operator, and a postfix operator's loop.
const deepOperatorsGrammar = `@start
rule main = e:expr $$
rule expr = #operators {
    operand [0-9]+
    operand "(" e:expr ")" => $e
    level post { postfix "!" => $lhs }
    level add { infix left "+" => $lhs }
    level pre { prefix "-" => $rhs }
    level pw { infix right "^" => $lhs }
}
`

// TestDeepCallsOperatorsTS checks that the recursion of the Operators Rule loop, which runs through library methods and
// not through rule calls, reaches the nesting limit in each mode: an input far inside the limit parses, and one far past
// it ends with the error of the limit, not the one of the JavaScript stack.
func TestDeepCallsOperatorsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(deepOperatorsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	ks := []int{3, 20000, 90000, 150000}
	shapes := []struct{ name, open, body, closing string }{
		{"prefix", "-", "1", ""},
		{"right", "1^", "1", ""},
		{"postfix", "", "1", "!"},
		{"parenthesized prefix", "(-", "1", ")"},
	}
	doc := `  if (p.createDocument) { const d = p.createDocument(s).document; console.log(k, "document", show(d.parse().error)); }
`
	trace := `  if (p.createDocument === undefined) console.log(k, "trace", show(p.parseWithOptions(s, { trace: () => {} }).error));
`
	for _, mode := range []struct {
		name  string
		opts  common.GenOptions
		extra string
		names []string
	}{
		{"plain", common.GenOptions{Start: "main", NoLimitControls: true}, "", nil},
		{"limits", common.GenOptions{Start: "main"}, "", nil},
		{"observability", common.GenOptions{Start: "main", Observability: true}, trace, []string{"trace"}},
		{"document", common.GenOptions{Start: "main", Document: true}, doc, []string{"document"}},
	} {
		for _, sh := range shapes {
			t.Run(mode.name+"/"+sh.name, func(t *testing.T) {
				t.Parallel()
				script := deepNestingScript(sh.open, sh.body, sh.closing, ks, mode.extra)
				out := codegentest.RunTSGrammarScriptWith(t, g, script, mode.opts)
				// The deep inputs of the shapes with a postfix operator or parentheses count differently from
				// the recursion of the loop, so the deep ones are told by their error and the shallow ones by ok.
				for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
					if strings.Contains(line, " recognize -") {
						continue
					}
					f := strings.SplitN(line, " ", 3)
					k, _ := strconv.Atoi(f[0])
					switch {
					case strings.Contains(line, "JavaScript stack") || strings.Contains(line, "Maximum call stack") || strings.Contains(line, "stack"):
						t.Errorf("%s: the host stack overflowed: %s", sh.name, line)
					case k <= 20000 && !strings.HasSuffix(line, " ok"):
						t.Errorf("%s: %s, want ok", sh.name, line)
					case k >= 150000 && sh.name != "postfix" && !strings.Contains(line, "nesting too deep"):
						t.Errorf("%s: %s, want the error of the nesting limit", sh.name, line)
					}
				}
			})
		}
	}
}

// TestDeepCallsPrinterMutantsTS checks that a printer that calls the rules of a cycle in place (callsResumable always
// false) is caught: the parse at the deepest nesting overflows the host stack instead of ending with the error of the
// limit. The test runs in its own sequence, since the break is a package variable that the other tests of the package must
// not see.
func TestDeepCallsPrinterMutantsTS(t *testing.T) {
	// The extra rule gives the grammar a source of its own, so that no cached parser of another test is the mutant.
	g, err := parseTest("rule main = n $$\nrule n = \"(\" n \")\" / \"a\"\nrule mutantOnly = \"z\"\n")
	if err != nil {
		t.Fatal(err)
	}
	ks := []int{3, 50000, 100001}
	script := deepNestingScript("(", "a", ")", ks, "")
	opts := common.GenOptions{Start: "main", NoLimitControls: true}
	want := deepWant(ks, 100000, nil)
	// The break reaches the stream's calls too, so only a parse that runs the plain functions is observed.
	restore := print.BreakCallsResumable()
	got := codegentest.RunTSGrammarScriptWith(t, g, script, opts)
	restore()
	if got == want {
		t.Error("a printer that calls every rule in place gives the output of the unchanged one")
	}
}

// TestDeepCallsAnalysisMutantTS checks that an analysis that drops the seeds of the cycles, with the check of the cycles
// off as well, is caught by the runtime: the printed parser then calls its recursive rules in place and overflows the host
// stack at the deepest nesting, where the unchanged parser ends with the error of the limit.
func TestDeepCallsAnalysisMutantTS(t *testing.T) {
	g, err := parseTest("rule main = n $$\nrule n = \"(\" n \")\" / \"a\"\nrule seedMutantOnly = \"z\"\n")
	if err != nil {
		t.Fatal(err)
	}
	ks := []int{3, 50000, 100001}
	script := deepNestingScript("(", "a", ")", ks, "")
	opts := common.GenOptions{Start: "main", NoLimitControls: true}
	restore := flowplan.BreakResumable(func(seed []bool) {
		for i := range seed {
			seed[i] = false
		}
	}, true)
	got := codegentest.RunTSGrammarScriptWith(t, g, script, opts)
	restore()
	if got == deepWant(ks, 100000, nil) {
		t.Error("an analysis that marks nothing gives the output of the unchanged one")
	}
}
