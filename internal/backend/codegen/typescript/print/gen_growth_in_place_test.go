package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestGrowthInPlaceTS pins the setting ts-growth-in-place: with it on, a growth of left recursion reuses the record
// and the state of the last growth at its index and overwrites the seed of a growth outside a context, and only a
// call in a context gets a context state; with it off, each of them is a new object, as in the
// reference form.
func TestGrowthInPlaceTS(t *testing.T) {
	t.Parallel()
	on := libOnlyText(t, growthOn)
	off := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-growth-in-place"}})
	for _, c := range []struct {
		text    string
		on, off bool
	}{
		{"const g = this.growAt(r, min, ms, start, gi, gp);", true, false},
		{"this.gamma.push({ rule: r.id, min, ms, pos: start,", false, true},
		{"    seed.end = this.pos;\n", true, false},
		{"rec.seed = newCtxResult(v, true, this.pos,", false, true},
		{"this.entered = { gp, present: this.presentOf(gp), ctx: true, records: !this.insertsRule(r), framed: false };", true, false},
		{"    const c = newCtxCall();\n    this.entered = c;\n", false, true},
	} {
		if strings.Contains(on, c.text) != c.on || strings.Contains(off, c.text) != c.off {
			t.Errorf("%q: in the library on %v, off %v; want %v and %v", c.text, strings.Contains(on, c.text), strings.Contains(off, c.text), c.on, c.off)
		}
	}
}

// growthOn turns the setting ts-growth-in-place on.
var growthOn = common.GenOptions{Opt: map[string]int{"ts-growth-in-place": 1}}

// growthGrammar has two leaders of one cycle, a and b, so that b grows in the context of the growth of a, a direct
// left recursion (list) that grows outside a context at the index where b grew in one, and recovered errors in the
// steps of a growth.
const growthGrammar = `@start
rule main = (s:stmt -" "*)* $$
rule stmt = e:a ";" / l:list ";"
rule a = x:b "x" / "a" / "[" l:list "]"
rule b = y:a "y" / z:b "z" / "b"
rule list = l:list "," n:item / n:item
rule item = n:num #recover(skip=[a-z]+)
rule num = [0-9]+ #atomic
`

var growthInputs = []string{"", "a;", "ay;", "ayx;", "bx;", "bzx;", "bzzx; 1,2,3; ayx;", "ayzx;", "a; bx; 1,2;", "ayxyxyx; ayx; 3,4,5,6;",
	"byx;", "[1,2];", "[1,ab,2]; 1,cd;", "ayx; [3,4,5]; 1,x,2;", "1,ab,cd,3;"}

// growthMutants change the library in one way each.
var growthMutants = []struct{ name, old, new string }{
	{"a step of a growth leaves the value of its seed", "    seed.node = v;\n", ""},
	{"a step of a growth leaves the errors of its seed", "    seed.errs = errs;\n", ""},
	{"a reused record keeps the seed of the last growth", "      rec.seed = seed;\n", ""},
	{"a reused record keeps the position of the last growth", "      rec.pos = start;\n", ""},
	{"a reused state keeps the start of the last growth", "      g.start = start;\n", ""},
	{"a call in a context gets no context state", "this.entered = { gp, present: this.presentOf(gp), ctx: true, records: !this.insertsRule(r), framed: false };", "this.entered = noCtx;"},
}

// TestGrowthInPlaceDetectsMutants is the negative control of the growths in place: the parsers of the corpus,
// with the setting on, give the results of the engine, and with the library changed in one way each they do not.
func TestGrowthInPlaceDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "growths in place", Src: growthGrammar, Inputs: growthInputs}}
	opts := growthOn
	if got := codegentest.TSParsersMismatches(t, node, cases, opts, nil); len(got) != 0 {
		t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
	}
	for _, m := range growthMutants {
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
