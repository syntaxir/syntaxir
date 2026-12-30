package examinedref_test

import (
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/examinedref"
)

// sourceInfoParts matches what the expected values of codegentest.CaptureTupleCases write besides the
// elements: the captures in lookaheads, which are no elements, the names of captures, rules and types.
var sourceInfoParts = regexp.MustCompile(` &\w+:"[^"]*"(@\w+)?|\w+:|@\w+|\bN\b`)

// TestReferenceCaptureTuple checks the values that the reference gives on the grammars of
// codegentest.CaptureTupleCases, whose expected values the tests of the backends check too.
func TestReferenceCaptureTuple(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.CaptureTupleCases() {
		if strings.Contains(tc.Src, "$x[0]") {
			// The reference does not index a node; TestReferenceActionValues reads the elements with
			// $x.Value[0].
			continue
		}
		g, err := enginetest.ParseGrammar(tc.Src)
		if err != nil {
			t.Fatalf("%s: %v", tc.Name, err)
		}
		for i, in := range tc.Inputs {
			got, err := examinedref.Value(g, "main", in)
			if want := sourceInfoParts.ReplaceAllString(tc.Want[i], ""); err != nil || got != want {
				t.Errorf("%s %q: got %s (%v), want %s", tc.Name, in, got, err, want)
			}
		}
	}
}

// TestReferenceCaptureTupleRecovered checks the values of recovered expressions, worked out by hand
// from the table of Capture in spec/language/parser-expressions.md.
func TestReferenceCaptureTupleRecovered(t *testing.T) {
	t.Parallel()
	const rules = "\nrule w = [0-9]\n"
	for _, tc := range []struct{ src, in, want string }{
		{`rule main = (l:w "-" r:w) #recover(skip=[^;]+)`, "1-2", `("1" "-" "2")`},
		{`rule main = (l:w "-" r:w) #recover(skip=[^;]+)`, "1+2", `(error)`},
		{`rule main = (l:w "-" r:w / w) #recover(skip="!")`, "1", `("1")`},
		{`rule main = (l:w "-" r:w / w) #recover(skip="!")`, "!", `(error)`},
		{`rule main = (l:main "-" r:w) #recover(skip="!") / w`, "1-2", `(("1") "-" "2")`},
		{`rule main = (l:main "-" r:w) #recover(skip="!") / w`, "!", `(error)`},
		// A recovered expression without a value has none either way.
		{`rule main = l:w "-" / (-"z") #recover(skip="!")`, "!", `(nil)`},
		{`rule main = l:w "-" / (-"z") #recover(skip="!")`, "z", `(nil)`},
		{"rule main = #operators {\n    operand (l:w \"-\" r:w) #recover(skip=\"!\") / w\n    level { infix left \"+\" }\n}", "1-2+!", `(("1" "-" "2") "+" (error))`},
		{`rule main = ((l:w "-" r:w) #recover(skip="!") / w)* $$`, "1-2!3", `([("1" "-" "2") (error) ("3")])`},
	} {
		g, err := enginetest.ParseGrammar(tc.src + rules)
		if err != nil {
			t.Fatalf("%s: %v", tc.src, err)
		}
		if got, err := examinedref.Value(g, "main", tc.in); err != nil || got != tc.want {
			t.Errorf("%s %q: got %s (%v), want %s", tc.src, tc.in, got, err, tc.want)
		}
	}
}
