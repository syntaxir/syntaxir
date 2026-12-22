package print_test

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// nestingCountText is the text of the library that counts a level of the call stack past the deepest nesting of
// the parse, which the mutant of TestDeepCallsMemoryTS removes.
const nestingCountText = "    this.alloc((n - this.depthPeak) * this.g.levelBytes);\n"

// skipNestingText is the text of the library that records the nesting of the calls that a guard skips, which the
// mutant of TestGuardsLeaveTheNestingCountedTS removes.
const skipNestingText = "    if (this.depth + depth > this.depthPeak) this.nestTo(this.depth + depth);\n"

// deepMemoryScript prints, for each nesting k of NESTINGS, the memory count of a parse and of a stream of a
// nesting of k levels, the smallest memory limit under which each succeeds; then the result of a parse that
// opens DESCENT levels and never closes them, under a depth limit far past them and a memory limit that the levels
// pass long before their end.
const deepMemoryScript = `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const nested = (k: number): string => "(".repeat(k) + "x" + ")".repeat(k) + ";";
const depth = 4_000_000;
const parse = (s: string, memory: number): Error | null => p.parseWithOptions(s, { limits: { memory, depth } }).error;
const stream = (s: string, memory: number): Error | null => {
  const { stream, error } = p.createStream({ limits: { memory, depth } });
  if (stream === null) fail("createStream: " + error);
  const r = stream.feed(new TextEncoder().encode(s), true);
  return r.error ?? null;
};
const memoryError = (e: unknown): p.ParseInterruptionError | null => e instanceof p.ParseInterruptionError && e.kind === "memory-limit" ? e : null;
function count(run: (s: string, memory: number) => Error | null, s: string): number {
  if (run(s, 0) !== null) fail("the parse fails without a memory limit: " + run(s, 0));
  let lo = 1, hi = 1 << 30;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    const e = run(s, mid);
    if (e === null) hi = mid;
    else if (memoryError(e) === null) fail("not a memory-limit failure: " + e);
    else lo = mid + 1;
  }
  return lo;
}
for (const k of NESTINGS) {
  console.log("parse " + k + " " + count(parse, nested(k)));
  console.log("stream " + k + " " + count(stream, nested(k)));
}
const e = p.parseWithOptions("(".repeat(DESCENT), { limits: { memory: 4_000_000, depth } }).error;
const m = memoryError(e);
console.log(m === null ? "descent " + String(e) : "descent memory-limit " + (m.used < 8_000_000));
`

// deepMemoryNestings are the nestings of deepMemoryScript, below and past the nesting from which the bodies run on
// the stack of generators, and deepMemoryDescent the levels of its unclosed descent: past the default depth limit,
// so that only the memory limit can stop it, and with an input whose own count stays well below that limit, so that
// the descent reaches it.
var deepMemoryNestings = []int{50, 1000, 2000}

const deepMemoryDescent = 200_000

