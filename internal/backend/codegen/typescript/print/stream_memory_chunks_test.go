package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// streamChunkCases are streams whose least memory limit must not depend on how the input is fed: the
// records of the read-size tests, whose keys hold characters of two bytes, a growth whose tables make
// the count the most inside an element, and memoized rules, whose slots cover the window.
var streamChunkCases = []struct{ name, src, in string }{
	{"records", codegentest.ReadSizesStream, codegentest.ReadSizesInput(200)},
	{"growth", codegentest.ReadSizesGrowth, codegentest.ReadSizesGrowthInput},
	{"memo", streamMemoryCases[1].src, streamMemoryCases[1].input(200)},
}

// tsStreamChunks prints, for each position unit, a line of the least memory limits under which the
// stream of the input is done when it is fed in chunks of each size, 0 for the whole input at once.
const tsStreamChunks = `
import { Bytes, CodePoints, createStream, ParseInterruptionError } from "./parser.ts";

const input = new TextEncoder().encode(INPUT);
for (const unit of [CodePoints, Bytes]) {
  const passes = (size: number, memory: number): boolean => {
    const { stream, error } = createStream({ unit, limits: { memory } });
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
  for (const size of [1, 2, 3, 7, 64, 1000, input.length]) {
    let lo = 0, hi = 1 << 30;
    while (lo + 1 < hi) {
      const mid = Math.floor((lo + hi) / 2);
      if (passes(size, mid)) hi = mid; else lo = mid;
    }
    least.push(hi);
  }
  console.log(least.join(" "));
}
`

// streamChunkProblems returns how the least memory limits of the streams of streamChunkCases, with
// their bundles changed by mutate if not nil, depend on the sizes of the chunks.
func streamChunkProblems(t *testing.T, mutate func(string) string) []string {
	t.Helper()
	var bad []string
	for _, c := range streamChunkCases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			if mutate != nil {
				b = []byte(mutate(string(b)))
			}
			return b, err
		}
		quoted, _ := json.Marshal(c.in)
		out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(tsStreamChunks, "INPUT", string(quoted), 1), common.GenOptions{Start: "main"}, gen)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != 2 {
			t.Fatalf("%s: got %q, want a line for each unit", c.name, out)
		}
		for i, unit := range []string{"code points", "bytes"} {
			least := strings.Fields(lines[i])
			if len(least) != 7 {
				t.Fatalf("%s: got %q, want 7 limits", c.name, lines[i])
			}
			for _, l := range least {
				if l != least[0] {
					bad = append(bad, fmt.Sprintf("%s in %s: the least memory limits are %s for chunks of 1, 2, 3, 7, 64, 1000 and all bytes", c.name, unit, lines[i]))
					break
				}
			}
		}
	}
	return bad
}

// TestStreamMemoryIndependentOfChunks checks that the memory limit of a generated TypeScript stream
// decides the same however the caller splits the input into chunks (spec/runtime/parsing.md, Memory
// Limit): the count holds the window up to the furthest position demanded, and a feed observes no
// count.
func TestStreamMemoryIndependentOfChunks(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, bad := range streamChunkProblems(t, nil) {
		t.Error(bad)
	}
}

// TestStreamMemoryChunkMutants is the negative control of TestStreamMemoryIndependentOfChunks.
func TestStreamMemoryChunkMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	for _, m := range []struct{ name, old, new string }{
		// A feed observes the count and starts the interval again.
		{"feed", "      control?.observeSignal();\n", "      if (control !== null) {\n        control.observeNow(p.units);\n        p.unitsCheck = control.unitsCheck();\n      }\n"},
		// The count holds the input fed past the window.
		{"window", "return (this.windowEnd() - this.windowBase) *", "return (this.n - this.windowBase) *"},
		// The slots of the memo cover the input fed.
		{"memo slots", "return Math.max(this.windowEnd(), pos) + 1 + this.gapLen;", "return Math.max(this.n, pos) + 1 + this.gapLen;"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			changed := false
			bad := streamChunkProblems(t, func(src string) string {
				n := strings.Count(src, m.old)
				if n > 1 {
					t.Fatalf("the parser has %d occurrences of %q, want at most 1", n, m.old)
				}
				changed = changed || n == 1
				return strings.Replace(src, m.old, m.new, 1)
			})
			if !changed {
				t.Fatalf("no parser has %q", m.old)
			}
			if len(bad) == 0 {
				t.Error("the least memory limits do not depend on the chunks")
			}
		})
	}
}
