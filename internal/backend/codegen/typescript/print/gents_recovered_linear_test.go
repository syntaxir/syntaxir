package print_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsRecoveredLinearScript reports the bytes that a Document parse of INPUT allocates on the heap for
// ITEMS items and for four times as many, each the least of five parses: the growth of the used heap
// over the parse plus what each collection during it freed, which v8.GCProfiler reports. It prints
// "ok" when four times the items allocate less than five times the bytes.
const tsRecoveredLinearScript = `import v8 from "node:v8";
import vm from "node:vm";
import { createDocument } from "./parser.ts";
v8.setFlagsFromString("--expose-gc");
const gc = vm.runInNewContext("gc") as () => void;
const input = (n: number): string => INPUT;
function allocated(n: number): number {
  const s = input(n);
  gc();
  const profiler = new v8.GCProfiler();
  profiler.start();
  const before = v8.getHeapStatistics().used_heap_size;
  const { document } = createDocument(s);
  const r = document!.parse();
  const after = v8.getHeapStatistics().used_heap_size;
  const stats = profiler.stop()!.statistics;
  if (r.error === null || (r.error as any).errors.length !== n) throw new Error("every item recovers: " + r.error);
  let freed = 0;
  for (const g of stats) freed += g.beforeGC.heapStatistics.usedHeapSize - g.afterGC.heapStatistics.usedHeapSize;
  return after - before + freed;
}
const least = (n: number): number => Math.min(...[0, 1, 2, 3, 4].map(() => allocated(n)));
const n = ITEMS;
allocated(n);
const small = least(n), large = least(4 * n);
console.log(large < 5 * small ? "ok" : "allocation grows faster than the input: " + small + " bytes for " + n + " items, " + large + " for " + 4 * n);
`

// TestGeneratedTSRecoveredErrorsAllocation holds the TypeScript library to the shared lists of
// recovered errors over the grammars of TestGeneratedTSRecoveredErrorsLinear: a right-recursive rule
// whose memo entry at each item holds the errors of the rest, and a left-recursive leader whose seed at
// each step holds those of the items before. Taking the entries of a stored result counts no compute
// unit, so the units of a parse do not show a library that copies the errors of each list it takes;
// the bytes that a parse allocates do, and four times the items must allocate less than five times the
// bytes. The negative control is a library whose recSince makes its list of the errors of the entries
// it takes, one by one, rather than of the entries: both grammars must fail.
func TestGeneratedTSRecoveredErrorsAllocation(t *testing.T) {
	t.Parallel()
	const share = "const l = new ErrList(this.recovered.slice(rec));"
	const copies = "const l = new ErrList(recoveredErrors(this.recovered.slice(rec)));"
	for _, tt := range []struct {
		name, src, input string
		n                int
	}{
		{"right", `rule main = s $$

rule s = item s "!" / item s / item

rule item = ("a" ";") #recover(skip=[^;]* ";")`, `"b;".repeat(n)`, 500},
		{"left", `rule main = e $$

rule e = e "," item / item

rule item = ("a" ";") #recover(skip=[^;]* ";")`, `"b;,".repeat(n).slice(0, -1)`, 500},
	} {
		g, err := parseTest(tt.src)
		if err != nil {
			t.Fatal(err)
		}
		script := strings.NewReplacer("INPUT", tt.input, "ITEMS", fmt.Sprint(tt.n)).Replace(tsRecoveredLinearScript)
		opts := common.GenOptions{Start: "main", Document: true}
		for _, mutant := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/mutant=%v", tt.name, mutant), func(t *testing.T) {
				t.Parallel()
				out := codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
					code, err := codegentest.GenerateTSBundle(g, opts)
					if err != nil || !mutant {
						return code, err
					}
					if n := strings.Count(string(code), share); n != 1 {
						return nil, fmt.Errorf("the parser has %d copies of the list that recSince makes, want 1", n)
					}
					return []byte(strings.Replace(string(code), share, copies, 1)), nil
				})
				out = strings.TrimSpace(out)
				if ok := out == "ok"; ok == mutant || !ok && !strings.HasPrefix(out, "allocation grows faster than the input") {
					t.Fatalf("library that copies the lists it takes: %v; node printed %q", mutant, out)
				}
			})
		}
	}
}
