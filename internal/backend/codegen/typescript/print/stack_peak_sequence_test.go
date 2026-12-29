package print_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// sequenceWalks restarts the walks of a run site at one position, which keeps their records from the second
// walk on; the value of the start rule drops those of its calls.
const sequenceWalks = "@start\nrule main = (-u)* !.\nrule u = r \"!\" \";\" / r \"?\" \";\" / r \",\" \";\" / r \".\" \";\" / r \";\"\nrule r = (\"ab\" / \"b\")*\n"

// sequenceNote is the edit of the library that lets the scripts read the peaks of the stacks of the last
// parser made, from a variable of the module of the parser (sequenceExport): a script leaves the globals of
// the worker that runs it as they were.
var sequenceNote = [2]string{"  pk = new StackPeaks();", "  pk: StackPeaks = (testParser = this, testPeaks = new StackPeaks());"}

const sequenceExport = "\nexport let testPeaks: StackPeaks | undefined;\nexport let testParser: any;\n"

// The negative controls: a library that cuts its stacks without recording their length, in the truncations
// that record it and before the pops that do, and one that does not record what its walks hold.
var (
	sequenceNoRecord   = [2]string{"return l > peak ? l : peak;", "return peak;"}
	sequencePopRecords = regexp.MustCompile(`(this\.pk|k)\.\w+ = Math\.max\((this\.pk|k)\.\w+, this\.\w+\.length\);`)
	sequenceNoWalks    = [2]string{"if (h > this.pk.walks) this.pk.walks = h;\n", ""}
)

// sequenceStream grows a left recursion in each element of a #stream repetition.
const sequenceStream = codegentest.StackStreamGrammar

// sequencePeaks returns the peaks of the stacks of each parse that script prints, a JSON object a line, on
// the parser that gen makes of src with its library changed by sequenceNote and edits.
func sequencePeaks(t *testing.T, src, script string, gen func(*ast.Grammar, common.GenOptions) ([]byte, error), noRecords bool, edits ...[2]string) []map[string]int {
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
		if noRecords {
			code = sequencePopRecords.ReplaceAllString(code, ";")
		}
		return []byte(code + sequenceExport), nil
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

// TestTSStacksCountOneCallAsMany is TestStacksCountOneCallAsMany of the engine for generated TypeScript,
// with the same cases (codegentest.StackSequenceCases) and the records of the walks of a run site: one call
// holds what its grammar gives, twenty that follow one another hold what one does, and a deeper call holds
// what its grammar gives. The bytes of the walk records, which no rule of the grammar gives, rise. A
// library that records nothing as it cuts its stacks fails it for every stack that a case lists.
func TestTSStacksCountOneCallAsMany(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	walks := func(n int) codegentest.StackSide {
		return codegentest.StackSide{Grammar: sequenceWalks, Unit: strings.Repeat("ab", n) + ";"}
	}
	cases := append(codegentest.StackSequenceCases(), codegentest.StackSequenceCase{
		Name: "walk records", Shallow: walks(60), Deep: walks(200), Stacks: []string{"walks"},
	})
	for _, c := range codegentest.StackSameCases() {
		switch c.Name {
		case "recovered":
			// The recovery inside the optional keeps its error apart until it fails.
			c.Stacks = append(c.Stacks, "iso")
			c.ShallowPeaks["iso"] = 2
		case "expectations and growths":
			c.Stacks = []string{"gamma"}
		}
		cases = append(cases, c)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			for _, p := range sequenceProblems(t, c, false) {
				t.Error(p)
			}
			if got := sequenceProblems(t, c, true); len(got) != len(c.Stacks) {
				t.Errorf("the control fails for %q, want each of %q", got, c.Stacks)
			}
		})
	}
}

