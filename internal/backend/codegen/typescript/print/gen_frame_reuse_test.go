package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestFrameReuseTS pins the setting ts-frame-reuse: with it on, the library's invoke closes the frame of
// a rule's invocation, and a new frame of its size is a closed one if there is one; with it off, the
// library has neither, and the printed parser is the same text.
func TestFrameReuseTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("rule main = a:item b:item?\nrule item = \"x\"")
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
	if n := strings.Count(string(on), "this.freeFrame(f);"); n < 1 {
		t.Errorf("on: the library closes no frame of an invocation (%d calls of freeFrame)", n)
	}
	for _, text := range []string{"closed.pop()!", "freeFrame(f: Frame)", "closedFrames["} {
		if !strings.Contains(string(on), text) {
			t.Errorf("on: the library has no %q", text)
		}
		if text != "closedFrames[" && strings.Contains(string(off), text) {
			t.Errorf("off: the library has %q", text)
		}
	}
	if strings.Contains(string(off), "this.freeFrame(") {
		t.Error("off: the library still closes a frame")
	}
}

// closedFramesGrammar has rules whose frames have one size and nest, and a capture that a rule leaves unset
// after another invocation of it set the same slot, so that a frame that is given out holding what it held,
// or to two invocations at once, changes the result.
const closedFramesGrammar = `rule main = p:pair+ $$
rule pair = a:item b:item
rule item = x:"x" y:sub?
rule sub = p:"p" q:"q"?
`

var closedFramesInputs = []string{"", "xx", "xpxp", "xpqxp", "xpxpq", "xpqxpq", "xxpqxx", "xpqxxpxpqxp", "xpqxpqxpqxpq", "xxxx", "xp", "xpq", "x", "xpqx"}

// TestFrameReuseDetectsLeaks is the negative control of the frame reuse: the parsers of the corpus give the
// results of the engine, and with the library changed in one way each, so that a closed frame is used
// while it is still in use or carries what it held, they do not. The changes are the poison of a frame:
// the reuse is sound only if each of them is noticed. The check of the debug library asserts what
// frame.close requires of a frame of slots (a frame of none is the shared one), that no trail entry and not the current frame refers to the frame: it holds in every
// parse of the corpus, which is the invariant of invoke, and it trips when invoke closes a frame with its
// trail entries or while it is current.
func TestFrameReuseDetectsLeaks(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	const head = "  freeFrame(f: Frame): void {\n"
	const check = "    if (f.length > 0 && (this.frame === f || this.trail.some((u) => u.f === f) || (this.closedFrames[f.length] ?? []).includes(f))) {\n      throw new Fatal(new Error(\"a frame is closed while in use or twice\"));\n    }\n"
	const pop, popped = "      return closed.pop()!;\n", "      const g = closed.pop()!;\n      if (g.some((v) => v !== null)) {\n        throw new Fatal(new Error(\"a closed frame holds captures\"));\n      }\n      return g;\n"
	// withChecks returns src with the checks of the debug library.
	withChecks := func(src string) string {
		return strings.Replace(strings.Replace(src, head, head+check, 1), pop, popped, 1)
	}
	const dropTrail = "    truncate(this.trail, trail);\n    if (v !== undefined) {\n      v = this.finish(r, f, v, start);"
	const keepTrail = "    if (v !== undefined) {\n      v = this.finish(r, f, v, start);"
	const keepCurrent = "    this.frame = prevFrame;\n    this.cut = prevCut;\n    truncate(this.trail, trail);"
	mutants := []struct {
		name, old, new string
		debug          bool // the library is the debug library
	}{
		{"a closed frame keeps its captures", "      f.fill(null);\n      closed.push(f);", "      closed.push(f);", true},
		{"a frame closes twice", "this.freeFrame(f);", "this.freeFrame(f);\n    this.freeFrame(f);", true},
		{"a frame closes before its value is made", "    this.frame = prevFrame;\n    this.cut = prevCut;\n    truncate(this.trail, trail);\n    if (v !== undefined) {\n      v = this.finish(r, f, v, start);",
			"    this.frame = prevFrame;\n    this.cut = prevCut;\n    truncate(this.trail, trail);\n    this.freeFrame(f);\n    if (v !== undefined) {\n      v = this.finish(r, f, v, start);", true},
		{"a frame closes with its trail entries", dropTrail, keepTrail, true},
		{"a frame closes while it is current", keepCurrent, "    this.cut = prevCut;\n    truncate(this.trail, trail);", true},
	}
	// replace returns a mutation of the source that replaces old by new, with the check first if debug, and
	// reports whether it found the text.
	replace := func(old, new string, debug bool, found *atomic.Bool) func(string) string {
		return func(src string) string {
			out := src
			if debug {
				out = withChecks(out)
			}
			out = strings.ReplaceAll(out, old, new)
			if old != "" && strings.Contains(src, old) && out != src {
				found.Store(true)
			}
			return out
		}
	}
	for _, mode := range tsModes[:2] {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			cases := append(codegentest.FlagParityCases(), codegentest.Case{Name: "closed frames", Src: closedFramesGrammar, Inputs: closedFramesInputs})
			if got := codegentest.TSParsersMismatches(t, node, cases, mode.opts, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			var checked atomic.Bool
			unchanged := func(src string) string {
				out := withChecks(src)
				if out != src {
					checked.Store(true)
				}
				return out
			}
			if got := codegentest.TSParsersMismatches(t, node, cases, mode.opts, unchanged); len(got) != 0 {
				t.Fatalf("a frame is closed while in use in the unchanged parsers:\n%s", got[0])
			}
			if !checked.Load() {
				t.Fatal("the library has no freeFrame to check: the control proves nothing")
			}
			for _, m := range mutants {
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
