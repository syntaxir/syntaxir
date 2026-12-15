package print_test

import (
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TestTriviaGuardsAtTheStreamLimitTS checks the guards whose skips have events to count before the
// guard reads (codegentest.StreamLimitCases) in generated TypeScript streams under the default limit,
// which rises with each read, as TestTriviaGuardsAtTheStreamLimit of the engines does: the skip checks
// the counter before each read with the units its evaluation has counted by then (flow.skipCheck), so
// the stream of the default build ends each input of each case, fed one byte at a time and at once, as
// the stream without the guards does, and the stream that crosses the position whose default passes
// the floor ends the parse with the compute limit.
func TestTriviaGuardsAtTheStreamLimitTS(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	for _, c := range codegentest.StreamLimitCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Grammar)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.NewReplacer("RUNS", c.RunsJSON(), "CROSSING", strconv.Itoa(c.Crossing),
				"PREFIX", strconv.Quote(c.Prefix), "REPEAT", strconv.Quote(c.Repeat), "SUFFIX", strconv.Quote(c.Suffix)).Replace(tsTriviaStreamLimit)
			var runs [2]string
			for k, o := range []common.GenOptions{{Start: "main"}, {Start: "main", NoOpt: []string{c.Guards}}} {
				var has bool
				gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
					b, err := codegentest.GenerateTSStreamBundle(g, o)
					has = strings.Contains(string(b), "p.skipCheck(")
					return b, err
				}
				runs[k] = codegentest.RunTSGrammarScriptBundle(t, g, script, o, gen)
				if want := k == 0; has != want {
					t.Fatalf("the stream of %v calls skipCheck: %t, want %t", o.NoOpt, has, want)
				}
			}
			if !strings.Contains(runs[1], "crossing ends with the compute limit") {
				t.Errorf("the stream that crosses the position whose default passes the floor does not end the parse without the guards:\n%s", runs[1])
			}
			if runs[0] != runs[1] {
				t.Errorf("the stream differs from the stream without the guards at the stream limit\n on  %s\n off %s", runs[0], runs[1])
			}
		})
	}
}

// tsTriviaStreamLimit feeds each input in chunks of one byte and at once and prints the elements, the
// final state and the error of each.
const tsTriviaStreamLimit = `
import { createStream, ParseInterruptionError } from "./parser.ts";

for (const n of RUNS) {
  const input = new TextEncoder().encode(PREFIX + REPEAT.repeat(n) + SUFFIX);
  for (const size of [1, input.length]) {
    const { stream, error } = createStream();
    if (stream === null) throw error;
    let elements = 0, state = "waiting", err: unknown = null;
    for (let i = 0; state === "waiting"; ) {
      const end = Math.min(i + size, input.length);
      const r = stream.feed(input.subarray(i, end), end === input.length);
      elements += r.elements.length;
      i = end;
      state = r.state;
      err = r.error;
    }
    let res = String(err);
    if (err instanceof ParseInterruptionError) res = err.kind + " limit " + err.limit + " used " + err.used;
    console.log(n + " chunk " + size + ": " + elements + " elements, " + state + " " + res);
    if (n === CROSSING && err instanceof ParseInterruptionError && err.kind === "compute-limit") console.log("crossing ends with the compute limit");
  }
}
`
