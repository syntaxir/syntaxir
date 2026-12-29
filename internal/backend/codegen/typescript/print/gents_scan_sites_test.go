package print_test

import (
	"math"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestScanSitesTSMatchEngine checks that generated TypeScript parsers, whose repetitions of one
// character record and reuse their walks at scan sites, give the engine's results on the scan-site
// grammars.
func TestScanSitesTSMatchEngine(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	codegentest.TSParsersCorpus(t, node, codegentest.ScanSiteCases(40), common.GenOptions{})
}

// TestScanSitesTSLinear checks that grammars which restart a walk of a scan site at one position
// once for each level of a nest spend a budget linear in the input in generated TypeScript
// recognizers, that walks that never take a record make them quadratic and give the same results,
// and that lists of walks that took a record change the results when they start one element late.
func TestScanSitesTSLinear(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	sources := []string{
		"rule main = e $$\nrule e = \"(\" (e ws \"x\" / e) / \".\"\nrule ws = c:[ ]*",
		"rule main = e \" \" ws $$\nrule e = \"(\" e? (ws \")\")?\nrule ws = [ ]* #atomic",
		"rule main = e \" \" ws $$\nrule e = \"(\" e? (ws \")\")?\nrule ws = [ ]*",
	}
	sizes := []int{200, 400, 800}
	var inputs [][]string
	for i := range sources {
		var row []string
		for _, n := range sizes {
			if i == 0 {
				row = append(row, strings.Repeat("(", n)+"."+strings.Repeat(" ", n))
			} else {
				row = append(row, strings.Repeat("(", n)+strings.Repeat(" ", n))
			}
		}
		inputs = append(inputs, row)
	}
	// The results are those of the last source.
	results := []string{strings.Repeat("(", 30) + strings.Repeat(" ", 40), strings.Repeat("(", 30) + strings.Repeat(" ", 40) + ")"}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, got := tsSkipRunSpends(t, node, sources, inputs, results, nil)
	t.Logf("spends at %v: %v", sizes, spends)
	for i, row := range spends {
		if _, hi := slopes(row); hi > 1.2 {
			t.Errorf("%q: spends %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := tsSkipRunSpends(t, node, sources, inputs, results, [][2]string{{
		"    const rec = this.strides[site]?.get(at);\n",
		"    const rec = undefined as StrideRecord | undefined;\n",
	}})
	t.Logf("spends of walks that never reuse: %v", spends)
	for i, row := range spends {
		if lo, _ := slopes(row); lo < 1.7 {
			t.Errorf("%q, walks that never reuse: spends %v are not quadratic", sources[i], row)
		}
	}
	for i := range got {
		if got[i] != plain[i] {
			t.Errorf("input %q: records change the result\n got  %s\n want %s", results[i], got[i], plain[i])
		}
	}
	_, shifted := tsSkipRunSpends(t, node, sources, inputs, results, [][2]string{{"    return a.length - need;\n", "    return a.length - need + 1;\n"}})
	differ := false
	for i := range got {
		differ = differ || got[i] != shifted[i]
	}
	if !differ {
		t.Errorf("lists that start one element late change no result of %q", results)
	}
}

// TestStrideRecordsTSLinear checks that the controls whose walks of a scan site start at each
// position of one run, in rising order, inside a lookahead and in falling order with and without
// values, spend a budget linear in the input in generated TypeScript parsers, and that walks that
// never take a record make them quadratic and give the same results.
func TestStrideRecordsTSLinear(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	sources := []string{
		"rule main = (a / \"a\")* $$\nrule a = [a]* \"c\"\n",
		"rule main = (\"a\" !rest)* \"a\"* $$\nrule rest = [a]* \"c\"\n",
		"rule main = r / [a]* $$\nrule r = \"a\" r \"b\" / w \"c\"\nrule w = [a]*\n",
		"rule main = x:r / [a]* $$\nrule r = \"a\" y:r \"b\" / x:w \"c\"\nrule w = xs:[a]*\n",
	}
	sizes := []int{200, 400, 800}
	var inputs [][]string
	for range sources {
		var row []string
		for _, n := range sizes {
			row = append(row, strings.Repeat("a", n))
		}
		inputs = append(inputs, row)
	}
	results := []string{strings.Repeat("a", 70), strings.Repeat("a", 33)}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, got := tsSpends(t, node, sources, inputs, results, nil, "parseWithOptions")
	t.Logf("spends at %v: %v", sizes, spends)
	for i, row := range spends {
		if _, hi := slopes(row); hi > 1.2 {
			t.Errorf("%q: spends %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := tsSpends(t, node, sources, inputs, results, [][2]string{{
		"    const rec = this.strides[site]?.get(at);\n",
		"    const rec = undefined as StrideRecord | undefined;\n",
	}}, "parseWithOptions")
	t.Logf("spends of walks that never take a record: %v", spends)
	for i, row := range spends {
		if lo, _ := slopes(row); lo < 1.7 {
			t.Errorf("%q, walks that never take a record: spends %v are not quadratic", sources[i], row)
		}
	}
	for i := range got {
		if got[i] != plain[i] {
			t.Errorf("input %q: stride records change the result\n got  %s\n want %s", results[i], got[i], plain[i])
		}
	}
}

// TestStrideRecordsTSLinearMemory checks that the lists of the walks of a scan site that take a
// stride record share the elements of their run in generated TypeScript parsers: the control whose
// walks from falling starts each build a list, which no value keeps, takes memory linear in the
// input, and lists that each copy their elements when the walk ends add quadratic memory to it.
func TestStrideRecordsTSLinearMemory(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	sources := []string{"rule main = x:r / [a]* $$\nrule r = \"a\" y:r \"b\" / x:w \"c\"\nrule w = xs:[a]*\n"}
	sizes := []int{400, 800, 1600}
	var row []string
	for _, n := range sizes {
		row = append(row, strings.Repeat("a", n))
	}
	inputs := [][]string{row}
	slope := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, _ := tsLimitSpends(t, node, sources, inputs, []string{}, nil, "parseWithOptions", "memory")
	t.Logf("least memory limits at %v: %v", sizes, spends)
	if _, hi := slope(spends[0]); hi > 1.2 {
		t.Errorf("memory %v grows faster than linearly", spends[0])
	}
	copied, _ := tsLimitSpends(t, node, sources, inputs, []string{}, [][2]string{{
		"    viewChildren(this.scanOpen, node, a, i);\n",
		"    node.children = a.slice(i);\n    this.allocValue(arrayBytes(a.length - i));\n",
	}}, "parseWithOptions", "memory")
	t.Logf("least memory limits of lists that copy their elements: %v", copied)
	// The copies come on top of the memory of the parse with views, which is linear.
	var extra []uint64
	for i, c := range copied[0] {
		if c <= spends[0][i] {
			t.Fatalf("lists that copy their elements take %d bytes at %d, no more than views (%d)", c, sizes[i], spends[0][i])
		}
		extra = append(extra, c-spends[0][i])
	}
	if lo, _ := slope(extra); lo < 1.7 {
		t.Errorf("the memory %v that the copies add is not quadratic", extra)
	}
}

// TestScanSitesTSFrozenLists checks that the list of a walk that took a stride record, which shares the
// elements of its run until it is first read, can be frozen or sealed before that read in a generated
// TypeScript parser: each read gives the same elements, in one array.
func TestScanSitesTSFrozenLists(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	runTypedTSFixture(t, codegentest.ScanThroughBelowMinimum, scanFrozenConsumer, common.GenOptions{Start: "main"}, "")
}

const scanFrozenConsumer = `import * as p from "./parser.ts";
function check(ok: boolean, what: string): void { if (!ok) throw new Error(what); }
const text = "x".repeat(33) + "w";
const list = (): p.Node => {
  const r = p.parseWithOptions(text, {});
  check(r.error === null && r.node !== null, "the input parses");
  return r.node!;
};
check(typeof Object.getOwnPropertyDescriptor(list(), "children")?.get === "function", "the list shares the elements of the run");
const want = JSON.stringify(list().children);
check(list().children.length === 33, "the list has an element for each character");
for (const [name, close] of [["frozen", Object.freeze], ["sealed", Object.seal], ["open", (n: p.Node): p.Node => n]] as [string, (n: p.Node) => p.Node][]) {
  const n = list();
  close(n);
  const kids = n.children;
  check(JSON.stringify(kids) === want, "a " + name + " list has the elements");
  check(n.children === kids, "a " + name + " list gives one array");
}
`

// TestScanSitesTSFailedStreamFreesParser checks that a TypeScript stream that ends by an interruption,
// or by a value that a callback throws, no longer refers to its parser from the lists of the elements it
// delivered before, which share the elements of a run and were not read, and that they still read.
func TestScanSitesTSFailedStreamFreesParser(t *testing.T) {
	t.Parallel()
	src := strings.Replace(codegentest.ScanThroughBelowMinimum, "rule main = ", "@start\nrule main = item* #stream $$\nrule item = ", 1)
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, scanFailedStream, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle)
	want := "waiting 1 true true\ninterrupted failed\nfalse 33\nwaiting 1 true true\nthrown callback\nfalse 33\n"
	if out != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
}

