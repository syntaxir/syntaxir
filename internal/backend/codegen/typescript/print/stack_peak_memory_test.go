package print_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// stackPeakScript prints the smallest memory limit under which the parse of each input of
// codegentest.StackPeakInputs succeeds, which replace the placeholders INPUT_A and INPUT_B.
const stackPeakScript = `import * as p from "./parser.ts";
const least = (s: string): number => {
  const ok = (memory: number): boolean => !(p.parseWithOptions(s, { limits: { memory } }).error instanceof p.ParseInterruptionError);
  if (!ok(0)) throw new Error("the parse is interrupted without a memory limit");
  let lo = 1, hi = 1 << 30;
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (ok(mid)) hi = mid;
    else lo = mid + 1;
  }
  return lo;
};
console.log(least(INPUT_A), least(INPUT_B));
`

// stackPeakSampled is the edit of the library that counts the child stack at the length that a check
// of the count finds, the negative control of TestTSMemoryHoldsStacksAtTheirPeak.
var stackPeakSampled = [2]string{"k.kids = Math.max(k.kids, this.kidStack.length);", "k.kids = this.kidStack.length;"}

// TestTSMemoryHoldsStacksAtTheirPeak is the engine's TestMemoryHoldsStacksAtTheirPeak for the generated
// TypeScript parser: of the two inputs of codegentest.StackPeakInputs, the one whose child stack holds
// codegentest.StackPeakExtra more elements at once needs exactly a slot more for each of them under the
// memory limit, as on the engine and in Go (spec/runtime/parsing.md#memory-limit), though no check of
// the count need fall while the stack is at its peak. With the library changed to count the child
// stack at the length that a check finds, the difference is another.
func TestTSMemoryHoldsStacksAtTheirPeak(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	g, err := parseTest(codegentest.StackPeakGrammar)
	if err != nil {
		t.Fatal(err)
	}
	in := codegentest.StackPeakInputs()
	script := strings.NewReplacer("INPUT_A", strconv.Quote(in[0]), "INPUT_B", strconv.Quote(in[1])).Replace(stackPeakScript)
	want := codegentest.StackPeakExtra * 8
	for _, c := range []struct {
		name string
		edit *[2]string
	}{{"library", nil}, {"sampled", &stackPeakSampled}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
				code, err := codegentest.GenerateTSBundle(g, o)
				if err != nil || c.edit == nil {
					return code, err
				}
				if n := strings.Count(string(code), c.edit[0]); n != 1 {
					return nil, fmt.Errorf("the generated code has %d copies of %q, want one", n, c.edit[0])
				}
				return []byte(strings.Replace(string(code), c.edit[0], c.edit[1], 1)), nil
			}
			out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, bundle)
			f := strings.Fields(out)
			if len(f) != 2 {
				t.Fatalf("output %q", out)
			}
			more, err1 := strconv.Atoi(f[0])
			less, err2 := strconv.Atoi(f[1])
			if err1 != nil || err2 != nil {
				t.Fatalf("output %q", out)
			}
			if got := more - less; (got == want) != (c.edit == nil) {
				t.Fatalf("memory %d and %d: %d more, want %d (with the mutant, another)", more, less, got, want)
			}
		})
	}
}
