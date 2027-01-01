package print_test

import (
	"cmp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// typedMemoryModel finds the count of a parse as the smallest Memory under which it is not interrupted,
// and holds the sizes of the memory limit's model of the runtime's objects (spec/runtime/generated-parsers.md):
// obj for an object, arr for an array, and for the cache from nodes to values the map itself (map), a node
// that enters it (node) and a value of a node (value). pending is the slot and the record of the pending
// work, counted at the most held at once.
const typedMemoryModel = `
const obj = (fields: number): number => 24 + 8 * fields;
const arr = (n: number): number => n === 0 ? 32 : 48 + 8 * n;
const map = 184, value = 28, node = value + map, pending = 8 + obj(3);
function count(run: (memory: number) => unknown): number {
  const ok = (memory: number): boolean => !(run(memory) instanceof p.ParseInterruptionError);
  let lo = 1, hi = 1 << 28;
  if (!ok(hi)) throw new Error("the count passes 2^28: " + run(hi));
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (ok(mid)) hi = mid; else lo = mid + 1;
  }
  return lo;
}
`

// typedMemoryCounts prints, for each entry point that converts a whole result, how much more it counts
// than the parse of its tree where that is not WANT, and whether it fails between the two.
const typedMemoryCounts = `import * as p from "./parser.ts";
` + typedMemoryModel + `
const input: string = INPUT, n = input.length;
const options = OPTIONS;
const limits = (memory: number) => ({ ...options, limits: { memory } });
const entries: [string, (memory: number) => Error | null, (memory: number) => { value: unknown; error: Error | null }][] = [
  ["parseValueWithOptions", m => p.parseWithOptions(input, limits(m)).error, m => p.parseValueWithOptions(input, limits(m))],
  ["parseRuleValueWithOptions", m => p.parseRuleWithOptions("main", input, limits(m)).error, m => p.parseRuleValueWithOptions("main", input, limits(m))],
  ["Document", m => p.createDocument(input, options).document!.parse(limits(m)).error, m => p.createDocument(input, options).document!.parseValue(limits(m))],
];
for (const [name, tree, typed] of entries) {
  const want: number = WANT;
  const trees = count(tree), all = count(m => typed(m).error);
  if (all - trees !== want) console.log(name + ": " + (all - trees) + " more than the tree, want " + want);
  const between = typed(all - 1);
  if (between.value !== null || !(between.error instanceof p.ParseInterruptionError) || between.error.kind !== "memory-limit" || between.error.used !== all) console.log(name + ": one below the count: " + between.error);
  const at = typed(all);
  if (at.value === null || at.error instanceof p.ParseInterruptionError) console.log(name + ": at the count: " + at.error);
}
console.log("ran");
`

// typedMemoryStreams prints how a stream of typed values counts beside a stream of nodes.
const typedMemoryStreams = `import * as p from "./parser.ts";
` + typedMemoryModel + `
// The conversion of an element takes fewer than 256 steps, so that only the check at its end observes it.
const words = 20, element = "a".repeat(words) + ";";
function counts(n: number): [number, number] {
  const input = new TextEncoder().encode(element.repeat(n));
  const run = (create: typeof p.createStream | typeof p.createStreamValue) => (memory: number): unknown => {
    const { stream } = create({ limits: { memory } });
    for (let i = 0; i < input.length; i += element.length) {
      const r = stream!.feed(input.subarray(i, i + element.length), i + element.length >= input.length);
      if (r.state !== "waiting") return r.error;
    }
    throw new Error("the stream waits after its input");
  };
  return [count(run(p.createStream)), count(run(p.createStreamValue))];
}
const [nodes, values] = counts(20), [moreNodes, moreValues] = counts(80);
// The values of one element: the struct, its list and a value of its own for each word.
const want = map + node + value + obj(4) + node + value + arr(words) + words * (node + value + obj(4) + pending);
// The conversion runs when the parse of an element holds no more than at its peak, so the values add at most
// what the conversion takes to the count, and here less than it by under 1 KiB.
if (values - nodes > want || values - nodes < want - 1024) console.log("an element counts " + (values - nodes) + " more than its nodes, want up to " + want);
// The count of an element ends when it is handed over.
if (moreValues - values > moreNodes - nodes + 1024) console.log("the count of the values grows with the stream: " + [nodes, values, moreNodes, moreValues]);
console.log("ran");
`

// A memory limit of a generated TypeScript parser bounds what the conversion to typed values takes into
// use: each entry point that converts counts the objects, arrays and map entries that it makes and the
// pending work, on top of the parse.
func TestGeneratedTSTypedValueMemory(t *testing.T) {
	t.Parallel()
	const (
		pendingTake = "control!.mem += 8 + objectBytes(3);"
		nodeTake    = "if (values === 0) n += mapEntryBytes + mapBytes;"
		structTake  = "return n + objectBytes(3 + (recipe.fields?.length ?? 0) + (recipe.kind === \"missing\" ? 2 : recipe.kind === \"error\" ? 1 : 0));"
		tnodeTake   = "return n + objectBytes(4);"
	)
	// without leaves the count of a kind of value out of what a visit counts.
	without := func(statement string) mutant { return mutant{statement, "return n;"} }
	drop := func(statement string) mutant { return mutant{statement, ""} }
	cases := []struct {
		name, grammar, input, want string
		// options are the options of every parse besides its limits, as TypeScript.
		options string
		// mutants lists changes of the converter that the case must notice.
		mutants []mutant
	}{
		{
			// A list of structs: the array, each struct, their cache entries and the pending work.
			name: "structs",
			grammar: `type Num = { Text string }
rule main []Num = xs:num* => $xs.Value
rule num Num = t:[a-z] => Num{Text: text($t)}`,
			input: `"a".repeat(100)`,
			want:  `map + node + value + arr(n) + n * (node + value + obj(4) + pending)`,
			mutants: []mutant{without("return n + arrayBytes(v.children.length);"), drop(pendingTake), drop(nodeTake),
				{"let n = mapEntryBytes;", "let n = 0;"}, without(structTake)},
		},
		{
			// A chain of structs: the pending work never holds more than one of them, so it counts once.
			name: "chain",
			grammar: `type C = { N *C }
rule main C = "a" n:main? => C{N: $n}`,
			input:   `"a".repeat(100)`,
			want:    `map + n * (node + value + obj(4)) + pending`,
			mutants: []mutant{{"if (counting && pending.length === held) {", "if (counting) {"}},
		},
		{
			// Recovered errors in a list: an error value has a message beside its range.
			name: "errors",
			grammar: `rule main []error = xs:bad* !. => $xs.Value
rule bad error = x:(("a" "!") #recover(skip=(!";" .)*)) ";" => $x.(error)`,
			input: `"ab;".repeat(50)`,
			want:  `map + node + value + arr(50) + 50 * (node + value + obj(4)) + pending`,
			// No step check follows what this conversion takes, so that only the check at its end sees it.
			mutants: []mutant{{`(recipe.kind === "missing" ? 2 : recipe.kind === "error" ? 1 : 0)`, "0"},
				drop("if (counting) control!.check();")},
		},
		{
			// Inserted literals in a list: a missing value has the literal and a message beside its range.
			name: "missing",
			grammar: `rule main []missing = xs:one* !. => $xs.Value
rule one missing = "a" m:";" #missing => $m.(missing)`,
			input:   `"a".repeat(50)`,
			options: `{ missingTokens: 100 }`,
			want:    `map + node + value + arr(50) + 50 * (node + value + obj(5)) + pending`,
			mutants: []mutant{{`recipe.kind === "missing" ? 2 : `, `recipe.kind === "missing" ? 0 : `}},
		},
		{
			// A tuple of a node, and the tuple that an unset field of a tuple type converts to.
			name: "tuples",
			grammar: `type P = { T (int, string); U (int, string) }
rule main []P = xs:p* => $xs.Value
rule p P = a:[a-z] => P{T: (1, text($a))}`,
			input: `"a".repeat(100)`,
			want:  `map + node + value + arr(n) + n * (node + value + obj(5) + pending + node + value + arr(2) + arr(2))`,
			mutants: []mutant{
				{"if (counting) control!.mem += arrayBytes(recipe.elems!.length);\n        return", "return"},
				without("return n + arrayBytes(recipe.elems!.length);"),
			},
		},
		{
			// A node without a static type: the array of its elements, each a node of its own.
			name:    "open",
			grammar: `rule main node[_] = [a-z]*`,
			input:   `"a".repeat(100)`,
			want:    `map + node + value + obj(4) + arr(n) + n * (node + value + obj(4) + pending)`,
			mutants: []mutant{without(tnodeTake), drop("if (counting) control!.mem += arrayBytes(n.children.length);")},
		},
		{
			// A scalar makes no value; the cache of the conversion is there all the same.
			name:    "scalar",
			grammar: `rule main int = [a-z]* => 1`,
			input:   `"a".repeat(100)`,
			want:    `map`,
			mutants: []mutant{drop("if (counting) control!.mem += mapBytes; // the cache, made above")},
		},
	}
	options := common.GenOptions{Start: "main", Types: true, Document: true}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.NewReplacer("INPUT", c.input, "WANT", c.want, "OPTIONS", cmp.Or(c.options, "{}")).Replace(typedMemoryCounts)
			if out := codegentest.RunTSGrammarScriptWith(t, g, script, options); out != "ran\n" {
				t.Errorf("%s", out)
			}
			for _, m := range c.mutants {
				if out := runMutant(t, g, script, options, codegentest.GenerateTSBundle, m); out == "ran\n" {
					t.Errorf("the case passes with %q as %q", m.old, m.new)
				}
			}
		})
	}
	t.Run("stream", func(t *testing.T) {
		t.Parallel()
		g, err := parseTest(`type Rec = { Words []node[string] }
rule main = items:record* #stream $$
rule record Rec = w:word* ";" => Rec{Words: $w.Value}
rule word = [a-z] #atomic`)
		if err != nil {
			t.Fatal(err)
		}
		o := common.GenOptions{Start: "main", Types: true, Stream: true}
		if out := codegentest.RunTSGrammarScriptBundle(t, g, typedMemoryStreams, o, codegentest.GenerateTSStreamBundle); out != "ran\n" {
			t.Errorf("%s", out)
		}
		for _, m := range []mutant{drop("if (handOver && counting) control!.mem = before;"), drop("if (counting) control!.check();"), without(tnodeTake)} {
			if out := runMutant(t, g, typedMemoryStreams, o, codegentest.GenerateTSStreamBundle, m); out == "ran\n" {
				t.Errorf("the stream passes with %q as %q", m.old, m.new)
			}
		}
	})
}

// mutant is a change of the text of the converter of a generated parser.
type mutant struct{ old, new string }

// runMutant runs script against the parser of g with m applied, whose text the parser must have.
func runMutant(t *testing.T, g *ast.Grammar, script string, o common.GenOptions, bundle func(*ast.Grammar, common.GenOptions) ([]byte, error), m mutant) string {
	t.Helper()
	return codegentest.RunTSGrammarScriptBundle(t, g, script, o, func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
		code, err := bundle(g, o)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(code), m.old) {
			t.Fatalf("the parser has no %q", m.old)
		}
		return []byte(strings.ReplaceAll(string(code), m.old, m.new)), nil
	})
}
