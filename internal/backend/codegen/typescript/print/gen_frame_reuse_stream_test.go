package print_test

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// frameStreamGrammar is a stream whose start rule makes captures before and after its repetition and whose
// elements are rules with nested capture frames of one size: every release of a stream happens inside the
// start rule's call, between captures of its frame.
const frameStreamGrammar = `@start
rule main = h:head items:pair* #stream t:tail $$
rule head = a:"h" b:"i"?
rule tail = a:"t" b:"u"?
rule pair = a:item b:box
rule item = "x" (y:sub)? => $y
rule box = x:"x" s:sub? => $x
rule sub = p:"p" q:"q"? => $p
`

var frameStreamInputs = []string{"ht", "hixxt", "hxpqxpxxpxpqxptu", "hixpxpqxxpqxxpxptu", "hxpqxpqxpqxpqt", "hxpx"}

// tsFrameStream feeds each input in chunks of each size and prints, for each, the elements as text with
// their fields and the final state and error.
const tsFrameStream = `
import { createStream } from "./parser.ts";

const inputs: string[] = JSON.parse(INPUTS);
const show = (n: unknown): string => JSON.stringify(n, (_, x) => typeof x === "bigint" ? x.toString() + "n" : x);
for (const s of inputs) {
  const input = new TextEncoder().encode(s);
  for (const size of [1, 3, Math.max(input.length, 1)]) {
    const { stream, error } = createStream();
    if (stream === null) throw error;
    const out: string[] = [];
    let state = "waiting", err = "";
    for (let i = 0; state === "waiting"; ) {
      const end = Math.min(i + size, input.length);
      const r = stream.feed(input.subarray(i, end), end === input.length);
      for (const e of r.elements) out.push(show(e));
      i = end;
      state = r.state;
      err = String(r.error);
    }
    console.log(size + " " + state + " " + err + " " + out.join("|"));
  }
}
`

// TestFrameReuseStream runs the stack of frames in a stream parse, where the start rule's call stays active
// over every release of the trail and of the frames, with the checks of the debug library of
// TestFrameReuseDetectsLeaks: the elements and the end are those of the library as it is, and they differ if a
// frame is given back while it is current, with its trail entries or before its value is made.
func TestFrameReuseStream(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	g, err := parseTest(frameStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(frameStreamInputs)
	quoted, _ := json.Marshal(string(data))
	script := strings.NewReplacer("INPUTS", string(quoted)).Replace(tsFrameStream)
	run := func(mutate func(string) string) string {
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			return []byte(mutate(string(b))), err
		}
		return codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, gen)
	}
	var checked atomic.Bool
	want := run(func(s string) string { return s })
	if strings.Contains(want, "Error") && strings.Contains(want, "internal") {
		t.Fatalf("the stream fails:\n%s", want)
	}
	got := run(func(s string) string {
		out := frameChecks(s)
		if out != s {
			checked.Store(true)
		}
		return out
	})
	if !checked.Load() {
		t.Fatal("the library has no rewindFrames to check: the control proves nothing")
	}
	if got != want {
		t.Fatalf("a frame is given back while in use in a stream:\n%s\nwant\n%s", got, want)
	}
	for _, m := range frameMutants {
		if !m.debug {
			continue
		}
		var found atomic.Bool
		out := run(func(s string) string {
			c := frameChecks(s)
			r := strings.ReplaceAll(c, m.old, m.new)
			if r != c {
				found.Store(true)
			}
			return r
		})
		if !found.Load() {
			t.Errorf("%s: the generated code has no text to change", m.name)
		} else if out == want {
			t.Errorf("%s: the stream still gives its results", m.name)
		}
	}
}
