package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// ownedLine is the line of the library's finish that converts a fresh node in place (ts-owned-conversion).
const ownedLine = "    if (v !== null && v.fresh && convertOwned(r.nodeType, v)) return v;\n"

// ownedOn turns the setting ts-owned-conversion on in the options.
func ownedOn(o common.GenOptions) common.GenOptions {
	o.Opt = map[string]int{"ts-owned-conversion": 1}
	return o
}

// TestOwnedConversionTS pins the setting ts-owned-conversion: with it on, the library's finish gives a fresh
// node of a rule's value the rule's named node type in place; with it off, the library copies
// every node it converts, as the reference form does, and the setting changes nothing else: the reference form
// has neither the line of finish nor the function convertOwned that it calls.
func TestOwnedConversionTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("type T = node[string]\nrule main T = \"abc\"")
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "owned", Start: "main", NoLimitControls: true, Types: true}
	on, err := codegentest.GenerateTSBundle(g, ownedOn(opts))
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-owned-conversion"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(on), ownedLine) != 1 || strings.Contains(string(off), ownedLine) {
		t.Errorf("the in-place conversion is in the library %d times on, %d off; want 1 and 0", strings.Count(string(on), ownedLine), strings.Count(string(off), ownedLine))
	}
	if withoutOwned(string(on)) != string(off) {
		t.Error("the setting changes more than the line of finish and the function it calls")
	}
	whole := libOnlyText(t, ownedOn(common.GenOptions{}))
	wholeOff := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-owned-conversion"}})
	if strings.Count(whole, ownedLine) != 1 || strings.Contains(wholeOff, ownedLine) {
		t.Error("in the library alone, the line of finish does not follow the setting")
	}
	if withoutOwned(whole) != wholeOff {
		t.Error("in the library alone, the setting changes more than the line of finish and the function it calls")
	}
}

// withoutOwned returns the text of a library without the line of finish that converts in place and without the
// function convertOwned with its comment and the blank line after it.
func withoutOwned(src string) string {
	src = strings.Replace(src, ownedLine, "", 1)
	i := strings.Index(src, "// convertOwned gives v")
	j := strings.Index(src, "function convertOwned(")
	if i < 0 || j < i {
		return src
	}
	k := strings.Index(src[j:], "\n}\n\n")
	if k < 0 {
		return src
	}
	return src[:i] + src[j+k+len("\n}\n\n"):]
}

// ownedGrammar converts nodes of every shape that a conversion takes (string, tuple and list), fresh ones
// that a rule's value makes and ones that another rule made, which a memoized call shares: s and tl call a
// rule from more than one place, so they are memoized, and the first alternatives of main call them at one
// position until the memo stores their results, which pa and pt then convert and the capture after them takes
// from the memo, so a conversion in place of a node that another rule made changes the value of the capture.
const ownedGrammar = `type A = node[string]
type B = node[[]node[string]]
type P = node[(node[string], node[string])]
type Q = node[[]node[string]]
type R = node[(node[[]node[string]], node[string])]
rule main = (s "!" / s "?" / pa "!" / x:s) (tl "!" / tl "?" / pt "!" / y:tl) z:pb w:pl ls:pl2 $$
rule pa A = s
rule pb B = "b"+
rule pt P = tl
rule tl = c "d"
rule c = "c"
rule s = (a "a"?) #atomic
rule a = "a"
rule pl Q = ("e" / "f")*
rule pl2 R = k:"g"+ ";"
`

var ownedInputs = []string{"acdbeg;", "aacdbbefg;", "acdbg;", "aacdbbbeffegg;", "acd", "acdb", "acdbx"}

// ownedModes are the modes of the mutant runs: every mode of tsModes and the parse with source information,
// whose nodes name their rules.
var ownedModes = append(append([]struct {
	name string
	opts common.GenOptions
}{}, tsModes...), struct {
	name string
	opts common.GenOptions
}{"source", common.GenOptions{NoLimitControls: true, SourceInfo: true}})

var ownedMutants = []struct{ name, old, new string }{
	// The conversion in place runs: a node it converts takes another name.
	{"an owned node takes another name", "  v.type = typ;\n  v.base = base;", "  v.type = typ + \"!\";\n  v.base = base;"},
	{"a node that another rule made converts in place", ownedLine, "    if (v !== null && convertOwned(r.nodeType, v)) return v;\n"},
	{"an owned node keeps no shape", "  v.type = typ;\n  v.base = base;", "  v.type = typ;"},
}

// TestOwnedConversionDetectsMutants is the negative control of the conversion in place: the parsers of the
// corpus, with the setting on, give the results of the engine, and with the library changed in one way each
// they do not.
func TestOwnedConversionDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "owned conversions", Src: ownedGrammar, Inputs: ownedInputs}}
	for _, mode := range ownedModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			opts := ownedOn(mode.opts)
			if got := codegentest.TSParsersMismatches(t, node, cases, opts, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			for _, m := range ownedMutants {
				var found atomic.Bool
				mutate := func(src string) string {
					out := strings.Replace(src, m.old, m.new, 1)
					if out != src {
						found.Store(true)
					}
					return out
				}
				got := codegentest.TSParsersMismatches(t, node, cases, opts, mutate)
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
