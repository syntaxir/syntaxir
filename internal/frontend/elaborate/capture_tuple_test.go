package elaborate_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
)

// TestCaptureTupleMarks pins, in the text form of the Core IR, the shape of a rule that makes the tuple
// of its captures in the parts of its body and the mark of each part of the body of a
// rule, a repetition or an operand (spec/core-ir/modules.md, Shape).
func TestCaptureTupleMarks(t *testing.T) {
	const rest = "\nrule t = d:[0-9]\nrule _m = \"a\" \"b\"\n"
	for _, tc := range []struct {
		src    string
		finish string
		marks  []string // the marked nodes of the body in order: the first word of the line and the mark
	}{
		{`rule main = l:t "-" r:t / t`, "(elems,k=1,mode=2,tuple)", []string{"choice own", "call wrap"}},
		{`rule main = (l:t "-" / "x" / y:t)?`, "(elems,k=1,mode=2,tuple)", []string{"opt own", "choice own", "lit wrap", "capture wrap"}},
		{`rule main = (l:t "-") #recover(skip="!") / t*`, "(elems,k=1,mode=2,tuple)", []string{"choice own", "recover own", "repeat wrap"}},
		{`rule main = _m / x:t`, "(elems,k=1,mode=2,tuple)", []string{"choice own", "capture wrap"}},
		// The body of a repetition, whose shape the element has (core.Shape.Element).
		{`rule main = (l:t "-" / t)*`, "", []string{"choice own", "call wrap"}},
		{`rule main = ((l:t "-")?)* $$`, "", []string{"opt own"}},
		{`rule main = (x:t / t)*`, "", nil},
		// A repetition that the action does not read builds no elements.
		{`rule main = (l:t "-" / t)* x:t => $x`, "", nil},
		// An operand without an action, and no other line of an Operators Rule.
		{"rule main = #operators {\n operand l:t \"-\" / t\n level { infix left (o:t \"+\" / \"-\") }\n}", "", []string{"choice own", "call wrap"}},
		{"rule main = #operators {\n operand l:t \"-\" / t => $l\n operand x:t / t\n}", "", nil},
		// No part makes a tuple, the body is one, or the rule has no capture: no marks.
		{`rule main = x:t / t`, "", nil},
		{`rule main = l:t (r:t "-" / t)`, "", nil},
		{`rule main = t "-" / t`, "", nil},
	} {
		m, err := elaborate.CoreFrom(coreProgram(t, tc.src+rest), false)
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		core.Analyze(m)
		if err := core.Verify(m); err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		var marks []string
		for _, l := range strings.Split(core.PrintNode(m, m.Rules[0].Body, true), "\n") {
			for _, mark := range []string{"own", "wrap"} {
				if strings.Contains(l, "scope-"+mark) {
					marks = append(marks, strings.Fields(l)[0]+" "+mark)
				}
			}
		}
		if !slices.Equal(marks, tc.marks) {
			t.Errorf("%s: marks %v, want %v\n%s", tc.src, marks, tc.marks, core.PrintNode(m, m.Rules[0].Body, true))
		}
		if tc.finish != "" && !strings.Contains(core.Print(m, true), " scope-value"+tc.finish) {
			t.Errorf("%s: no finish %s\n%s", tc.src, tc.finish, core.Print(m, true))
		}
	}
}