// scanFailedStream delivers an element whose list shares the elements of a run, and ends the stream at
// the next feed, through a signal that is aborted or whose getter throws. It prints whether the lists
// of the parse refer to the parser before and after.
const scanFailedStream = `
import { createStream, ParseInterruptionError } from "./parser.ts";

for (const end of ["interrupted", "thrown"]) {
  let ending = false;
  const signal = {
    get aborted(): boolean {
      if (ending && end === "thrown") throw new Error("callback");
      return ending;
    },
    reason: "stop",
  } as unknown as AbortSignal;
  const stream = createStream({ signal }).stream!;
  const open = (stream as unknown as { p: { scanOpen: { parser: object | null } } }).p.scanOpen;
  const encoder = new TextEncoder();
  const first = stream.feed(encoder.encode("x".repeat(33) + "wx"));
  const list = first.elements[0]!;
  const shares = typeof Object.getOwnPropertyDescriptor(list, "children")?.get === "function";
  console.log(first.state, first.elements.length, shares, open.parser !== null);
  ending = true;
  try {
    const r = stream.feed(encoder.encode("x"));
    console.log(r.error instanceof ParseInterruptionError ? "interrupted" : String(r.error), r.state);
  } catch (e) {
    console.log("thrown", (e as Error).message);
  }
  console.log(open.parser !== null, list.children.length);
}
`

