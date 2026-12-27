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
var documentCountsBelowFresh = map[string]bool{"left recursion": true, "deferred memoization": true, "transient rule": true,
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

// TestChargeDocumentRecoveryFailure checks that a Document with recovery enabled counts the units of a
// parse from scratch when both passes fail: the strict pass counts its error, and the recovery pass,
// whose failure returns the strict error, builds and counts none, as in a parse from scratch
// (state.Parser.SyntaxError). The grammars store the same results in both parses, so that the totals
// are equal. The mutant that builds the error of the recovery pass counts one unit more.
func TestChargeDocumentRecoveryFailure(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	cases := []struct{ name, grammar, input string }{
		{"skip fails", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, "ac"},
		{"recovers then fails", `rule main = ("a" ";") #recover(skip="b"+) "!" $$`, "bb?"},
		{"insertion then fails", `rule main = "x" ";" #missing "y" $$`, "xz"},
	}
	for _, c := range cases {
		prog := mustCompile(t, c.grammar)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			opts := ParseOptions{Backend: b, MissingTokens: 8, Expectations: true}
			if _, err := prog.ParseWith("main", c.input, opts); !isSyntaxError(err) {
				t.Fatalf("%s %v: the parse from scratch returned %v; want a syntax error", c.name, b, err)
			}
			fresh := uint64(0)
			for l := uint64(1); l < 1<<20; l++ {
				o := opts
				o.Limits = runtime.Limits{Compute: l}
				_, err := prog.ParseWith("main", c.input, o)
				var le *runtime.LimitError
				if !errors.As(err, &le) || le.Kind != runtime.LimitCompute {
					fresh = l
					break
				}
			}
			for _, mut := range []int{0, state.PassRecoveryErrorBuilt} {
				o := opts
				o.Tune = state.Tuning{PassMut: mut}
				d, err := prog.NewDocumentWith("main", c.input, o)
				if err != nil {
					t.Fatal(err)
				}
				var counted uint64
				if _, err := d.ParseWithCapture(d.ParseDefaults(), func(p *state.Parser, n value.Node, err error) error {
					if p.Control != nil {
						counted = p.Control.Used - p.Control.Doc
					}
					return err
				}); !isSyntaxError(err) {
					t.Fatalf("%s %v mutant %d: the Document parse returned %v; want a syntax error", c.name, b, mut, err)
				}
				switch {
				case mut == 0 && counted != fresh:
					t.Errorf("%s %v: a Document whose passes both fail counts %d units; a parse from scratch counts %d", c.name, b, counted, fresh)
				case mut != 0 && counted == fresh:
					t.Errorf("%s %v: the mutant that builds the error counts the %d units of a parse from scratch", c.name, b, counted)
				}
			}
		}
	}
}

// isSyntaxError reports whether err is a syntax error of a failed parse.
func isSyntaxError(err error) bool {
	var se *value.SyntaxError
	return errors.As(err, &se)
}
