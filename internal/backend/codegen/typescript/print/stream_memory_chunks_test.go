package print_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// streamChunkCases are streams whose least memory limit must not depend on how the input is fed: the
// records of the read-size tests, whose keys hold characters of two bytes, a growth whose tables make
// the count the most inside an element, memoized rules, whose slots cover the window, and recovered
// errors on many lines, whose line starts the stream finds, and a last element of one long run, whose
// window makes the count the most at the end of the input.
var streamChunkCases = []struct{ name, src, in string }{
	{"records", codegentest.ReadSizesStream, codegentest.ReadSizesInput(200)},
	{"growth", codegentest.ReadSizesGrowth, codegentest.ReadSizesGrowthInput},
	{"memo", streamMemoryCases[1].src, streamMemoryCases[1].input(200)},
	{"lines", `@start
rule main = stmt* #stream !.
rule stmt = ([a-z]+ "=" [0-9]+ ";" "\n") #recover(skip=[^;]* ";" "\n")
`, strings.Repeat("a=1;\nb;\n", 200)},
	{"run", `@start
rule main = item* #stream !.
rule item = [a-z]+ ";"
`, strings.Repeat("ab;", 50) + strings.Repeat("x", 3000) + ";"},
}

// tsStreamChunks prints, for each position unit and for a stream that ends at the end of its input and
// one that the Input limit ends at the last unit, a line of the least memory limits under which the
// stream ends so when it is fed in chunks of each size, the last of them the whole input.
const tsStreamChunks = `
import { Bytes, CodePoints, createStream, ParseInterruptionError } from "./parser.ts";

const input = new TextEncoder().encode(INPUT);
for (const unit of [CodePoints, Bytes]) for (const limited of [false, true]) {
  const units = unit === Bytes ? input.length : [...INPUT].length;
  const passes = (size: number, memory: number): boolean => {
    const { stream, error } = createStream({ unit, limits: limited ? { memory, input: units - 1 } : { memory } });
    if (stream === null) throw error;
    for (let i = 0; ; i += size) {
      const end = Math.min(i + size, input.length);
      const r = stream.feed(input.subarray(i, end), end === input.length);
      if (r.state === "waiting") continue;
      if (r.state === "done" && !limited) return true;
      if (limited && r.error instanceof ParseInterruptionError && r.error.kind === "input-limit") return true;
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

// streamChunkEnds names the lines of tsStreamChunks.
var streamChunkEnds = []string{"code points", "code points, past the Input limit", "bytes", "bytes, past the Input limit"}

// streamChunkProblems returns how the least memory limits of the streams of streamChunkCases, with
// their bundles changed by mutate if not nil, depend on the sizes of the chunks, and the limits of the
// smallest chunks by the name of the case and the line.
func streamChunkProblems(t *testing.T, mutate func(string) string) ([]string, map[string]int) {
	t.Helper()
	var bad []string
	first := map[string]int{}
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
		out := codegentest.RunTSGrammarScriptBundle(t, g, strings.ReplaceAll(tsStreamChunks, "INPUT", string(quoted)), common.GenOptions{Start: "main"}, gen)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if len(lines) != len(streamChunkEnds) {
			t.Fatalf("%s: got %q, want %d lines", c.name, out, len(streamChunkEnds))
		}
		for i, unit := range streamChunkEnds {
			least := strings.Fields(lines[i])
			if len(least) != 7 {
				t.Fatalf("%s: got %q, want 7 limits", c.name, lines[i])
			}
			n, err := strconv.Atoi(least[0])
			if err != nil {
				t.Fatal(err)
			}
			first[c.name+" in "+unit] = n
			for _, l := range least {
				if l != least[0] {
					bad = append(bad, fmt.Sprintf("%s in %s: the least memory limits are %s for chunks of 1, 2, 3, 7, 64, 1000 and all bytes", c.name, unit, lines[i]))
					break
				}
			}
		}
	}
	return bad, first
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
	problems, _ := streamChunkProblems(t, nil)
	for _, bad := range problems {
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
		// The count holds every line start that the buffer holds.
		{"line starts", "! <= this.lineFloor) this.floorLines++;", "! < 0) this.floorLines++;"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			changed := false
			bad, _ := streamChunkProblems(t, func(src string) string {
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

// TestStreamMemoryAtInputLimit checks that a generated TypeScript stream observes the memory count
// before the demand that the Input limit ends (spec/runtime/parsing.md, Checks and Interruptions): a
// stream without that check ends with the Input limit under less memory in one of the cases.
func TestStreamMemoryAtInputLimit(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	const check = "      this.endUnits(false);\n      throw"
	_, want := streamChunkProblems(t, nil)
	_, got := streamChunkProblems(t, func(src string) string {
		if n := strings.Count(src, check); n != 1 {
			t.Fatalf("the parser has %d occurrences of %q, want 1", n, check)
		}
		return strings.Replace(src, check, "      throw", 1)
	})
	less := false
	for name, n := range want {
		switch {
		case got[name] > n || got[name] < n && !strings.HasSuffix(name, "past the Input limit"):
			t.Errorf("%s: the least memory limit without the check is %d, with it %d", name, got[name], n)
		case got[name] < n:
			less = true
		}
	}
	if !less {
		t.Errorf("no stream ends with the Input limit under less memory without the check: %v", want)
	}
}
