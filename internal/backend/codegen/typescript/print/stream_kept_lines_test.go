package print_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// tsStreamKeptLines parses each of INPUTS in both units, as a batch and as a stream fed 1, 3 and all
// bytes at a time, and prints a line for each disagreement: with the line starts KEPT that the stream
// keeps below its base, between the splits, with the batch error, or with the memory count, which
// holds lineStartBytes for each line start of the window and below the base, at the first commit
// and at the end, and for one more line start of the window.
const tsStreamKeptLines = `
import { createStream, parse, CodePoints, Bytes } from "./parser.ts";

const inputs: string[] = INPUTS;
const kept: number[][] = KEPT;
inputs.forEach((s, i) => {
  const bytes = new TextEncoder().encode(s);
  [CodePoints, Bytes].forEach((unit, u) => {
    const want = parse(bytes, unit).error as any;
    if (want === null || want.line === undefined) {
      console.log("input " + i + " unit " + u + ": batch error " + want);
      return;
    }
    for (const size of [1, 3, bytes.length]) {
      const where = "input " + i + " unit " + u + " size " + size + ": ";
      const { stream, error } = createStream({ unit, limits: { memory: 2 ** 40 } });
      if (stream === null) throw error;
      const p = (stream as any).p;
      let calls = 0, low = -1;
      const keepLow = p.keepLow.bind(p);
      p.keepLow = () => {
        keepLow();
        calls++;
        low = p.low.length;
        const held = p.heldBytes() - Object.getPrototypeOf(Object.getPrototypeOf(p)).heldBytes.call(p);
        if (held !== 8 * (p.nlStarts.length + p.low.length)) console.log(where + (p.nlStarts.length + p.low.length) + " line starts counted as " + held + " bytes");
      };
      let r: any;
      for (let at = 0; ; at += size) {
        r = stream.feed(bytes.subarray(at, at + size), at + size >= bytes.length);
        if (r.state !== "waiting") break;
      }
      const held = p.heldBytes() - Object.getPrototypeOf(Object.getPrototypeOf(p)).heldBytes.call(p);
      p.nlStarts.push(bytes.length);
      if (p.heldBytes() - Object.getPrototypeOf(Object.getPrototypeOf(p)).heldBytes.call(p) !== held + 8) console.log(where + "a line start of the window adds no 8 bytes to the memory count");
      p.nlStarts.pop();
      if (held !== 8 * (p.nlStarts.length + p.low.length)) console.log(where + "at the end " + (p.nlStarts.length + p.low.length) + " line starts counted as " + held + " bytes");
      const got = r.error as any;
      if (r.state !== "failed" || got === null || got.line === undefined) console.log(where + "stream outcome " + r.state + " " + got);
      else if (got.pos !== want.pos || got.line !== want.line || got.col !== want.col) console.log(where + "stream error at " + got.pos + ":" + got.line + ":" + got.col + ", batch at " + want.pos + ":" + want.line + ":" + want.col);
      else if (calls !== 1) console.log(where + calls + " first commits");
      else if (low !== kept[i]![u]) console.log(where + "the stream keeps " + low + " line starts below its base, want " + kept[i]![u]);
    }
  });
});
console.log("done");
`

// TestStreamKeptLineStartsStreams checks on generated TypeScript streams what TestStreamKeptLineStarts
// checks on the engine's: the line starts that a stream keeps below its base number those of
// StreamFarthestCases, the same however the chunks split the input, the memory count holds
// lineStartBytes for each line start that the stream keeps, and the error is that of the batch parse.
func TestStreamKeptLineStartsStreams(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.StreamFarthestCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			inputs, _ := json.Marshal(c.Inputs)
			kept, _ := json.Marshal(c.Kept)
			script := strings.NewReplacer("INPUTS", string(inputs), "KEPT", string(kept)).Replace(tsStreamKeptLines)
			if out := strings.TrimRight(codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle), "\r\n"); out != "done" {
				t.Error(out)
			}
		})
	}
}

// TestStreamLineBelowUnkeptStreams checks that on generated TypeScript streams the line of a position
// below the base that the stream did not keep is an internal error, before the first commit and past
// lowTo, while the positions it kept have the line and column of the batch parse.
func TestStreamLineBelowUnkeptStreams(t *testing.T) {
	t.Parallel()
	c := codegentest.StreamFarthestCases[0]
	g, err := parseTest(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal(c.Inputs[0])
	script := strings.ReplaceAll(`
import { createStream, Bytes } from "./parser.ts";

const thrown = (p: any, pos: number): string => {
  try {
    p.lineBelow(pos);
  } catch (e) {
    return (e as Error).message;
  }
  return "";
};
const bytes = new TextEncoder().encode(INPUT);
const { stream, error } = createStream({ unit: Bytes });
if (stream === null) throw error;
const p = (stream as any).p;
console.log(thrown(p, 1));
for (let at = 0; at < bytes.length; at++) {
  if (stream.feed(bytes.subarray(at, at + 1), at + 1 === bytes.length).state !== "waiting") break;
}
let lines = "";
for (let pos = 0; pos <= p.lowTo; pos++) {
  if (pos !== p.farPos) lines += p.lineBelow(pos) + ":" + p.errorCol + " ";
}
console.log(lines.trim());
console.log(p.lowTo + 1 === p.farPos ? "far" : thrown(p, p.lowTo + 1));
console.log(p.base > p.lowTo + 1 ? "discarded" : "kept " + p.base);
`, "INPUT", string(input))
	out := strings.Split(strings.TrimRight(codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle), "\r\n"), "\n")
	if len(out) != 4 {
		t.Fatalf("output %q", out)
	}
	if !strings.Contains(out[0], "internal error: the line of position 1 below the stream's base 0") {
		t.Errorf("before the first commit: %q", out[0])
	}
	var want []string
	text := c.Inputs[0]
	line, col := 1, 1
	for pos := 0; pos < len(text); pos++ {
		want = append(want, strconv.Itoa(line)+":"+strconv.Itoa(col))
		if text[pos] == '\n' {
			line, col = line+1, 1
		} else {
			col++
		}
	}
	if fields := strings.Fields(out[1]); len(fields) == 0 || strings.Join(fields, " ") != strings.Join(want[:len(fields)], " ") {
		t.Errorf("the lines and columns below lowTo are %q, want a prefix of %q", out[1], want)
	}
	if !strings.Contains(out[2], "internal error: the line of position") {
		t.Errorf("past lowTo: %q", out[2])
	}
	if out[3] != "discarded" {
		t.Errorf("the stream did not discard the input past lowTo: %q", out[3])
	}
}