// sequenceProblems returns, for each stack of the case c that does not hold what
// TestTSStacksCountOneCallAsMany states, what it holds, on the library or on the one of the control.
func sequenceProblems(t *testing.T, c codegentest.StackSequenceCase, control bool) []string {
	t.Helper()
	var edits [][2]string
	if control {
		edits = [][2]string{sequenceNoRecord, sequenceNoWalks}
	}
	options := ""
	if c.MissingTokens {
		options = ", { missingTokens: 100 }"
	}
	peaks := func(side codegentest.StackSide, calls string) []map[string]int {
		unit, err := json.Marshal(side.Unit)
		if err != nil {
			t.Fatal(err)
		}
		// The errors of inserted tokens come with the result.
		check := "if (error !== null) throw error;"
		if c.MissingTokens {
			check = ""
		}
		script := fmt.Sprintf(`import * as p from "./parser.ts";
for (const n of [%s]) {
  const { error } = p.parseWithOptions(%s.repeat(n)%s);
  %s
  console.log(JSON.stringify(p.testPeaks));
}
`, calls, unit, options, check)
		return sequencePeaks(t, side.Grammar, script, codegentest.GenerateTSBundle, control, edits...)
	}
	shallow := peaks(c.Shallow, "1, 20")
	var more map[string]int
	if c.Deep.Grammar != "" {
		more = peaks(c.Deep, "1")[0]
	}
	var problems []string
	for _, name := range c.Stacks {
		s := name
		if name == "frames" {
			s = "depFrames"
		}
		one, many, want, deeper := shallow[0][s], shallow[1][s], c.ShallowPeaks[name], c.DeepPeaks[name]
		wrong := one == 0 || many != one || more != nil && more[s] <= one
		if name != "walks" {
			wrong = want == 0 || one != want || many != want || more != nil && (deeper <= want || more[s] != deeper)
		}
		if wrong {
			problems = append(problems, fmt.Sprintf("%s holds %d after one call, %d after twenty and %d after a deeper one, want %d and %d", s, one, many, more[s], want, deeper))
		}
	}
	return problems
}

// TestTSStreamPeaksDoNotDependOnChunks checks that a stream counts its stacks and walks the same however
// its input is cut into chunks.
func TestTSStreamPeaksDoNotDependOnChunks(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	script := `import { createStream, testPeaks } from "./parser.ts";
const input = new TextEncoder().encode("1+1+1;".repeat(300));
for (const chunk of [1, 3, 7, 61, input.length]) {
  const { stream, error } = createStream({ limits: { memory: 1 << 30 } });
  if (stream === null) throw error;
  for (let i = 0; ; i += chunk) {
    const end = Math.min(i + chunk, input.length);
    const r = stream.feed(input.subarray(i, end), end === input.length);
    if (r.state === "waiting") continue;
    if (r.state === "failed") throw r.error;
    break;
  }
  console.log(JSON.stringify(testPeaks));
}
`
	peaks := sequencePeaks(t, sequenceStream, script, codegentest.GenerateTSStreamBundle, false)
	if len(peaks) != 5 || peaks[0]["gamma"] == 0 {
		t.Fatalf("the peaks are %v", peaks)
	}
	for _, p := range peaks[1:] {
		if fmt.Sprint(p) != fmt.Sprint(peaks[0]) {
			t.Errorf("the peaks of one input in different chunks are %v and %v", peaks[0], p)
		}
	}
}

// TestTSEveryPeakReachesTheByteCount checks that the high-water mark of each working stack of StackPeaks
// adds the size of one element to the memory count for each element it holds.
func TestTSEveryPeakReachesTheByteCount(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	// The parser of a parse with an inserted token, so that the path counts. A slot is 8 bytes; a growth adds
	// its records to its slot, a frame of dependencies an object of four fields, and an insertion on the path
	// two such objects' worth and its id; the walks are marked in bytes, and so are the capture frames.
	script := `import * as p from "./parser.ts";
p.parseWithOptions("a;", { missingTokens: 100 });
const q = p.testParser;
const bytes: Record<string, number> = {};
for (const k of Object.keys(q.pk)) {
  const was = q.pk[k];
  // Above the length of every stack, so that the mark alone sets the count.
  q.pk[k] = 1000;
  const before = q.heldBytes();
  q.pk[k] = 1003;
  bytes[k] = (q.heldBytes() - before) / 3;
  q.pk[k] = was;
}
console.log(JSON.stringify(bytes));
`
	want := map[string]int{"kids": 8, "saved": 8, "created": 8, "trail": 8, "iso": 8, "recovered": 8, "gamma": 360,
		"depFrames": 64, "deps": 8, "popped": 8, "ctxs": 8, "looks": 8, "lookExamined": 8, "lookFrom": 8, "obsGuard": 8,
		"path": 72, "walks": 1, "frames": 1}
	c := codegentest.StackSequenceCases()
	insertion := c[len(c)-1]
	if !insertion.MissingTokens {
		t.Fatalf("the last case, %s, inserts no token", insertion.Name)
	}
	got := sequencePeaks(t, insertion.Shallow.Grammar, script, codegentest.GenerateTSBundle, false)
	if len(got) != 1 || !maps.Equal(got[0], want) {
		t.Errorf("each element of the stacks adds %v bytes, want %v", got, want)
	}
}