// TestTriviaGuardReadsTSLinear is TestTriviaGuardReadsGeneratedLinear for generated TypeScript parsers:
// a parse whose reads of characters count units spends a budget linear in the input, and one whose
// guards take no record a quadratic one.
func TestTriviaGuardReadsTSLinear(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	var sources []string
	var inputs [][]string
	for _, c := range codegentest.TriviaGuardWorkCases {
		sources = append(sources, c.Src)
		inputs = append(inputs, []string{c.Input(400), c.Input(800), c.Input(1600)})
	}
	growth := func(row []uint64) float64 { return float64(row[2]) / float64(row[1]) }
	reads := [2]string{"  peek(): number {\n", "  peek(): number {\n    this.units++;\n"}
	spends, got := tsSpends(t, node, sources, inputs, inputs[1][:1], [][2]string{reads}, "parseWithOptions")
	t.Logf("units and reads: %v", spends)
	for i, row := range spends {
		if growth(row) > 2.4 {
			t.Errorf("%q: the units and reads %v grow faster than linearly", sources[i], row)
		}
	}
	spends, plain := tsSpends(t, node, sources, inputs, inputs[1][:1], [][2]string{reads, {
		"    const rec = this.strides[site]?.get(this.pos);\n",
		"    const rec = undefined as StrideRecord | undefined;\n",
	}}, "parseWithOptions")
	t.Logf("units and reads of guards that take no record: %v", spends)
	for i, row := range spends {
		if growth(row) < 3 {
			t.Errorf("%q, guards that take no record: the units and reads %v are not quadratic", sources[i], row)
		}
	}
	if got[0] != plain[0] {
		t.Errorf("the records that guards take change the result\n got  %s\n want %s", got[0], plain[0])
	}
}
