package print_test

import (
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// memoryLimitScript finds the count of a parse as the smallest memory limit it succeeds under, and
// checks the contract of the memory limit against it: the count is the same on every run, a limit
// one below it fails with the kind memory-limit reporting the count as used, a small limit fails
// during the parse, Unlimited sets no bound, and the count grows linearly with the input.
const memoryLimitScript = `import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const input = (n: number): string => INPUT;
// run returns the interruption of a parse, if any; a parse that recovers errors still completes.
const run = (s: string, memory: number): Error | null => {
  const e = p.parseWithOptions(s, { limits: { memory } }).error;
  return e instanceof p.ParseInterruptionError ? e : null;
};
const memoryError = (e: unknown): p.ParseInterruptionError | null => e instanceof p.ParseInterruptionError && e.kind === "memory-limit" ? e : null;
function count(s: string): number {
  if (run(s, 0) !== null) fail("the parse is interrupted without a memory limit: " + run(s, 0));
  let lo = 1, hi = 1 << 30;
  if (run(s, hi) !== null) fail("the count passes 2^30");
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    const e = run(s, mid);
    if (e === null) hi = mid;
    else if (memoryError(e) === null) fail("not a memory-limit failure: " + e);
    else lo = mid + 1;
  }
  return lo;
}
const s = input(1000);
const used = count(s);
if (count(s) !== used) fail("the count differs between runs");
const below = memoryError(run(s, used - 1));
if (below === null) fail("one below the count does not fail");
if (below.limit !== used - 1 || below.used !== used || below.requested !== 0) fail("limit, used, requested: " + below.limit + ", " + below.used + ", " + below.requested + "; count " + used);
if (below.message !== "memory-limit exceeded: limit " + (used - 1) + ", used " + used) fail("message: " + below.message);
const small = memoryError(run(s, 4096));
if (small === null || small.used <= 4096 || small.used >= used) fail("a small limit does not fail during the parse: " + (small?.used ?? null) + " of " + used);
if (run(s, p.Unlimited) !== null) fail("Unlimited fails");
const double = count(input(2000));
if (double < 1.6 * used || double > 2.4 * used) fail("not linear: " + used + " then " + double);
console.log("ok");
`

// A finite memory limit of a generated TypeScript parser fails a parse whose count passes it, and
// the count is deterministic and linear in the input, for a grammar that builds nodes and lists, one
// that grows left-recursive seeds, and one that recovers errors.
func TestGeneratedTSMemoryLimit(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, grammar, input string }{
		{"lists", `rule main = item* !.
rule item = word:[a-z]+ " "?`, `"abc ".repeat(n / 4)`},
		{"left recursion", `rule main = e !.
rule e = e "+" n / n
rule n = [0-9]+`, `"1" + "+12".repeat(n / 3)`},
		{"recovery", `rule main = item* !.
rule item = ("a" "!") #recover(skip=(!";" .)*) ";"`, `"a!;ab;".repeat(n / 6)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.Replace(memoryLimitScript, "INPUT", c.input, 1)
			out := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main"})
			if out != "ok\n" {
				t.Fatalf("got %q", out)
			}
		})
	}
}

// memoryGrowthScript prints by how much the memory count of a parse grows from 200 items to 400:
// the count is the least memory limit that the parse passes.
const memoryGrowthScript = `import * as p from "./parser.ts";
const ok = (s: string, memory: number): boolean => p.parseWithOptions(s, { limits: { memory } }).error === null;
function count(n: number): number {
  const s = "a ".repeat(n);
  let lo = 1, hi = 1 << 30;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (ok(s, mid)) hi = mid; else lo = mid + 1;
  }
  return lo;
}
console.log(String(count(400) - count(200)));
`

// The values that actions build are counted whichever path builds them: a list, a tuple, a struct
// and a converted node each add, per item, the bytes of the size model over an action that returns
// the matched node, with the records of fields made as fields are set and on their first read
// (ts-lazy-fields).
func TestGeneratedTSMemoryLimitValues(t *testing.T) {
	t.Parallel()
	const decls = "type S = node[string]\ntype P = { A node[string] }\n"
	count := func(t *testing.T, action string, noOpt []string) int {
		g, err := parseTest(decls + "rule main = item* !.\nrule item = w:[a-z] \" \" => " + action)
		if err != nil {
			t.Fatal(err)
		}
		out := codegentest.RunTSGrammarScriptWith(t, g, memoryGrowthScript, common.GenOptions{Start: "main", NoOpt: noOpt})
		v, err := strconv.Atoi(strings.TrimSpace(out))
		if err != nil {
			t.Fatalf("output %q", out)
		}
		return v
	}
	records := []string{"ts-lazy-fields"}
	// The bytes per item by the size model: a Node is 136 bytes, an array of n elements 48 + 8n (32
	// when empty), and an object of k fields 24 + 8k.
	for _, c := range []struct {
		name, action string
		noOpt        []string
		perItem      int
	}{
		{"list", "list($w)", nil, 136 + 56},                                     // the list node and its child list
		{"tuple", "($w, $w)", nil, 136 + 64},                                    // the tuple node and its child list
		{"struct with field records", "P{A: $w}", records, 136 + 2*(48+8) + 40}, // the node, its arrays of values and of records, and its record
		{"struct", "P{A: $w}", nil, 136 + 48 + 8},                               // the node and its array of values
		{"convert", "S{$w}", nil, 136 + 32},                                     // the copy of the node with its child list; it shares the empty value list
		// The copy has an empty value list of its own.
		{"convert with own empty fields", "S{$w}", []string{"ts-shared-empty-fields"}, 136 + 32 + 32},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The count also takes the peak of the working stacks, sampled at the polls, which come
			// every 256 compute units: where they fall relative to the peak moves the count by up to
			// a few hundred bytes of stack slots, which is at most a byte for each of the 200 items,
			// so the bytes per item, rounded to the nearest, may be one off.
			got := (count(t, c.action, c.noOpt) - count(t, "$w", c.noOpt) + 100) / 200
			if got < c.perItem-1 || got > c.perItem+1 {
				t.Fatalf("%s adds %d bytes per item over returning the node, want %d (within one)", c.action, got, c.perItem)
			}
		})
	}
}

// memoryGrowth returns by how many bytes per item the memory count of a parse of g grows, the text of an
// item being item, with the parse options extra and the settings opt, rounded to the nearest.
func memoryGrowth(t *testing.T, src, item, extra string, opt map[string]int) int {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(memoryGrowthScript, `"a ".repeat(n)`, strconv.Quote(item)+".repeat(n)", 1)
	// A parse that recovers errors completes as well.
	script = strings.Replace(script, "{ limits: { memory } }).error === null", "{ limits: { memory }"+extra+" }).error instanceof p.ParseInterruptionError === false", 1)
	out := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Opt: opt})
	v, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("output %q", out)
	}
	return (v + 100) / 200
}

// The nodes with fields that the library copies or makes itself are counted as their form allocates them, with
// the records of fields made as fields are set (an array of values, one of records and the records) and on their
// first read (the array of values alone): the copy of a node with a capture that an action or the named node type
// of a rule converts, and no copy where the rule converts its node in place (ts-owned-conversion). The nodes of
// recovered errors and of inserted literals have no form without fields to compare with, so their counts in the two
// forms are compared with each other.
func TestGeneratedTSMemoryLimitFields(t *testing.T) {
	t.Parallel()
	settings := func(lazy, owned int) map[string]int {
		return map[string]int{"ts-lazy-fields": lazy, "ts-owned-conversion": owned}
	}
	const (
		decls  = "type R = node[_]\nrule main = item* !.\n"
		action = decls + "rule word = k:[a-z] \" \"\nrule item = w:word => "
		// The sizes of n fields in the two forms.
		lazy1, eager1 = 48 + 8, 2*(48+8) + 40
		lazy2, eager2 = 48 + 16, 2*(48+16) + 2*40
		recovery      = "rule main = item* !.\nrule item = (\"a\" \"!\") #recover(skip=(!\";\" .)*) \";\""
		missing       = "rule main = item* !.\nrule item = \"a\" \";\" #missing"
	)
	for _, c := range []struct {
		name, grammar, base, item, extra string
		opt, baseOpt                     map[string]int
		perItem                          int
	}{
		{"action, lazy", action + "R{$w}", action + "$w", "a ", "", settings(1, 0), settings(1, 0), 136 + lazy1},
		{"action, eager", action + "R{$w}", action + "$w", "a ", "", settings(0, 0), settings(0, 0), 136 + eager1},
		{"rule, lazy", decls + `rule item R = k:[a-z] " "`, decls + `rule item = k:[a-z] " "`, "a ", "", settings(1, 0), settings(1, 0), 136 + lazy1},
		{"rule, eager", decls + `rule item R = k:[a-z] " "`, decls + `rule item = k:[a-z] " "`, "a ", "", settings(0, 0), settings(0, 0), 136 + eager1},
		{"rule, owned", decls + `rule item R = k:[a-z] " "`, decls + `rule item = k:[a-z] " "`, "a ", "", settings(1, 1), settings(1, 1), 0},
		{"recovered error", recovery, recovery, "a;", "", settings(0, 0), settings(1, 0), eager1 - lazy1},
		{"missing node", missing, missing, "a", ", missingTokens: 1000", settings(0, 0), settings(1, 0), eager2 - lazy2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// The peak of the working stacks moves the count, as in TestGeneratedTSMemoryLimitValues.
			got := memoryGrowth(t, c.grammar, c.item, c.extra, c.opt) - memoryGrowth(t, c.base, c.item, c.extra, c.baseOpt)
			if got < c.perItem-2 || got > c.perItem+2 {
				t.Errorf("%d bytes more per item, want %d (within two)", got, c.perItem)
			}
		})
	}
}

// memoryDefaultScript checks that the default memory limit, max(2^26, 1024 * n), bounds a parse
// whose values outgrow its input, also with compute Unlimited, and that Unlimited disables it: the
// parse that fails under the default completes.
const memoryDefaultScript = `import * as p from "./parser.ts";
const big = "a".repeat(26) + "b", small = "a".repeat(16) + "b";
const e = p.parseWithOptions(big, { limits: { compute: p.Unlimited } }).error;
if (!(e instanceof p.ParseInterruptionError) || e.kind !== "memory-limit" || e.limit !== 2 ** 26) {
  console.log("default: " + e);
} else if (p.parseWithOptions(small, { limits: { compute: p.Unlimited } }).error !== null) {
  console.log("a parse within the default fails");
} else if (p.parseWithOptions(small, { limits: { compute: p.Unlimited, memory: p.Unlimited } }).error !== null) {
  console.log("Unlimited fails");
} else if (p.parseWithOptions(big, { limits: { compute: p.Unlimited, memory: p.Unlimited } }).error !== null) {
  console.log("Unlimited does not disable the default");
} else {
  console.log("ok");
}
`

// The default memory limit of a generated TypeScript parser bounds a parse whose values outgrow its
// input, as on the other backends.
func TestGeneratedTSMemoryDefault(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`@start
rule main = v:d $$ => $v
rule d = dbl / leaf
rule leaf = "b" => "x"
rule dbl = "a" r:d => $r + $r`)
	if err != nil {
		t.Fatal(err)
	}
	if out := codegentest.RunTSGrammarScriptWith(t, g, memoryDefaultScript, common.GenOptions{Start: "main"}); out != "ok\n" {
		t.Fatalf("got %q", out)
	}
}
