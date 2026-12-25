package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// tsFoldFailure parses each of INPUTS and prints the span of the result or the error, as
// enginetest.SpanLines does.
const tsFoldFailure = `
import { parse } from "./parser.ts";
for (const s of INPUTS as string[]) {
  const r = parse(s);
  console.log(r.error !== null ? "error " + r.error.message : "ok " + r.node.start + " " + r.node.end);
}
`

// tsFoldFailureStream feeds each of INPUTS to a stream one byte at a time and prints the spans of the
// elements and the error, as enginetest.StreamSpanLines does.
const tsFoldFailureStream = `
import { createStream } from "./parser.ts";
for (const s of INPUTS as string[]) {
  const input = new TextEncoder().encode(s);
  const { stream, error } = createStream({ expectations: true });
  if (stream === null) throw error;
  const spans: string[] = [];
  for (let i = 0; ; i++) {
    const end = Math.min(i + 1, input.length);
    const r = stream.feed(input.subarray(i, end), end === input.length);
    for (const n of r.elements) spans.push(n.start + "-" + n.end);
    if (r.state === "waiting") continue;
    console.log("[" + spans.join(",") + "] " + (r.state === "failed" ? (r.error as Error).message : "<nil>"));
    break;
  }
}
`

// TestIgnoreCaseFailureGeneratedTS checks that the generated TypeScript parser agrees with the engine (the
// closure backend, and the stream parser for a stream) where a case-insensitive literal fails after matching
// a part of its text, as TestIgnoreCaseFailureGeneratedGo checks of the generated Go parser, with and without
// block units: the accepted spans, the farthest position and the expected sets of the errors, in a parse and
// in a stream that the input reaches one byte at a time.
func TestIgnoreCaseFailureGeneratedTS(t *testing.T) {
	t.Parallel()
	quoted, err := json.Marshal(codegentest.FoldFailureInputs)
	if err != nil {
		t.Fatal(err)
	}
	inputs := strings.NewReplacer("INPUTS", string(quoted))
	want := enginetest.SpanLines(t, codegentest.FoldFailureGrammar, codegentest.FoldFailureInputs)
	wantStream := enginetest.StreamSpanLines(t, codegentest.FoldFailureStreamGrammar, codegentest.FoldFailureInputs)
	parse, err := parseTest(codegentest.FoldFailureGrammar)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := parseTest(codegentest.FoldFailureStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		opt  map[string]int
	}{{"default", nil}, {"block units", blockUnitsOn}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := codegentest.RunTSGrammarScriptWith(t, parse, inputs.Replace(tsFoldFailure), common.GenOptions{Start: "main", Opt: c.opt}); got != want {
				t.Errorf("parse: got\n%s\nwant\n%s", got, want)
			}
			got := codegentest.RunTSGrammarScriptBundle(t, stream, inputs.Replace(tsFoldFailureStream), common.GenOptions{Start: "main", Expectations: true, Opt: c.opt}, codegentest.GenerateTSStreamBundle)
			if got != wantStream {
				t.Errorf("stream: got\n%s\nwant\n%s", got, wantStream)
			}
		})
	}
}
