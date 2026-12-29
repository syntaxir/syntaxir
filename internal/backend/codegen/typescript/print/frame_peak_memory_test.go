package print_test

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// framePeakGrammar has a frame of one slot for the call of main and for each call of item, whose calls
// follow one another or nest.
const framePeakGrammar = `rule main = xs:item* !.
rule item = "(" v:item? ")" / v:"x"
`

// framePeakLoopGrammar has frames that a repetition opens in calls of a rule without captures of its
// own, which gives them back though it opens no frame itself.
const framePeakLoopGrammar = `rule main = group* !.
rule group = "[" (a:"x" b:group?)* "]"
`

// framePeakStreamGrammar has frames that the #stream repetition opens in the call of the start rule,
// which lasts for the whole stream.
const framePeakStreamGrammar = `@start
rule main = (a:"x" b:";")* #stream !.
`

// framePeakNote is the edit of the library that lets the scripts read the bytes at which the last
// observation of the memory count holds the capture frames, from a variable of the module of the parser
// (framePeakExport): a script leaves the globals of the worker that runs it as they were.
var framePeakNote = [2]string{"k.frames = Math.max(k.frames, this.frameTop);", "k.frames = Math.max(k.frames, this.frameTop);\n    testFramePeak = k.frames;"}

const framePeakExport = "\nexport let testFramePeak = 0;\n"

// framePeakScript and framePeakStreamScript print the peak of the capture frames of the parse of each of
// INPUTS under a memory limit that no parse reaches.
const framePeakScript = `import * as p from "./parser.ts";
for (const s of INPUTS) {
  const { error } = p.parseWithOptions(s, { limits: { memory: 1 << 30 } });
  if (error !== null) throw error;
  console.log(p.testFramePeak);
}
`
const framePeakStreamScript = `import { createStream, testFramePeak } from "./parser.ts";
for (const s of INPUTS) {
  const input = new TextEncoder().encode(s);
  const { stream, error } = createStream({ limits: { memory: 1 << 30 } });
  if (stream === null) throw error;
  for (let i = 0; ; i += 16) {
    const end = Math.min(i + 16, input.length);
    const r = stream.feed(input.subarray(i, end), end === input.length);
    if (r.state === "waiting") continue;
    if (r.state === "failed") throw r.error;
    break;
  }
  console.log(testFramePeak);
}
`

// framePeaks returns the peaks of the capture frames of the parses of inputs, on the stream parser or the
// batch parser of the grammar src, with ts-frame-reuse on or off and the library changed by edits.
func framePeaks(t *testing.T, src string, stream, reuse bool, edits [][2]string, inputs ...string) []int {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	gen, script := codegentest.GenerateTSBundle, framePeakScript
	if stream {
		gen, script = codegentest.GenerateTSStreamBundle, framePeakStreamScript
	}
	bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
		b, err := gen(g, o)
		if err != nil {
			return nil, err
		}
		code := string(b)
		for _, e := range append([][2]string{framePeakNote}, edits...) {
			if n := strings.Count(code, e[0]); n != 1 {
				return nil, fmt.Errorf("the generated code has %d copies of %q, want one", n, e[0])
			}
			code = strings.Replace(code, e[0], e[1], 1)
		}
		return []byte(code + framePeakExport), nil
	}
	opts := common.GenOptions{Start: "main"}
	if !reuse {
		opts.NoOpt = []string{"ts-frame-reuse"}
	}
	quoted, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(script, "INPUTS", string(quoted), 1), opts, bundle)
	var peaks []int
	for _, f := range strings.Fields(out) {
		n, err := strconv.Atoi(f)
		if err != nil {
			t.Fatalf("output %q", out)
		}
		peaks = append(peaks, n)
	}
	if len(peaks) != len(inputs) {
		t.Fatalf("output %q for %d inputs", out, len(inputs))
	}
	return peaks
}

