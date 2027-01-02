package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// tsThresholdStream feeds each input a byte at a time and at once, in both position units, and prints
// the number of elements and the final state of each input where the two agree.
const tsThresholdStream = `
import { createStream } from "./parser.ts";

const inputs: string[] = JSON.parse(INPUTS);
const show = (n: unknown): string => JSON.stringify(n, (_, x) => typeof x === "bigint" ? x.toString() + "n" : x);
for (const unit of [0, 1] as const) { // code points, bytes
  for (const s of inputs) {
    const input = new TextEncoder().encode(s);
    const run = (size: number): string => {
      const { stream, error } = createStream({ unit });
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
      return out.length + " " + state + " " + err + " " + out.join("|");
    };
    const whole = run(Math.max(input.length, 1)), slow = run(1);
    console.log(slow === whole ? "same " + whole.split(" ", 2).join(" ") : "differ\n " + slow + "\n " + whole);
  }
}
`

// TestTSThresholdStreamStartBelowTheWindow is TestThresholdStreamStartBelowTheWindow of the engine for
// the TypeScript library: a stream whose start rule is a threshold rule delivers the same after it has
// dropped the input from the start of the parse on as when it holds all of it.
func TestTSThresholdStreamStartBelowTheWindow(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	g, err := parseTest(`rule main = (([a-c] / "é")+ ";" @error("an item"))* #stream $$`)
	if err != nil {
		t.Fatal(err)
	}
	inputs := []string{
		"", "ab;", strings.Repeat("ab;", 6), strings.Repeat("éa;", 9), strings.Repeat("é;", 40), strings.Repeat("ab;", 6) + "?",
		strings.Repeat("a", 20) + ";b;" + strings.Repeat("é", 20) + ";",
	}
	data, _ := json.Marshal(inputs)
	quoted, _ := json.Marshal(string(data))
	script := strings.Replace(tsThresholdStream, "INPUTS", string(quoted), 1)
	got := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle)
	want := strings.Repeat("same 0 done\nsame 1 done\nsame 6 done\nsame 9 done\nsame 40 done\nsame 6 failed\nsame 3 done\n", 2)
	if strings.TrimSpace(got) != strings.TrimSpace(want) {
		t.Errorf("the streams give\n%s\nwant\n%s", got, want)
	}
}
