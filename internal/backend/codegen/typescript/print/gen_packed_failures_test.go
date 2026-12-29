package print_test

import (
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// packedGrammar has actions, predicates and a binding whose action expressions fail through compositions of
// the library (index, len and ==) and through a cast. The failures of a binding and a predicate fail their
// alternative; the failure of the index in second's result ends the parse with its message, which a failure
// passed on unchecked to len would change.
const packedGrammar = `var i int
type Num = { Text string }
@start
rule main = first / second
rule first = xs:item+ ({i := len($xs[1])} "!" / "?") ({text($xs[0]) == "a"} "#")? c:cast? $$ => list(i, $c)
rule second = xs:item+ "%" $$ => len($xs[1])
rule cast = "=" x:(n / w) => $x.(Num)
rule n Num = t:([0-9]+) #atomic => Num{Text: text($t)}
rule w = [A-Z]+
rule item = [a-z]
`

// packedOn turns the setting ts-packed-failures on in the options.
func packedOn(o common.GenOptions) common.GenOptions {
	o.Opt = map[string]int{"ts-packed-failures": 1}
	return o
}

var packedInputs = []string{"ab!", "a?", "a!", "ab!#", "ba?#", "ab!=12", "ab?=X", "a?=", "", "a%", "ab%"}

// TestPackedFailuresTS pins the setting ts-packed-failures: with it on, an action and a composition of the library
// that can fail return one value, the value or an ActFailure; with it off, they return an array of the value and the
// failure, as the reference form does.
func TestPackedFailuresTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(packedGrammar)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "packed", Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, packedOn(opts))
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-packed-failures"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text    string
		on, off bool
	}{
		{"[Value, Value]", false, true},
		{"(c: Actx) => Value | ActFailure;", true, false},
		{"new ActFailure(this.actionError(", true, false},
		{"if (v instanceof ActFailure) {", true, false},
		{"const [v, f] = t(ctx);", false, true},
		{"const [v, f] = action(this);", false, true},
	} {
		if strings.Contains(string(on), c.text) != c.on || strings.Contains(string(off), c.text) != c.off {
			t.Errorf("%q: in the bundle on %v, off %v; want %v and %v", c.text, strings.Contains(string(on), c.text), strings.Contains(string(off), c.text), c.on, c.off)
		}
	}
	whole := libOnlyText(t, packedOn(common.GenOptions{}))
	wholeOff := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-packed-failures"}})
	if !strings.Contains(whole, "export type Action = (c: Actx) => Value | ActFailure;") || !strings.Contains(wholeOff, "export type Action = (c: Actx) => [Value, Value];") {
		t.Error("in the library alone, the type Action does not follow the setting")
	}
	if strings.Contains(wholeOff, "new ActFailure(") {
		t.Error("in the library alone with the setting off, a composition makes an ActFailure")
	}
}

// packedMutants change the library or the actions in one way each.
var packedMutants = []struct {
	name     string
	old, new string
	re       *regexp.Regexp
}{
	{name: "an action's failure is not reported", old: "if (v instanceof ActFailure) {\n        return this.failed(", new: "if (false) {\n        return this.failed("},
	{name: "a predicate or a binding takes the value of a failing action", old: "if (v instanceof ActFailure) {\n      this.pk.kids = this.dropAbove(this.kidStack, kids, this.pk.kids);", new: "if (false) {\n      this.pk.kids = this.dropAbove(this.kidStack, kids, this.pk.kids);"},
	{name: "a failure of a composition goes unchecked in an action", re: regexp.MustCompile(`if \(t[a-z]+\d+ instanceof ActFailure\)`), new: "if (false)"},
	{name: "a failure is made as its text", old: "new ActFailure(this.actionError(", new: "(this.actionError("},
}

// TestPackedFailuresDetectsMutants is the negative control of the packed failures: the parsers of the corpus,
// with the setting on, give the results of the engine, and with the library or the actions changed in one way
// each they do not.
func TestPackedFailuresDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "packed failures", Src: packedGrammar, Inputs: packedInputs}}
	for _, mode := range tsParseModes {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			opts := packedOn(mode.opts)
			if got := codegentest.TSParsersMismatches(t, node, cases, opts, nil); len(got) != 0 {
				t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
			}
			for _, m := range packedMutants {
				var found atomic.Bool
				mutate := func(src string) string {
					var out string
					if m.re != nil {
						out = m.re.ReplaceAllString(src, m.new)
					} else {
						out = strings.ReplaceAll(src, m.old, m.new)
					}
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
