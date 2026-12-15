package print_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// frameStackCountScript prints the memory count of a parse of INPUT, the smallest memory limit it succeeds
// under, and the value of a parse of it without limits, after running BEFORE.
const frameStackCountScript = `import * as p from "./parser.ts";
const show = (n: unknown): string => JSON.stringify(n, (_, x) => typeof x === "bigint" ? x.toString() + "n" : x);
const interrupted = (s: string, memory: number): boolean => p.parseWithOptions(s, { limits: { memory } }).error instanceof p.ParseInterruptionError;
function count(s: string): number {
  let lo = 1, hi = 1 << 30;
  if (interrupted(s, hi)) throw new Error("the count passes 2^30");
  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (interrupted(s, mid)) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}
const input: string = INPUT;
BEFORE
const r = p.parse(input);
console.log(count(input) + " " + show(r.node) + " " + String(r.error));
`

// frameStackCount runs frameStackCountScript on the grammar src, generated with opts and changed by mutate if not
// nil, and returns its output.
func frameStackCount(t *testing.T, src, input, before string, opts common.GenOptions, mutate func(string) string) string {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(input)
	script := strings.NewReplacer("INPUT", string(quoted), "BEFORE", before).Replace(frameStackCountScript)
	gen := codegentest.GenerateTSBundle
	if mutate != nil {
		gen = func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSBundle(g, o)
			return []byte(mutate(string(b))), err
		}
	}
	return strings.TrimRight(codegentest.RunTSGrammarScriptBundle(t, g, script, opts, gen), "\r\n")
}

// TestFrameStackReusedParser checks that what an earlier parse left behind changes neither the memory count nor
// the value of a parse: a parse after parses of other inputs, one of them interrupted by the
// memory limit part-way through its captures and one failed, counts and gives what the same parse gives first in
// a fresh process. The frames are those of rules, repetition elements and operator lines, and the actions read
// captures that a frame left unset (closedFramesGrammar).
func TestFrameStackReusedParser(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	const ops = `
rule expr = #operators {
    operand primary
    level { infix left o:"+" q:"!"? => $q }
    level { infix left o:"*" q:"!"? => $o }
}
rule primary = a:"x" b:"p"? => $a
`
	cases := []struct{ name, src, input, other string }{
		{"rules", closedFramesGrammar, "xxxpxpxx", "xpxpqxxpqxpqxpxx"},
		{"elements", "rule main = (a:item b:item? => $b)* !.\nrule item = x:\"x\" y:\"p\"? => $y\n", "xxpxpxxxpxp", "xpxpxpxxxxpxpxpxp"},
		{"operators", "@start\nrule main = e:expr !.\n" + ops, "xp+!x*xp+xp*!x", "xp*x+!x*xp+x+xp*!xp"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			opts := common.GenOptions{Start: "main"}
			quoted, _ := json.Marshal(c.other)
			before := "const other: string = " + string(quoted) + ";\n" +
				"if (!(p.parseWithOptions(other.repeat(64), { limits: { memory: 4096 } }).error instanceof p.ParseInterruptionError)) throw new Error(\"no interruption\");\n" +
				"p.parse(other);\np.parse(other + \"z\");\n"
			fresh := frameStackCount(t, c.src, c.input, "", opts, nil)
			reused := frameStackCount(t, c.src, c.input, before, opts, nil)
			if !strings.HasSuffix(fresh, " null") {
				t.Fatalf("the parse fails: %s", fresh)
			}
			if reused != fresh {
				t.Fatalf("after earlier parses: %s\nfresh: %s", reused, fresh)
			}
		})
	}
}

