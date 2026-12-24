package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamReadSizes finds, for each position unit, each kind of stream and each chunk size, the least
// memory limit under which the stream of INPUT fed in chunks of that size is done, and prints a line
// per unit and kind with the least limits in the order of the sizes, the last of which feeds the whole
// input as one final chunk.
const tsStreamReadSizes = `
import { createStream, createStreamValue, ParseInterruptionError, Bytes, CodePoints } from "./parser.ts";

const input = new TextEncoder().encode(INPUT);
const sizes = [1, 2, 3, 7, 64, input.length];
const kinds: [string, (o: any) => { stream: any; error: Error | null }][] = [["stream", createStream], ["stream-value", createStreamValue]];
for (const [uname, unit] of [["bytes", Bytes], ["code points", CodePoints]] as const) {
  for (const [kname, create] of kinds) {
    const passes = (size: number, memory: number): boolean => {
      const { stream, error } = create({ unit, limits: { memory } });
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
    const least: number[] = [];
    for (const size of sizes) {
      let lo = 0, hi = 1 << 30;
      if (!passes(size, hi)) throw new Error("the stream does not pass the largest limit");
      while (lo + 1 < hi) {
        const mid = Math.floor((lo + hi) / 2);
        if (passes(size, mid)) hi = mid; else lo = mid;
      }
      least.push(hi);
    }
    console.log(uname + ", " + kname + ": " + least.join(" "));
  }
}
`

// streamReadSizesLines runs tsStreamReadSizes on codegentest.ReadSizesStream, with its bundle changed
// by mutate if not nil, and returns its lines.
func streamReadSizesLines(t *testing.T, mutate func(string) string) []string {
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
	quoted, _ := json.Marshal(codegentest.ReadSizesInput(600))
	script := strings.Replace(tsStreamReadSizes, "INPUT", string(quoted), 1)
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Types: true}, gen)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 {
		t.Fatalf("output %q", out)
	}
	return lines
}

// readSizesDiffer returns the lines whose least limits differ between the chunk sizes.
func readSizesDiffer(lines []string) []string {
	var bad []string
	for _, l := range lines {
		_, least, _ := strings.Cut(l, ": ")
		f := strings.Fields(least)
		for _, x := range f[1:] {
			if x != f[0] {
				bad = append(bad, l)
				break
			}
		}
	}
	return bad
}

// TestStreamMemoryDecisionIndependentOfChunks checks on generated TypeScript streams what
// TestMemoryDecisionIndependentOfReadSizes checks on the engine's and the Go library's: the memory
// count follows the window of the input up to the furthest position demanded, and the buffer is
// compacted by that window, so the least memory limit that a stream passes is the same whether the
// caller feeds a byte, a few bytes or the whole input per chunk (spec/runtime/parsing.md, Memory
// Limit), in both position units, for a stream of Nodes and of typed values.
func TestStreamMemoryDecisionIndependentOfChunks(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	lines := streamReadSizesLines(t, nil)
	if bad := readSizesDiffer(lines); len(bad) > 0 {
		t.Errorf("least memory limits per chunk size (1, 2, 3, 7, 64, whole):\n%s", strings.Join(bad, "\n"))
	}
	t.Logf("%s", strings.Join(lines, "\n"))
}

// TestStreamMemoryDecisionIndependentOfChunksMutants is the negative control of
// TestStreamMemoryDecisionIndependentOfChunks: a stream whose count or compaction follows the input fed
// instead of the window decides by the chunks.
func TestStreamMemoryDecisionIndependentOfChunksMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, m := range []struct{ name, old, new string }{
		// The count holds the input fed, read-ahead included.
		{"window", "return Math.max(Math.min(this.demand, this.n), this.base);", "return this.n;"},
		// The compaction waits for half of the input fed instead of half of the window.
		{"compaction", "if (k <= 0 || 2 * k < this.window() - this.base) return;", "if (k <= 0 || 2 * k < have) return;"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			lines := streamReadSizesLines(t, func(src string) string {
				if n := strings.Count(src, m.old); n != 1 {
					t.Fatalf("the parser has %d occurrences of %q, want 1", n, m.old)
				}
				return strings.Replace(src, m.old, m.new, 1)
			})
			if len(readSizesDiffer(lines)) == 0 {
				t.Errorf("the mutant decides the same for every chunk size:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}
