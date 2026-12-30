package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsSeedInsertions prints the least memory limits under which the growths of STEPS steps over a seed
// that holds an insertion succeed.
const tsSeedInsertions = `
import { parseWithOptions } from "./parser.ts";

const out: number[] = [];
for (const steps of STEPS) {
  const input = "()" + "+1".repeat(steps);
  const passes = (memory: number): boolean => {
    const r = parseWithOptions(input, { missingTokens: 1 << 20, limits: { memory } }) as any;
    if (r.node !== null) return true;
    if (r.error.kind === "memory-limit") return false;
    throw r.error;
  };
  let lo = 0, hi = 1 << 30;
  while (lo + 1 < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (passes(mid)) hi = mid; else lo = mid;
  }
  out.push(hi);
}
console.log(JSON.stringify(out));
`

// TestSeedInsertionsCountedWhileHeld checks on a generated TypeScript parser that the insertions of a
// growth's seed are counted while the growth holds them, not once per step: what the count of the
// seeds adds to the least memory limit does not grow with the steps. The mutant counts every seed
// that a growth ever adopted.
func TestSeedInsertionsCountedWhileHeld(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = e !.\nrule e = e \"+\" n / \"(\" \"x\" #missing \")\" / n\nrule n = [0-9]+\n")
	if err != nil {
		t.Fatal(err)
	}
	const count = "this.seedHeldBytes();\n"
	run := func(edits ...string) []int {
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSBundle(g, o)
			s := string(b)
			for i := 0; i < len(edits); i += 2 {
				s = replaceOnce(t, s, edits[i], edits[i+1])
			}
			return []byte(s), err
		}
		var least []int
		script := strings.Replace(tsSeedInsertions, "STEPS", "[100, 800]", 1)
		out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, gen)
		if err := json.Unmarshal([]byte(out), &least); err != nil || len(least) != 2 {
			t.Fatalf("output %q: %v", out, err)
		}
		return least
	}
	none := run(count, "0;\n")
	held := run()
	if a, b := held[0]-none[0], held[1]-none[1]; a != b || a <= 0 {
		t.Errorf("the seeds add %d bytes after 100 steps and %d after 800, want the same and more than 0", a, b)
	}
	mutant := run(count, "this.seedTotal;\n", "seed.ins = this.missingSince(g.missing);\n",
		"seed.ins = this.missingSince(g.missing);\n    this.seedTotal += seed.ins === null ? 0 : arrayBytes(seed.ins.length);\n",
		"  seedHeldBytes(): number {\n", "  seedTotal = 0;\n  seedHeldBytes(): number {\n")
	if a, b := mutant[0]-none[0], mutant[1]-none[1]; a == b {
		t.Errorf("the mutant passes: it adds %d bytes at both", a)
	}
}