// TestFrameStackGivesBack checks that the calls of a parse give their frames back: the memory count of the
// frames does not grow with the number of calls that take them, so that the count grows from an input to one
// twice as long by the same with the reuse of frames (ts-frame-reuse) and without it, and by more when the
// calls keep their frames.
func TestFrameStackGivesBack(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	const src = "rule main = item* !.\nrule item = a:\"x\" b:sub\nrule sub = c:\"y\" d:\"z\"?\n"
	countOf := func(input string, opts common.GenOptions, mutate func(string) string) int {
		out := frameStackCount(t, src, input, "", opts, mutate)
		n, err := strconv.Atoi(strings.SplitN(out, " ", 2)[0])
		if err != nil {
			t.Fatalf("output %q", out)
		}
		return n
	}
	base := common.GenOptions{Start: "main"}
	short, long := strings.Repeat("xyz", 200), strings.Repeat("xyz", 400)
	growth := func(opts common.GenOptions, mutate func(string) string) int {
		return countOf(long, opts, mutate) - countOf(short, opts, mutate)
	}
	want := growth(base, nil)
	noReuse := base
	noReuse.NoOpt = []string{"ts-frame-reuse"}
	if got := growth(noReuse, nil); got != want {
		t.Fatalf("the count grows by %d bytes without the reuse of frames and by %d with it", got, want)
	}
	var found atomic.Bool
	keep := func(s string) string {
		out := strings.ReplaceAll(s, "p.rewindFrames(frames);", "void frames;")
		out = strings.ReplaceAll(out, "this.rewindFrames(frames);", "void frames;")
		if out != s {
			found.Store(true)
		}
		return out
	}
	if got := growth(base, keep); !found.Load() {
		t.Fatal("the parser has no rewind to change: the control proves nothing")
	} else if got <= want {
		t.Fatalf("the count grows by %d bytes when the calls keep their frames, %d when they give them back", got, want)
	}
}

// frameStackStreamGrammar is a stream whose repetition's elements capture into the frame of the start rule's
// call, which stays active for the whole stream, and call a rule with captures of its own, so that each
// element's calls take frames.
const frameStackStreamGrammar = `@start
rule main = h:"h" (a:item b:item? => $a)* #stream !.
rule item = x:"x" y:"p"? => $x
`

// TestFrameStackStreamWindow checks that the frames that a stream's elements take do not accumulate over
// the stream: each call gives its frames back when it returns, so a release has none to give back, and
// the largest memory count after a commit is the same for a stream four times as long. It grows with the
// stream when the calls keep their frames. Both streams run past the first prune of the
// memo, which returns the retired values of the commits since the previous one to the count: a stream
// that ends inside that first window counts one commit fewer than every later window does.
func TestFrameStackStreamWindow(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	g, err := parseTest(frameStackStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	const window = `
import { createStream } from "./parser.ts";
const most = (n: number): number => {
  const { stream, error } = createStream({ limits: { memory: 2 ** 40 } });
  if (stream === null) throw error;
  const p = (stream as any).p;
  let m = 0;
  const commit = p.streamCommit.bind(p);
  p.streamCommit = (pos: number) => {
    commit(pos);
    m = Math.max(m, p.control.memoryUsed());
  };
  const enc = new TextEncoder();
  let r = stream.feed(enc.encode("h"), false);
  for (let i = 0; i < n && r.state === "waiting"; i++) r = stream.feed(enc.encode("xpxxp"), i === n - 1);
  if (r.state !== "done") throw new Error("the stream ends " + r.state + ": " + r.error);
  return m;
};
console.log(most(1024) + " " + most(4096));
`
	run := func(opts common.GenOptions, mutate func(string) string) (short, long int) {
		gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSStreamBundle(g, o)
			return []byte(mutate(string(b))), err
		}
		out := strings.TrimRight(codegentest.RunTSGrammarScriptBundle(t, g, window, opts, gen), "\r\n")
		f := strings.Fields(out)
		if len(f) != 2 {
			t.Fatalf("output %q", out)
		}
		short, err1 := strconv.Atoi(f[0])
		long, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || short == 0 {
			t.Fatalf("output %q", out)
		}
		return short, long
	}
	on := common.GenOptions{Start: "main"}
	if short, long := run(on, func(s string) string { return s }); long < short || long > short+codegentest.StreamCountSlack {
		t.Fatalf("the largest count is %d bytes for the shorter stream and %d for the longer", short, long)
	}
	var found atomic.Bool
	keep := func(s string) string {
		out := strings.ReplaceAll(strings.ReplaceAll(s, "this.rewindFrames(frames);", ""), "p.rewindFrames(frames);", "")
		if out != s {
			found.Store(true)
		}
		return out
	}
	short, long := run(on, keep)
	if !found.Load() {
		t.Fatal("the library has no rewind at the end of a call to change: the control proves nothing")
	}
	if long <= short+codegentest.StreamCountSlack {
		t.Fatalf("the largest count is %d bytes for the shorter stream and %d for the longer when the calls keep their frames", short, long)
	}
}
