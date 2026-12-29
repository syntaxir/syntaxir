package actionlower_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	irbuild "syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/middleend/actionlower"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// TestRecords pins which actions may record a value besides the struct that is their result: those that
// make another struct or read a field, whose zero value may be a struct, and not those that read only
// captures. A read of a position may record: a struct may declare a field of that name.
func TestRecords(t *testing.T) {
	for _, c := range []struct {
		action string
		want   bool
	}{
		{`Out{N: 1}`, false},
		{`Out{A: In{N: 1}}`, true},
		{`Out{A: $x.B}`, true},
		{`$x.B`, true},
		{`$x.B.N == 0`, true},
		{`list($x)`, false},
		{`map(list($x), (e) => e.B)`, true},
		{`list(In{N: 1})`, true},
		{`len($y)`, false},
		{`text($y)`, false},
		{`$y.Start`, true},
		{`$y.End`, true},
		{`$z.$c`, false},
		{`Out{N: $y.End - $y.Start}`, true},
	} {
		src := "type In = { N int }\ntype Out = { A In; B In; N int }\nrule main = (x:out y:word z:named) => " + c.action + "\n" +
			"rule out Out = \"o\" => Out{N: 1}\nrule word = [a-z]+\nrule named = c:word \"!\"\n"
		g, err := compiletest.Parse(src)
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		prog, err := compiletest.Compile(g, check.Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		m, err := irbuild.CoreFrom(prog, false)
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		l, err := actionlower.Lower(m.Rules[0].Finish.Action, actionlower.Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.action, err)
		}
		if got := action.Records(l.Module, l.Func); got != c.want {
			t.Errorf("%s: records = %v, want %v", c.action, got, c.want)
		}
	}
}