// framePeakProblem returns what the counts of the capture frames break of what
// TestTSFramesCountAtTheirPeak states, or "", with the peaks.
func framePeakProblem(t *testing.T, reuse bool, edits [][2]string) (string, [][]int) {
	t.Helper()
	calls := framePeaks(t, framePeakGrammar, false, reuse, edits,
		"x", strings.Repeat("x", 200), strings.Repeat("(", 20)+strings.Repeat(")", 20), strings.Repeat("(", 50)+strings.Repeat(")", 50))
	loops := framePeaks(t, framePeakLoopGrammar, false, reuse, edits, "[x]", strings.Repeat("[x]", 200), "[xxx]")
	all := [][]int{calls, loops}
	frame := calls[0] / 2 // that of main and that of item
	switch {
	case frame <= 0 || calls[0] != 2*frame:
		return fmt.Sprintf("a call in main counts %d bytes, want two frames of the same size", calls[0]), all
	case calls[1] != calls[0]:
		return fmt.Sprintf("200 calls one after another count %d bytes, one call %d", calls[1], calls[0]), all
	case calls[2] != 22*frame || calls[3] != 52*frame:
		// The calls in the brackets, one that fails in the innermost, and main.
		return fmt.Sprintf("20 and 50 nested calls count %d and %d bytes, want 22 and 52 frames of %d", calls[2], calls[3], frame), all
	case loops[0] <= 0 || loops[1] != loops[0]:
		return fmt.Sprintf("200 calls whose repetitions open a frame count %d bytes, one call %d", loops[1], loops[0]), all
	case loops[2] <= loops[0]:
		return fmt.Sprintf("a call whose repetition opens three frames counts %d bytes, one with one frame %d", loops[2], loops[0]), all
	}
	return "", all
}

// TestTSFramesCountAtTheirPeak checks that the memory count of a generated TypeScript parser holds its
// capture frames as a working stack, at the most in use at once (spec/runtime/parsing.md#memory-limit):
// calls one after another count the frame of one call, nested calls the frames of each level, and the
// frames that a repetition opens are given back by the call that runs it. The counts are the same with
// closed frames reused and not (ts-frame-reuse).
func TestTSFramesCountAtTheirPeak(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	on, peaks := framePeakProblem(t, true, nil)
	if on != "" {
		t.Errorf("with ts-frame-reuse: %s", on)
	}
	off, others := framePeakProblem(t, false, nil)
	if off != "" {
		t.Errorf("without ts-frame-reuse: %s", off)
	}
	if fmt.Sprint(peaks) != fmt.Sprint(others) {
		t.Errorf("the peaks are %v with ts-frame-reuse and %v without", peaks, others)
	}
}

// TestTSStreamFramesCountAtTheirPeak is TestTSFramesCountAtTheirPeak for the frames that a #stream
// repetition opens in the call of the start rule, which each release gives back.
func TestTSStreamFramesCountAtTheirPeak(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	short, long := strings.Repeat("x;", 300), strings.Repeat("x;", 3000)
	on := framePeaks(t, framePeakStreamGrammar, true, true, nil, short, long)
	off := framePeaks(t, framePeakStreamGrammar, true, false, nil, short, long)
	if on[0] <= 0 || on[0] != on[1] {
		t.Errorf("streams of 300 and 3000 elements count frames of %d and %d bytes, want the same", on[0], on[1])
	}
	if fmt.Sprint(on) != fmt.Sprint(off) {
		t.Errorf("the peaks are %v with ts-frame-reuse and %v without", on, off)
	}
	kept := framePeaks(t, framePeakStreamGrammar, true, true, [][2]string{{"    this.rewindFrames(this.frameFloor);\n", ""}}, short, long)
	if kept[0] == kept[1] {
		t.Errorf("a release that keeps the frames of its elements counts the same, %d bytes: the control proves nothing", kept[0])
	}
}

