package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamReadSizes prints, for each position unit, the least memory limit under which the stream of
// INPUT is done when it is fed in chunks of each size of sizes and whole, one line per unit.
const tsStreamReadSizes = `
import { createStream, ParseInterruptionError, CodePoints, Bytes } from "./parser.ts";

const input = new TextEncoder().encode(INPUT);
const sizes = [1, 2, 3, 7, 64, 1000, input.length];
const passes = (unit: 0 | 1, size: number, memory: number): boolean => {
  const { stream, error } = createStream({ limits: { memory }, unit });
  if (stream === null) throw error;
  for (let i = 0; ; i += size) {
    const end = Math.min(i + size, input.length);
    const r = stream.feed(input.subarray(i, end), end === input.length);
    if (r.state === "waiting") continue;
    if (r.state === "done") return true;
    if (r.error instanceof ParseInterruptionError && r.error.kind === "memory-limit") return false;
    throw r.error;
  }
};
for (const unit of [CodePoints, Bytes]) {
  const least: number[] = [];
  for (const size of sizes) {
    let lo = 0, hi = 1 << 30;
    while (lo + 1 < hi) {
      const mid = Math.floor((lo + hi) / 2);
      if (passes(unit, size, mid)) hi = mid; else lo = mid;
    }
    least.push(hi);
  }
  console.log(least.join(" "));
}
`

// streamReadSizesOutput returns the least memory limits of tsStreamReadSizes for the stream of
// codegentest.ReadSizesStream, with its bundle changed by mutate if not nil, one line per unit.
func streamReadSizesOutput(t *testing.T, mutate func(string) string) []string {
	t.Helper()
	g, err := parseTest(codegentest.ReadSizesStream)
	if err != nil {
		t.Fatal(err)
	}
	gen := codegentest.GenerateTSStreamBundle
	if mutate != nil {
		gen = func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			return []byte(mutate(string(b))), err
		}
	}
	quoted, _ := json.Marshal(codegentest.ReadSizesInput(300))
	script := strings.Replace(tsStreamReadSizes, "INPUT", string(quoted), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, gen)
	return strings.Split(strings.TrimSpace(out), "\n")
}

// readSizesDiffer returns the lines of least limits whose limits are not all the same.
func readSizesDiffer(lines []string) []string {
	var bad []string
	for _, l := range lines {
		f := strings.Fields(l)
		for _, x := range f[1:] {
			if x != f[0] {
				bad = append(bad, l)
				break
			}
		}
	}
	return bad
}

// TestStreamMemoryReadSizes checks that the Memory decision of a TypeScript stream does not depend on
// how the caller splits its input into chunks (spec/runtime/parsing.md, Memory Limit): the count holds
// the window up to the furthest demanded position, not the chunks fed beyond it, so the least memory
// limit under which the stream is done is the same for chunks of 1, 2, 3, 7, 64 and 1000 bytes and for
// the whole input, in both position units.
func TestStreamMemoryReadSizes(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	lines := streamReadSizesOutput(t, nil)
	if len(lines) != 2 {
		t.Fatalf("output %q", lines)
	}
	if bad := readSizesDiffer(lines); len(bad) > 0 {
		t.Errorf("the least memory limits differ by chunk size (1, 2, 3, 7, 64, 1000, whole):\n%s", strings.Join(bad, "\n"))
	}
}

// TestStreamMemoryReadSizesMutants is the negative control of TestStreamMemoryReadSizes: a count or a
// discard that weighs the input fed rather than the input demanded depends on the chunk sizes.
func TestStreamMemoryReadSizesMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, m := range []struct{ name, old, new string }{
		{"window of the input fed", "return Math.max(this.base, Math.min(this.d, this.n));", "return this.n;"},
		{"discard by the input fed", "if (k <= 0 || 2 * k < this.windowEnd() - this.base) return;", "if (k <= 0 || 2 * k < have) return;"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			lines := streamReadSizesOutput(t, func(src string) string {
				if n := strings.Count(src, m.old); n != 1 {
					t.Fatalf("the parser has %d occurrences of %q, want 1", n, m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			})
			if len(readSizesDiffer(lines)) == 0 {
				t.Errorf("the mutant decides the same at every chunk size:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}
