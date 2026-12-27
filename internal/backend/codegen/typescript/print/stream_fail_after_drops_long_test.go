//go:build sxir_long

package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsStreamEnd feeds INPUT to a stream as one final chunk and prints how the feed ended, or what it
// threw.
const tsStreamEnd = `
import { createStream } from "./parser.ts";

const { stream, error } = createStream({ missingTokens: 64 });
if (stream === null) throw error;
try {
  const r = stream.feed(new TextEncoder().encode(INPUT), true);
  console.log("ended " + r.state);
} catch (e) {
  console.log("threw " + (e as Error).name);
}
`

// TestStreamFailsAfterDropsMutant is the negative control of the streams of StreamFailAfterDropsCorpus
// in TestStreamOracleInsertMissingTokens: with a library whose reset cannot go back before the dropped
// insertions, the feed of each stream whose start rule fails after the drops throws, where the
// library fails the stream.
func TestStreamFailsAfterDropsMutant(t *testing.T) {
	t.Parallel()
	edit := mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts",
		Old: "    let i = n - s.dropped;\n    if (i < 0) {\n",
		New: "    let i = n - s.dropped;\n    if (i < 0 && n < 0) {\n"}
	for _, c := range codegentest.StreamFailAfterDropsCorpus() {
		if !c.Fails {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Grammar("main", "element"))
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range c.Inputs {
				quoted, err := json.Marshal(in)
				if err != nil {
					t.Fatal(err)
				}
				script := strings.Replace(tsStreamEnd, "INPUT", string(quoted), 1)
				end := func(mutant bool) string {
					out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
						b, err := codegentest.GenerateTSStreamBundle(g, opts)
						if err != nil || !mutant {
							return b, err
						}
						src, err := edit.Apply(string(b))
						return []byte(src), err
					})
					return strings.TrimSpace(out)
				}
				if got := end(false); got != "ended failed" {
					t.Errorf("the library: %s, want the stream to fail", got)
				}
				if got := end(true); got != "threw TypeError" {
					t.Errorf("the mutant: %s, want a TypeError", got)
				}
			}
		})
	}
}
