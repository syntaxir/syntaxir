//go:build !sxir_budget_controls_reference

package document_test

import (
	"errors"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// documentCountsBelowFresh lists the grammars of documentCountCases whose first Document parse counts
// fewer units than an ordinary parse of the same text from scratch: the ordinary parse defers the first
// memoization of a rule at a position and evaluates the rule again at the next call there, and it
// memoizes no transient rule, while a Document stores every evaluation and memoizes the transient rules
// too. Every other grammar counts the same total in both.
//
// Past the 16 iterations and the 64 characters at which the sites of an ordinary parse turn hot, a
// Document keeps the records of its sites from the start, so that a walk of a site at a position where
// an earlier walk of the same site went, which the ordinary parse did not record, takes the record in a
// Document. Two scan sites that walk the same text keep their records apart.
var documentCountsBelowFresh = map[string]bool{"left recursion": true, "deferred memoization": true, "transient rule": true, "long nested run sites": true,
	"list of left recursion": true, "list of left recursion twice": true}

var documentCountCases = []struct{ name, grammar, input string }{
	{"literal", "rule main = \"abcd\"+", "abcdabcd"},
	{"class repetition", "rule main = [a-z]*", "abc"},
	{"repeat or class", "rule main = [a-z]#repeat(5,) / [a-z]*", "abc"},
	{"rules", "rule main = item (\",\" item)* $$\nrule item = word / num\nrule word = [a-z]+\nrule num = [0-9]+", "ab,12,c"},
	{"left recursion", "rule main = expr $$\nrule expr = expr \"+\" term / term\nrule term = [0-9]+", "1+2+3"},
	// The repetition is recorded, and in the second grammar the second alternative resumes the run that
	// the first recorded.
	{"list of left recursion", "rule main = stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+", strings.Repeat("1+2;", 17)},
	{"list of left recursion twice", "rule main = stmt* \"!\" / stmt* $$\nrule stmt = expr \";\"\nrule expr = expr \"+\" term / term\nrule term = [0-9]+", strings.Repeat("1+2;", 17)},
	{"recovery", `rule main = ("a" @error("need a") #recover(skip=.))* $$`, "aab"},
	// r calls only a leader, which every parse memoizes at once, so that r's second call evaluates r's
	// body again only where the first call stored no result.
	{"deferred memoization", "rule main = (r \"x\" / r \"y\") $$\nrule r = e \"!\"\nrule e = e \"a\" / \"a\"", "aaaa!y"},
	{"transient rule", "rule main = (w \"x\" / w \"y\") $$\nrule w = \"a\"*", "aaaay"},
	// Past the 16 iterations and the 64 characters at which the sites of an ordinary parse turn hot.
	{"long run site", "rule main = (item \",\")* $$\nrule item = [a-z] [a-z]", strings.Repeat("ab,", 30)},
	{"long scan site", "rule main = [a-z]* \"!\" / [a-z]* \"?\"", strings.Repeat("a", 80) + "?"},
	{"long nested run sites", "rule main = (\"abcde\"* \"!\" / \"abcde\")* \"y\"", strings.Repeat("abcde", 20) + "y"},
}

// TestChargeDocumentDefaultCount compares the units that the first parse of a Document counts against
// the default limit, read from the budget control when the parse has ended, with the units of an ordinary
// parse of the same text from scratch (the smallest explicit limit under which it does not fail on the
// limit): spec/runtime/parsing.md requires the first at most the second. The test also pins which grammars
// count strictly less (documentCountsBelowFresh), so that a change to the store policy of either parse
// shows here.
func TestChargeDocumentDefaultCount(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range documentCountCases {
		prog := mustCompile(t, c.grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			fresh := uint64(0)
			for l := uint64(1); l < 1<<20; l++ {
				_, err := prog.ParseWith("main", c.input, ParseOptions{Backend: b, Limits: runtime.Limits{Compute: l}})
				var le *runtime.LimitError
				if !errors.As(err, &le) || le.Kind != runtime.LimitCompute {
					fresh = l
					break
				}
			}
			d, err := prog.NewDocumentWith("main", c.input, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			var counted uint64
			if _, err := d.ParseWithCapture(d.ParseDefaults(), func(p *state.Parser, n value.Node, err error) error {
				if p.Control != nil {
					counted = p.Control.Used - p.Control.Doc
				}
				return err
			}); errors.Is(err, runtime.ErrLimit) {
				t.Fatalf("%s %v: %v", c.name, b, err)
			}
			switch below := documentCountsBelowFresh[c.name]; {
			case counted > fresh:
				t.Errorf("%s %v: a Document counts %d against the default limit, more than the %d of a parse from scratch", c.name, b, counted, fresh)
			case below && counted == fresh:
				t.Errorf("%s %v: a Document counts the %d units of a parse from scratch, expected fewer", c.name, b, counted)
			case !below && counted < fresh:
				t.Errorf("%s %v: a Document counts %d against the default limit, fewer than the %d of a parse from scratch", c.name, b, counted, fresh)
			}
		}
	}
}
