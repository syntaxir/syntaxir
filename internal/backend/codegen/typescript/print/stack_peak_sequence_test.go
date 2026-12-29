package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The grammars of TestTSStacksCountOneCallAsMany, whose start rule drops the values of the calls of a
// rule that follow one another: an Operators Rule, which pushes the trail; a left recursion, which grows;
// and a recovery inside an optional that fails, which isolates the errors and drops them.
const (
	sequenceOperators = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = #operators {\n  operand n\n  level { infix left \"+\" => $lhs }\n}\nrule n = d:[0-9]+ => $d\n"
	sequenceRecursion = "@start\nrule main = (-u)* !.\nrule u = e \";\"\nrule e = e \"+\" n / f\nrule f = e \"-\" n / n\nrule n = [0-9]\n"
	sequenceRecovery  = "@start\nrule main = (-u)* !.\nrule u = (r \"?\") \";\" / \"a\" \"x\" \";\"\nrule r = (\"a\" \"b\") #recover(skip=[^;]*)\n"
	// sequenceStream grows a left recursion in each element of a #stream repetition.
	sequenceStream = "@start\nrule main = (-row)* #stream !.\nrule row = e \";\"\nrule e = e \"+\" n / n\nrule n = [0-9]\n"
)

// sequenceNote is the edit of the library that lets the scripts read the peaks of the stacks of the last
// parser made.
var sequenceNote = [2]string{"  pk = new StackPeaks();", "  pk: StackPeaks = ((globalThis as any).peaks = new StackPeaks());"}

// sequenceNoRecord is the negative control: a library that cuts its stacks without recording their length.
var sequenceNoRecord = [2]string{"return l > peak ? l : peak;", "return peak;"}

// sequencePeaks returns the peaks of the stacks of each parse that script prints, a JSON object a line, on
// the parser that gen makes of src with its library changed by sequenceNote and edits.
func sequencePeaks(t *testing.T, src, script string, gen func(*ast.Grammar, common.GenOptions) ([]byte, error), edits ...[2]string) []map[string]int {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
		b, err := gen(g, o)
		if err != nil {
			return nil, err
		}
		code := string(b)
		for _, e := range append([][2]string{sequenceNote}, edits...) {
			if n := strings.Count(code, e[0]); n != 1 {
				return nil, fmt.Errorf("the generated code has %d copies of %q, want one", n, e[0])
			}
			code = strings.Replace(code, e[0], e[1], 1)
		}
		return []byte(code), nil
	}
	var peaks []map[string]int
	for _, line := range strings.Split(strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, bundle)), "\n") {
		p := map[string]int{}
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			t.Fatalf("output %q: %v", line, err)
		}
		peaks = append(peaks, p)
	}
	return peaks
}

// TestTSStacksCountOneCallAsMany is TestGeneratedStacksCountOneCallAsMany of generated Go for generated
// TypeScript: each stack that a call takes into use holds the same after one call as after twenty that
// follow one another, and a library that cuts its stacks without recording their length fails it.
func TestTSStacksCountOneCallAsMany(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	for _, c := range []struct {
		name, grammar, unit string
		stacks              []string
	}{
		{"trail", sequenceOperators, "1+1+1;", []string{"trail"}},
		{"growths", sequenceRecursion, "1+1-1;", []string{"gamma"}},
		{"recovered and isolated", sequenceRecovery, "ax;", []string{"recovered", "iso"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			unit, err := json.Marshal(c.unit)
			if err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf(`import * as p from "./parser.ts";
for (const n of [1, 20]) {
  const { error } = p.parseWithOptions(%s.repeat(n));
  if (error !== null) throw error;
  console.log(JSON.stringify((globalThis as any).peaks));
}
`, unit)
			peaks := sequencePeaks(t, c.grammar, script, codegentest.GenerateTSBundle)
			control := sequencePeaks(t, c.grammar, script, codegentest.GenerateTSBundle, sequenceNoRecord)
			for _, s := range c.stacks {
				if peaks[0][s] == 0 || peaks[0][s] != peaks[1][s] {
					t.Errorf("%s: one call counts %d, twenty count %d", s, peaks[0][s], peaks[1][s])
				}
				if control[0][s] != 0 && control[0][s] == control[1][s] {
					t.Errorf("%s: the control passes, at %d", s, control[0][s])
				}
			}
		})
	}
}

// TestTSStreamPeaksDoNotDependOnChunks checks that a stream counts its stacks and walks the same however
// its input is cut into chunks.
func TestTSStreamPeaksDoNotDependOnChunks(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	script := `import { createStream } from "./parser.ts";
const input = new TextEncoder().encode("1+1+1;".repeat(300));
for (const chunk of [1, 7, 16, input.length]) {
  const { stream, error } = createStream({ limits: { memory: 1 << 30 } });
  if (stream === null) throw error;
  for (let i = 0; ; i += chunk) {
    const end = Math.min(i + chunk, input.length);
    const r = stream.feed(input.subarray(i, end), end === input.length);
    if (r.state === "waiting") continue;
    if (r.state === "failed") throw r.error;
    break;
  }
  console.log(JSON.stringify((globalThis as any).peaks));
}
`
	peaks := sequencePeaks(t, sequenceStream, script, codegentest.GenerateTSStreamBundle)
	if len(peaks) != 4 || peaks[0]["gamma"] == 0 {
		t.Fatalf("the peaks are %v", peaks)
	}
	for _, p := range peaks[1:] {
		if fmt.Sprint(p) != fmt.Sprint(peaks[0]) {
			t.Errorf("the peaks of one input in different chunks are %v and %v", peaks[0], p)
		}
	}
}