// TestTSFramePeakMutants is the negative control of TestTSFramesCountAtTheirPeak: a library that counts
// each opening of a frame, or that does not record the frames in use before a call gives them back,
// fails it with the setting on and off.
func TestTSFramePeakMutants(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	for _, m := range []struct {
		name string
		edit [2]string
	}{
		{"each opening counts", [2]string{"    this.frameTop = top;\n", ""}},
		{"the peak is not recorded", [2]string{"    if (this.frameTop > this.pk.frames) this.pk.frames = this.frameTop;\n", ""}},
	} {
		for _, reuse := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, reuse %v", m.name, reuse), func(t *testing.T) {
				t.Parallel()
				got, _ := framePeakProblem(t, reuse, [][2]string{m.edit})
				if got == "" {
					t.Fatal("the mutant passes")
				}
				t.Log(got)
			})
		}
	}
}

// framePoolGrammar nests rules whose frames have one, two and seventeen slots.
const framePoolGrammar = `rule main = v:one !.
rule one = "(" a:two? ")"
rule two = "<" a:wide? b:"."? ">"
rule wide = "[" a:one? b:"b"? c:"c"? d:"d"? e:"e"? f:"f"? g:"g"? h:"h"? i:"i"? j:"j"? k:"k"? l:"l"? m:"m"? n:"n"? o:"o"? q:"q"? r:"r"? "]"
`

// framePoolProblem parses 400 nested calls of each rule of framePoolGrammar and returns what the closed
// frames that the parser keeps at the end break of their bounds, or "", with the kept frames of each size.
func framePoolProblem(t *testing.T, edits [][2]string) (string, map[string]int) {
	t.Helper()
	const depth, most = 400, 256
	g, err := parseTest(framePoolGrammar)
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf(`import * as p from "./parser.ts";
const { error } = p.parseWithOptions("(<[".repeat(%d) + "]>)".repeat(%[1]d), { limits: { depth: 10000 } });
if (error !== null) throw error;
const kept: Record<string, number> = {};
p.testFramePool.forEach((fs: unknown[], n: number) => { kept[n] = fs.length; });
console.log(JSON.stringify(kept));
`, depth)
	bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSBundle(g, o)
		if err != nil {
			return nil, err
		}
		code := string(b)
		note := [2]string{"      this.closedFrames[n] = closed;\n", "      this.closedFrames[n] = closed;\n      testFramePool = this.closedFrames;\n"}
		for _, e := range append([][2]string{note}, edits...) {
			if n := strings.Count(code, e[0]); n != 1 {
				return nil, fmt.Errorf("the generated code has %d copies of %q, want one", n, e[0])
			}
			code = strings.Replace(code, e[0], e[1], 1)
		}
		return []byte(code + "\nexport let testFramePool: unknown[][] = [];\n"), nil
	}
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, bundle)
	kept := map[string]int{}
	if err := json.Unmarshal([]byte(out), &kept); err != nil {
		t.Fatalf("output %q: %v", out, err)
	}
	for size, n := range kept {
		if s, err := strconv.Atoi(size); err != nil || s < 1 || s > 16 {
			return fmt.Sprintf("the parser keeps %d frames of %s slots", n, size), kept
		}
		if n > most {
			return fmt.Sprintf("the parser keeps %d frames of %s slots, more than %d", n, size, most), kept
		}
	}
	if kept["1"] != most || kept["2"] != most {
		return fmt.Sprintf("the nesting does not reach the bound of the frames of one and two slots: %v", kept), kept
	}
	return "", kept
}

// TestTSFramePoolIsBounded checks that the closed frames that a TypeScript parser keeps for reuse, which
// the memory count leaves out (design record 066), stay within their constant bound for each size by
// itself when frames of several sizes nest deeper than it, and that wide frames are not kept. Without
// either bound the check fails.
func TestTSFramePoolIsBounded(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	if got, kept := framePoolProblem(t, nil); got != "" {
		t.Errorf("%s (kept %v)", got, kept)
	}
	for _, e := range [][2]string{
		{"    if (closed.length < maxClosedFrames) {\n", "    if (true) {\n"},
		{"    if (n === 0 || n > maxClosedSlots) {\n", "    if (n === 0) {\n"},
	} {
		got, _ := framePoolProblem(t, [][2]string{e})
		if got == "" {
			t.Errorf("a library without the bound %q passes", strings.TrimSpace(e[0]))
		}
		t.Log(got)
	}
}
