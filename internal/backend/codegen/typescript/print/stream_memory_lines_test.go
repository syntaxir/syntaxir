package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamLineSteps feeds streams of 1000, 2000 and 4000 lines to a stream under a memory limit,
// each as one chunk, and counts the line starts that the count of the window reads (windowBytes). It
// prints the problems, or "ok".
const tsStreamLineSteps = `
import { createStream } from "./parser.ts";

const problems: string[] = [];
for (const lines of [1000, 2000, 4000]) {
  const input = new TextEncoder().encode("a=1;\nb;\n".repeat(lines / 2));
  const { stream, error } = createStream({ limits: { memory: 1 << 30 }, diagnosticLimit: 10 });
  if (stream === null) throw error;
  const p = (stream as any).p;
  let checks = 0, reads = 0, found = 0;
  const count = p.windowBytes.bind(p);
  p.windowBytes = () => {
    const starts = p.nlStarts;
    found = Math.max(found, starts.length);
    p.nlStarts = new Proxy(starts, {
      get(t: any, k: any) {
        if (typeof k === "string" && /^[0-9]+$/.test(k)) reads++;
        return t[k];
      },
    });
    checks++;
    try {
      return count();
    } finally {
      p.nlStarts = starts;
    }
  };
  const r = stream.feed(input, true) as any;
  if (r.state !== "done") throw r.error;
  if (checks < lines / 4 || found < lines / 4) problems.push(lines + " lines: only " + checks + " checks and " + found + " line starts");
  if (reads > 2 * (checks + lines)) problems.push(lines + " lines: " + checks + " checks read " + reads + " line starts");
}
console.log(problems.length === 0 ? "ok" : problems.join("\n"));
`

// TestStreamMemoryLineSteps checks on a generated TypeScript stream that the memory count does not
// read again, at each check, the line starts before the last commit point: over all the checks of an
// input, it reads each start a constant number of times. The mutant counts from the first start.
func TestStreamMemoryLineSteps(t *testing.T) {
	t.Parallel()
	g, err := parseTest(streamChunkCases[3].src)
	if err != nil {
		t.Fatal(err)
	}
	run := func(mutant bool) string {
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			if !mutant {
				return b, err
			}
			return []byte(replaceOnce(t, string(b), "const lines = starts.length - this.floorLines;\n",
				"const lines = starts.length - this.floorLines;\n    this.floorLines = 0;\n")), err
		}
		return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, tsStreamLineSteps, common.GenOptions{Start: "main"}, gen))
	}
	if out := run(false); out != "ok" {
		t.Error(out)
	}
	if out := run(true); out == "ok" {
		t.Error("the mutant passes")
	} else {
		t.Log(out)
	}
}

// replaceOnce replaces the one occurrence of old in the generated source src with new.
func replaceOnce(t *testing.T, src, old, new string) string {
	t.Helper()
	if n := strings.Count(src, old); n != 1 {
		t.Fatalf("the parser has %d occurrences of %q, want 1", n, old)
	}
	return strings.Replace(src, old, new, 1)
}