// TestDeepCallsMemoryTS checks that the memory limit of a generated TypeScript parser counts the call stack of nested
// rule calls by its capacity, a level for each level of the deepest nesting: a parse and a stream count the same
// whether the levels run on the JavaScript stack or on the stack of generators (every body there, deepAt = -1), each
// level adds at least the level's bytes, and a descent of unclosed levels past the default depth limit, which would
// otherwise grow the heap until the host runs out of it, stops at a small memory limit with the kind memory-limit.
// The mutant that leaves the call stack out of the count must fail it.
func TestDeepCallsMemoryTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = items:item* #stream $$\nrule item = s \";\"\nrule s = \"(\" v:s \")\" / \"x\"\n")
	if err != nil {
		t.Fatal(err)
	}
	ks := make([]string, len(deepMemoryNestings))
	for i, k := range deepMemoryNestings {
		ks[i] = strconv.Itoa(k)
	}
	// run runs the script with the library changed by mutate, with the descent if descent is set: a library that
	// leaves the call stack out of the count would grow the heap of the descent without bound.
	run := func(mutate func(string) string, descent bool) map[string]int {
		levels := 0
		if descent {
			levels = deepMemoryDescent
		}
		script := strings.NewReplacer("NESTINGS", "["+strings.Join(ks, ", ")+"]", "DESCENT", strconv.Itoa(levels)).Replace(deepMemoryScript)
		out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			if err != nil || mutate == nil {
				return b, err
			}
			return []byte(mutate(string(b))), nil
		})
		counts := map[string]int{}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			f := strings.Fields(line)
			switch {
			case len(f) == 3 && (f[0] == "parse" || f[0] == "stream"):
				n, err := strconv.Atoi(f[2])
				if err != nil {
					t.Fatalf("%q: %v", line, err)
				}
				counts[f[0]+" "+f[1]] = n
			case line == "descent memory-limit true":
				counts["descent"] = 1
			default:
				t.Logf("%s", line)
				counts["descent"] = 0
			}
		}
		if len(counts) != 2*len(deepMemoryNestings)+1 {
			t.Fatalf("the script printed\n%s", out)
		}
		return counts
	}
	mutation := func(old, new string) (func(string) string, *atomic.Bool) {
		var found atomic.Bool
		return func(src string) string {
			out := strings.ReplaceAll(src, old, new)
			if out != src {
				found.Store(true)
			}
			return out
		}, &found
	}
	b, err := codegentest.GenerateTSStreamBundle(g, common.GenOptions{Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	level := generatedLevelBytes(t, string(b))
	want := run(nil, true)
	if want["descent"] != 1 {
		t.Errorf("an unclosed descent of %d levels does not stop at the memory limit", deepMemoryDescent)
	}
	for _, way := range []string{"parse", "stream"} {
		for i := 1; i < len(deepMemoryNestings); i++ {
			lo, hi := deepMemoryNestings[i-1], deepMemoryNestings[i]
			a, b := want[fmt.Sprintf("%s %d", way, lo)], want[fmt.Sprintf("%s %d", way, hi)]
			if b-a < (hi-lo)*level {
				t.Errorf("%s: the count of %d levels is %d, of %d levels %d: less than %d bytes a level", way, lo, a, hi, b, level)
			}
		}
	}
	always, changed := mutation(deepFromText, deepAlways)
	if got := run(always, true); !changed.Load() {
		t.Errorf("the generated library has no %q to change", deepFromText)
	} else {
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %d with every body on the stack of generators, %d with the default threshold", k, got[k], v)
			}
		}
	}
	uncounted, found := mutation(nestingCountText, "")
	got := run(uncounted, false)
	if !found.Load() {
		t.Fatalf("the generated library has no %q to change", nestingCountText)
	}
	for _, way := range []string{"parse", "stream"} {
		k := fmt.Sprintf("%s %d", way, deepMemoryNestings[len(deepMemoryNestings)-1])
		if got[k] >= want[k] {
			t.Errorf("%s: a library that leaves the call stack out of the memory count counts %d, the library %d", k, got[k], want[k])
		}
	}
}

// TestFrameReuseMemoryTS checks that a frame that the library closes and gives out again is counted once: the memory
// count of a parse that calls a rule with captures 200,000 times in sequence fits a budget sized for a few frames
// and the nodes, and is the same with the setting ts-frame-reuse off, whose frames are all new.
func TestFrameReuseMemoryTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = items:pair* $$\nrule pair = a:\"a\" b:\"b\" => $a\n")
	if err != nil {
		t.Fatal(err)
	}
	const calls = 200_000
	script := fmt.Sprintf(`import * as p from "./parser.ts";
const s = "ab".repeat(%d);
let lo = 1, hi = 1 << 30;
while (lo < hi) {
  const mid = Math.floor((lo + hi) / 2);
  if (p.parseWithOptions(s, { limits: { memory: mid } }).error === null) hi = mid; else lo = mid + 1;
}
console.log(lo);
`, calls)
	count := func(noOpt []string) int {
		out := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", NoOpt: noOpt})
		n, err := strconv.Atoi(strings.TrimSpace(out))
		if err != nil {
			t.Fatalf("the script printed %q", out)
		}
		return n
	}
	on := count(nil)
	off := count([]string{"ts-frame-reuse"})
	if on != off {
		t.Errorf("the count is %d with the frame reuse and %d without it", on, off)
	}
	// The budget: what the parse counts without any frame (nodes, lists, the input), measured by a library that
	// counts no frame, plus a few frames. Counting each call's frame would add 40 bytes a call.
	noFrames := countMutated(t, g, script, "      this.alloc(arrayBytes(n));\n", "")
	if on-noFrames > 1024 {
		t.Errorf("the frames of %d sequential calls count %d bytes; a frame reused should count once", calls, on-noFrames)
	}
}

// countMutated is the count that script prints for the parser of g whose library has old replaced by new.
func countMutated(t *testing.T, g *ast.Grammar, script, old, new string) int {
	t.Helper()
	var out strings.Builder
	n := countMutatedOut(t, g, script, old, new, &out)
	if n < 0 {
		t.Fatalf("the script printed %q", out.String())
	}
	return n
}

// countMutatedOut runs script on the parser of g whose library has old replaced by new, writes what it printed
// to w, and returns it as a number, or -1 if it printed something else.
func countMutatedOut(t *testing.T, g *ast.Grammar, script, old, new string, w *strings.Builder) int {
	t.Helper()
	var found atomic.Bool
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSBundle(g, o)
		if err != nil {
			return b, err
		}
		out := strings.ReplaceAll(string(b), old, new)
		if out != string(b) {
			found.Store(true)
		}
		return []byte(out), nil
	})
	if !found.Load() {
		t.Fatalf("the generated library has no %q to change", old)
	}
	w.WriteString(out)
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		return -1
	}
	return n
}

