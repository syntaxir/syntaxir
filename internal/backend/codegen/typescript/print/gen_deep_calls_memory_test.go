package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// deepMemoryScript finds the memory count of a parse and of a stream of a nesting of k parentheses as the smallest
// memory limit it succeeds under, for two nestings past the one from which rule bodies run on the stack of
// generators, and checks that one below the count fails with the kind memory-limit, and that the count grows by at
// least minPerLevel bytes for each further level: the rule bodies that a deep nesting holds suspended on the heap
// count toward the memory limit.
const deepMemoryScript = `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const text = (k: number): string => "(".repeat(k) + "7" + ")".repeat(k) + ";";
// parse returns the interruption of a parse under the memory limit memory, if any.
const parse = (s: string, memory: number): p.ParseInterruptionError | null => {
  const e = p.parseWithOptions(s, { limits: { memory } }).error;
  return e instanceof p.ParseInterruptionError ? e : (e ? fail("not an interruption: " + e) : null);
};
// stream returns the interruption of a stream of s in chunks of 4096 bytes under the memory limit memory, if any.
const stream = (s: string, memory: number): p.ParseInterruptionError | null => {
  const { stream, error } = p.createStream({ limits: { memory } });
  if (error) fail("createStream: " + error);
  const b = Buffer.from(s);
  let res;
  for (let i = 0; i < b.length; i += 4096) {
    res = stream!.feed(b.subarray(i, i + 4096), i + 4096 >= b.length);
    if (res.error) break;
  }
  const e = res!.error;
  return e instanceof p.ParseInterruptionError ? e : (e ? fail("not an interruption: " + e) : null);
};
function count(run: (s: string, memory: number) => p.ParseInterruptionError | null, s: string): number {
  if (run(s, 0) !== null) fail("interrupted under the default memory limit: " + run(s, 0));
  let lo = 1, hi = 1 << 30;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    const e = run(s, mid);
    if (e === null) hi = mid;
    else if (e.kind !== "memory-limit") fail("not a memory-limit failure: " + e);
    else lo = mid + 1;
  }
  const below = run(s, lo - 1);
  if (below === null || below.kind !== "memory-limit" || below.used < lo) fail("one below the count does not fail: " + below);
  return lo;
}
for (const [name, run] of [["parse", parse], ["stream", stream]] as const) {
  const a = count(run, text(10000)), b = count(run, text(20000));
  const perLevel = (b - a) / 10000;
  console.log(name, perLevel >= MIN ? "ok" : "grows by " + perLevel + " bytes for each level");
}
`

// TestDeepCallsMemoryTS checks that the memory limit of a TypeScript parser counts the rule bodies that a deep
// nesting holds suspended on the stack of generators (Parser.drive, StreamParser.driveGen), in a parse and in a
// stream: each level of the nesting past the one from which bodies run there adds at least a suspended body to the
// count. The same parser with that term dropped from the count must fail the check, so that it holds the term.
func TestDeepCallsMemoryTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(deepGrammar)
	if err != nil {
		t.Fatal(err)
	}
	// Each level holds the suspended body of expr (suspendedBodyBytes, 1280 bytes, with its slot of 8); the rest
	// of the count of a level, its nodes, memo entries and stack slots, is about 720 bytes in a parse and 850 in a
	// stream, so the bound fails without the term.
	script := strings.Replace(deepMemoryScript, "MIN", "1288", 1)
	const term = "this.genDepth * (8 + suspendedBodyBytes)"
	run := func(mutate bool) string {
		return codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSStreamBundle(g, opts)
			if err != nil || !mutate {
				return code, err
			}
			if !strings.Contains(string(code), term) {
				t.Fatalf("the generated library has no %q to drop: the mutant proves nothing", term)
			}
			return []byte(strings.Replace(string(code), term, "0", 1)), nil
		})
	}
	if got := run(false); got != "parse ok\nstream ok\n" {
		t.Errorf("got %q", got)
	}
	if got := run(true); strings.Contains(got, " ok") {
		t.Errorf("without the suspended bodies in the count the check still passes: %q", got)
	}
}
