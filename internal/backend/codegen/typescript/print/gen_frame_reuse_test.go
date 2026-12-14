package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestFrameReuseTS pins the stack of capture frames and the setting ts-frame-reuse: the library's calls and the
// printed plain calls mark the stack and give back to the mark when they end, and the frames of rules,
// repetition elements and operator lines are taken from it; with the setting on, a frame given back is taken
// again for a later frame of its size, and with it off each frame taken is a new one, which the memory count
// follows the same way, and the printed parser is the same text.
func TestFrameReuseTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = a:item b:(x:item)* c:item?\nrule item = \"x\"")
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "frames", Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-frame-reuse"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string][]byte{"on": on, "off": off} {
		for _, text := range []string{"this.rewindFrames(frames);", "p.rewindFrames(frames);", "p.newFrame(", "this.takeFrame("} {
			if !strings.Contains(string(src), text) {
				t.Errorf("%s: the parser has no %q", name, text)
			}
		}
	}
	for _, text := range []string{"      return fs[i]!;\n"} {
		if !strings.Contains(string(on), text) {
			t.Errorf("on: the library has no %q", text)
		}
		if strings.Contains(string(off), text) {
			t.Errorf("off: the library has %q", text)
		}
	}
}

// closedFramesGrammar has rules whose frames nest and have two sizes, and whose actions read a capture that
// a rule leaves unset when another invocation of it set the same slot (item) or that a nested invocation
// would overwrite in a frame of the same size (box and sub), so that a frame that is given out holding what
// it held, or to two invocations at once, changes the results: only an action reads a frame.
const closedFramesGrammar = `rule main = p:pair+ $$
rule pair = a:item b:box
rule item = "x" (y:sub)? => $y
rule box = x:"x" s:sub? => $x
rule sub = p:"p" q:"q"? => $p
`

var closedFramesInputs = []string{"xpx", "xxxp", "xpxpxx", "xxxpxpxx", "xpqxpxxpqxpq", "", "xx", "xpxp", "xpqxp", "xpxpq", "xpqxpq", "xxpqxx", "xpqxxpxpqxp", "xpqxpqxpqxpq", "xxxx", "xp", "xpq", "x", "xpqx"}

// rewindFill empties a frame that rewindFrames gives back.
const rewindFill = "      this.stackFrames[n]![i]!.fill(null);\n"

// rewindCheck asserts what frame.rewind requires of the frames it gives back: neither the current frame nor a
// frame that a trail entry refers to is one of them.
const rewindCheck = "      const g = this.stackFrames[n]![i]!;\n      if (g === this.frame || this.trail.some((u) => u.f === g)) {\n        throw new Fatal(new Error(\"a frame is given back while in use\"));\n      }\n"

// takePlain and takeChecked are the return of a frame that takeFrame takes again, without and with the
// assertion that it holds no captures.
const takePlain, takeChecked = "      return fs[i]!;\n", "      const g = fs[i]!;\n      if (g.some((v) => v !== null)) {\n        throw new Fatal(new Error(\"a frame taken again holds captures\"));\n      }\n      return g;\n"

const rewindLoop = "    while (sizes.length > m) {\n"
const invokeEnd = "    if (v !== undefined) {\n      v = this.finish(r, f, v, start);\n    }\n    this.env = prevEnv;\n    this.rewindFrames(frames);"
const dropTrail = "    truncate(this.trail, trail);\n    if (v !== undefined) {\n      v = this.finish(r, f, v, start);"
const keepTrail = "    if (v !== undefined) {\n      v = this.finish(r, f, v, start);"
const keepCurrent = "    this.frame = prevFrame;\n    this.cut = prevCut;\n    truncate(this.trail, trail);"

var frameMutants = []struct {
	name, old, new string
	debug          bool // the library is the debug library
}{
	{"a frame given back keeps its captures", rewindFill, "", true},
	{"a rewind gives back a frame below its mark", rewindLoop, "    while (sizes.length > Math.max(m - 1, 0)) {\n", true},
	// The same two changes without the checks: the results alone must show them.
	{"a frame given back keeps its captures in the results", rewindFill, "", false},
	{"a rewind gives back a frame below its mark in the results", rewindLoop, "    while (sizes.length > Math.max(m - 1, 0)) {\n", false},
	{"a call gives back before its value is made", invokeEnd,
		"    this.rewindFrames(frames);\n    if (v !== undefined) {\n      v = this.finish(r, f, v, start);\n    }\n    this.env = prevEnv;", true},
	{"a call gives back with its trail entries", dropTrail, keepTrail, true},
	{"a call gives back while its frame is current", keepCurrent, "    this.cut = prevCut;\n    truncate(this.trail, trail);", true},
}

// frameChecks returns src with the checks of the debug library.
func frameChecks(src string) string {
	return strings.Replace(strings.Replace(src, rewindFill, rewindCheck+rewindFill, 1), takePlain, takeChecked, 1)
}

// TestFrameReuseDetectsLeaks is the negative control of the stack of frames: the parsers of the corpus give
// the results of the engine, and with the library changed in one way each, so that a frame given back is
// still in use or carries what it held, they do not. The changes are the poison of a frame: the reuse is
// sound only if each of them is noticed. The checks of the debug library assert what frame.rewind requires
// of the frames it gives back, that no trail entry and not the current frame refers to one, and that a frame
// taken again holds no captures: they hold in every parse of the corpus, which is the invariant of invoke,
// and they trip when invoke gives back its frames with their trail entries, while one is current or before
// its value is made.
func TestFrameReuseDetectsLeaks(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	// replace returns a mutation of the source that replaces old by new, with the check first if debug, and
	// reports whether it found the text.
	replace := func(old, new string, debug bool, found *atomic.Bool) func(string) string {
		return func(src string) string {
			out := src
			if debug {
				out = frameChecks(out)
			}
			out = strings.ReplaceAll(out, old, new)
			if old != "" && strings.Contains(src, old) && out != src {
				found.Store(true)
			}
			return out
		}
	}
	for _, mode := range tsParseModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			cases := append(codegentest.FlagParityCases(), codegentest.Case{Name: "closed frames", Src: closedFramesGrammar, Inputs: closedFramesInputs})
			if got := codegentest.TSParsersMismatches(t, node, cases, mode.opts, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			var checked atomic.Bool
			unchanged := func(src string) string {
				out := frameChecks(src)
				if out != src {
					checked.Store(true)
				}
				return out
			}
			if got := codegentest.TSParsersMismatches(t, node, cases, mode.opts, unchanged); len(got) != 0 {
				t.Fatalf("a frame is given back while in use in the unchanged parsers:\n%s", got[0])
			}
			if !checked.Load() {
				t.Fatal("the library has no rewindFrames to check: the control proves nothing")
			}
			for _, m := range frameMutants {
				var found atomic.Bool
				got := codegentest.TSParsersMismatches(t, node, cases, mode.opts, replace(m.old, m.new, m.debug, &found))
				if !found.Load() {
					t.Errorf("%s: the generated code has no text to change: the control proves nothing", m.name)
					continue
				}
				if len(got) == 0 {
					t.Errorf("%s: the parsers still give the results of the engine", m.name)
				}
			}
		})
	}
}