// TestDeepCallsMemoryLevelCallsTS checks that a level of the call stack counts the calls that a level of the grammar
// holds at most: a recursive rule whose operand goes through a chain of rules off every cycle before it matches
// counts that chain on every level, each call with the call protocol of the library, so that the count bounds the
// call stack of the parse whatever the grammar. The parser of the chain sets a level of at least chain times the
// protocol, and each level of a parse adds it; the mutant that counts no level must fail it.
func TestDeepCallsMemoryLevelCallsTS(t *testing.T) {
	t.Parallel()
	const chain = 5 // s, t, u, v, w
	g, err := parseTest("@start\nrule main = s $$\nrule s = \"(\" v:s \")\" / t\nrule t = u\nrule u = v\nrule v = w\nrule w = \"x\"\n")
	if err != nil {
		t.Fatal(err)
	}
	b, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	level := generatedLevelBytes(t, string(b))
	if protocol := protocolBytesOf(t, g); level < chain*protocol {
		t.Fatalf("the parser sets a level of %d bytes, less than %d calls of the protocol's %d", level, chain, protocol)
	}
	const lo, hi = 1000, 2000
	script := fmt.Sprintf(`import * as p from "./parser.ts";
for (const k of [%d, %d]) {
  const s = "(".repeat(k) + "x" + ")".repeat(k);
  let lo = 1, hi = 1 << 30;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (p.parseWithOptions(s, { limits: { memory: mid } }).error === null) hi = mid; else lo = mid + 1;
  }
  console.log(lo);
}
`, lo, hi)
	delta := func(out string) int {
		f := strings.Fields(out)
		if len(f) != 2 {
			t.Fatalf("the script printed %q", out)
		}
		a, err1 := strconv.Atoi(f[0])
		b, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			t.Fatalf("the script printed %q", out)
		}
		return b - a
	}
	if d := delta(codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main"})); d < (hi-lo)*level {
		t.Errorf("%d more levels count %d bytes, less than %d bytes a level", hi-lo, d, level)
	}
	var out strings.Builder
	countMutatedOut(t, g, script, nestingCountText, "", &out)
	if d := delta(out.String()); d >= (hi-lo)*level {
		t.Errorf("a library that counts no level counts %d bytes for %d more levels", d, hi-lo)
	}
}

// protocolBytesOf returns what the call protocol of the library of the TypeScript parser of g holds for a call
// (Generator.ProtocolBytes).
func protocolBytesOf(t *testing.T, g *ast.Grammar) int {
	t.Helper()
	var n uint64
	var err error
	h := &print.Hooks{Generator: func(x *print.Generator) { n, err = x.ProtocolBytes() }}
	if _, gerr := generateTS(g, common.GenOptions{Start: "main"}, driver.Options{}, h); gerr != nil {
		t.Fatal(gerr)
	}
	if err != nil || n == 0 {
		t.Fatalf("the protocol of the library: %d, %v", n, err)
	}
	return int(n)
}

// generatedLevelBytes returns the bytes of a level that the generated parser src sets (Grammar.levelBytes).
func generatedLevelBytes(t *testing.T, src string) int {
	t.Helper()
	const head = "G.levelBytes = "
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatalf("the parser does not set %q", head)
	}
	j := strings.IndexByte(src[i:], ';')
	n, err := strconv.Atoi(src[i+len(head) : i+j])
	if err != nil {
		t.Fatalf("the parser sets %q", src[i:i+j])
	}
	return n
}

// TestGuardsLeaveTheNestingCountedTS checks that a guard that skips the calls of a failing terminal counts the
// nesting that they would reach, as the engine does (Parser.skipNesting): the memory count of a nested parse is the
// same with the guards and without them. The mutant that leaves the nesting out must fail it.
func TestGuardsLeaveTheNestingCountedTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = s $$\nrule s = \"(\" s \")\" / p / \"x\"\nrule p = \"[\" s \"]\"\n")
	if err != nil {
		t.Fatal(err)
	}
	const script = `import * as p from "./parser.ts";
const s = "(".repeat(50) + "x" + ")".repeat(50);
let lo = 1, hi = 1 << 30;
while (lo < hi) {
  const mid = Math.floor((lo + hi) / 2);
  if (p.parseWithOptions(s, { limits: { memory: mid } }).error === null) hi = mid; else lo = mid + 1;
}
console.log(lo);
`
	count := func(noOpt []string) string {
		return strings.TrimSpace(codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", NoOpt: noOpt}))
	}
	on, off := count(nil), count([]string{"guards", "trivia-guards"})
	if on != off {
		t.Errorf("the count is %s with the guards and %s without them", on, off)
	}
	var out strings.Builder
	countMutatedOut(t, g, script, skipNestingText, "", &out)
	if got := strings.TrimSpace(out.String()); got == off {
		t.Errorf("a library whose guards leave the nesting out counts %s, as the parser without guards", got)
	}
}
