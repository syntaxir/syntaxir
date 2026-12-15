package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// settledLine is the line of the library's Parser that settles the default compute limit from the length of
// the prepared input (ts-settled-limit).
const settledLine = "if (control !== null && control.settle(this.n)) {"

// TestSettledLimitTS pins the setting ts-settled-limit: with it on, the default compute limit of a parse starts
// at its floor and the parser settles it from the length of the input it prepared; with it off, the options
// count the input before the parse, as the reference form does.
func TestSettledLimitTS(t *testing.T) {
	t.Parallel()
	on := libOnlyText(t, settledOn)
	off := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-settled-limit"}})
	counted := "g.controlled ? defaultBudget(inputUnits(input, unit)) : 0;"
	if strings.Contains(on, counted) || !strings.Contains(off, counted) {
		t.Error("the options count the input for the default compute limit with the setting on, or do not with it off")
	}
	if !strings.Contains(on, "const settle = requested === 0 && g.controlled;") || !strings.Contains(off, "const settle = false;") {
		t.Error("the options do not leave the default compute limit to the parser with the setting on, or do with it off")
	}
	if strings.Count(on, settledLine) != 1 {
		t.Errorf("the parser settles the default compute limit %d times; want 1", strings.Count(on, settledLine))
	}
}

// settledOn turns the setting ts-settled-limit on.
var settledOn = common.GenOptions{Opt: map[string]int{"ts-settled-limit": 1}}

// settledGrammar charges each "!" by the length of the text before it, so its longer inputs pass or exceed the
// default compute limit by the length of the input: the characters of c are outside the Basic Multilingual Plane, so
// the length differs in code points, UTF-16 code units and bytes. The last input exceeds the default limit of its
// code points and not that of its UTF-16 code units; both of the longer inputs exceed the floor of the limit.
const settledGrammar = "var s string\n@start\nrule main = all:c+ #atomic {s := text($all)} (\"!\" {s + \"x\" != s})* $$\nrule c = \"\U0001D11E\"\n"

var settledInputs = []string{"", strings.Repeat("\U0001D11E", 10) + "!", strings.Repeat("\U0001D11E", 1000) + strings.Repeat("!", 100), strings.Repeat("\U0001D11E", 1000) + strings.Repeat("!", 300)}

var settledMutants = []struct{ name, old, new string }{
	{"the default limit stays at its floor", settledLine, "if (control !== null && control.settle(0)) {"},
	{"the default limit counts UTF-16 code units", settledLine, "if (control !== null && control.settle(typeof input === \"string\" ? input.length : this.n)) {"},
	{"the options leave no default limit to settle", "const settle = requested === 0 && g.controlled;", "const settle = false;"},
}

// TestSettledLimitDetectsMutants is the negative control of the settled default compute limit: the parsers of
// the corpus, with limit controls and the setting on, give the results of the engine, the errors of the compute limit included,
// and with the library changed in one way each they do not.
func TestSettledLimitDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "settled limit", Src: settledGrammar, Inputs: settledInputs}}
	opts := settledOn
	if got := codegentest.TSParsersMismatches(t, node, cases, opts, nil); len(got) != 0 {
		t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
	}
	for _, m := range settledMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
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
				t.Fatalf("the generated code has no text to change: the control proves nothing")
			}
			if len(got) == 0 {
				t.Error("the parsers still give the results of the engine")
			}
		})
	}
}
