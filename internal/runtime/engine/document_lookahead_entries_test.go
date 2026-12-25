package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// reparseUnits parses the Document of c, first and after each of its edits, on back, and fails the test
// unless every parse gives what a parse of its text from scratch gives and counts at most its units.
func reparseUnits(t *testing.T, c codegentest.ReparseUnitsCase, back Backend) {
	t.Helper()
	prog := mustCompile(t, c.Grammar)
	o := ParseOptions{Backend: back, Unit: input.Bytes}
	d, err := prog.NewDocumentWith("main", c.Text, o)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= len(c.Edits); i++ {
		if i > 0 {
			e := c.Edits[i-1]
			if err := d.Edit(e.Start, e.End, e.Text); err != nil {
				t.Fatal(err)
			}
		}
		var fresh, doc uint64
		of := o
		of.ComputeReport = &fresh
		want, werr := prog.ParseWith("main", d.Text(), of)
		od := o
		od.ComputeReport = &doc
		got, gerr := d.ParseWith(od)
		if g, w := dump(t, got, gerr), dump(t, want, werr); g != w {
			t.Fatalf("parse %d: the Document parses\n%s\nwhere the parse from scratch gives\n%s", i, g, w)
		}
		if doc > fresh {
			t.Fatalf("parse %d: the Document counts %d units, the parse from scratch %d", i, doc, fresh)
		}
		if i == len(c.Edits) {
			t.Logf("last parse: units from scratch %d, of the Document %d", fresh, doc)
		}
	}
}

// TestDocumentLookaheadEntriesAnswerOutside checks that a parse of a Document that evaluates a memoized
// rule inside a lookahead stores an entry that answers the call outside the lookahead that follows
// (spec/runtime/parsing.md, Evaluations of Rules), so that a parse after edits counts at most the units
// of the parse from scratch (spec/runtime/documents.md, Bound, item 1) where an entry that lagged was
// dropped (codegentest.LookaheadEntryCases). Were the entry to answer only calls inside lookaheads, the
// call outside would evaluate the rule a second time, about doubling the units of the last parse.
func TestDocumentLookaheadEntriesAnswerOutside(t *testing.T) {
	for _, c := range codegentest.LookaheadEntryCases {
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) { reparseUnits(t, c, back) })
		}
	}
}

// TestDocumentFirstParseLookaheads checks that the first parse of a Document counts at most the units
// of the parse from scratch and gives the same result where memoized rules are called inside
// lookaheads (codegentest.LookaheadFirstParseCases), in growths, with recovered errors and with values
// that growths compare, and on cases without lookaheads beside them.
func TestDocumentFirstParseLookaheads(t *testing.T) {
	rec := "(\"a\" @error(\"need a\") #recover(skip=[b]))"
	e := "rule e []_ = (a:r \"+\" b:\"x\" => concat($a, list($b))) / (a:r \"-\" b:\"x\" => concat($a, list($b))) / (b:\"x\" => list($b))\n"
	cases := append([]codegentest.FirstParseUnitsCase(nil), codegentest.LookaheadFirstParseCases...)
	cases = append(cases, []codegentest.FirstParseUnitsCase{
		{Name: "growth", Grammar: "rule main = e $$\nrule e = e \"+\" t / t\nrule t = \"x\"", Text: "x" + strings.Repeat("+x", 200)},
		{Name: "growth alternatives", Grammar: "rule main = e $$\nrule e = e \"+\" t / e \"-\" t / t\nrule t = \"x\"", Text: "x" + strings.Repeat("-x", 200)},
		{Name: "nested growths", Grammar: "rule main = e $$\nrule e = e \"+\" f / f\nrule f = f \"*\" t / t\nrule t = \"(\" e \")\" / \"x\"", Text: "x" + strings.Repeat("*x+(x*x)", 60)},
		{Name: "indirect growth", Grammar: "rule main = a $$\nrule a = b \"x\" / \"y\"\nrule b = a \"z\" / a", Text: "y" + strings.Repeat("zx", 100)},
		{Name: "growth with recovery", Grammar: "rule main = e $$\nrule e = e \"+\" t / t\nrule t = \"x\" / " + rec, Text: "x" + strings.Repeat("+b", 100)},
		{Name: "item twice", Grammar: "rule main = (s / u)* $$\nrule s = item \".\"\nrule u = item \",\"\nrule item = " + rec + " z\nrule z = \"\"", Text: strings.Repeat("b,", 200)},
		{Name: "nested items", Grammar: "rule main = (s / u)* $$\nrule s = pair \".\"\nrule u = pair \",\"\nrule pair = item item\nrule item = " + rec + " z\nrule z = \"\"", Text: strings.Repeat("bb,", 100)},
		{Name: "item three times", Grammar: "rule main = (s / u / v)* $$\nrule s = item \".\"\nrule u = item \";\"\nrule v = item \",\"\nrule item = " + rec + " z\nrule z = \"\"", Text: strings.Repeat("b,", 200)},
		{Name: "item through a rule", Grammar: "rule main = (s / u)* $$\nrule s = w \".\"\nrule u = w \",\"\nrule w = item\nrule item = " + rec + " z\nrule z = \"\"", Text: strings.Repeat("b,", 200)},
		{Name: "list identity", Grammar: "rule main = e $$\n" + e + "rule r []_ = x:e => $x", Text: "x" + strings.Repeat("-x", 200)},
		{Name: "list copy", Grammar: "rule main = e $$\n" + e + "rule r []_ = x:e => concat($x)", Text: "x" + strings.Repeat("-x", 200)},
		{Name: "list through a memo", Grammar: "rule main = (e \"!\" / e) $$\n" + e + "rule r []_ = x:w => $x\nrule w []_ = x:e => concat($x)", Text: "x" + strings.Repeat("-x", 200)},
	}...)
	for _, c := range cases {
		prog := mustCompile(t, c.Grammar)
		for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(fmt.Sprintf("%s/%v", c.Name, back), func(t *testing.T) {
				fresh, doc := firstUnits(t, prog, c.Text, back)
				t.Logf("units: from scratch %d, first parse of the Document %d", fresh, doc)
				if doc > fresh {
					t.Errorf("the first parse of the Document counts %d units, the parse from scratch %d", doc, fresh)
				}
			})
		}
	}
}

// TestDocumentLookaheadEntryReplaysOutsideEvaluation checks that the entry that a Document stores for a
// call inside a lookahead replays, where a call outside it reuses the entry, the recovered errors and
// the expectations that an evaluation outside the lookahead records (codegentest.LookaheadReplayCases):
// the Document of the grammar with the lookahead reuses the entry, and fails with the error and its
// expectations, or succeeds with the recovered errors, that the grammar without the lookahead gives, as
// a parse from scratch of either does.
func TestDocumentLookaheadEntryReplaysOutsideEvaluation(t *testing.T) {
	for _, c := range codegentest.LookaheadReplayCases {
		with, outside := mustCompile(t, c.Grammar), mustCompile(t, c.Outside)
		for _, text := range c.Texts {
			for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
				t.Run(fmt.Sprintf("%s/%s/%v", c.Name, text, back), func(t *testing.T) {
					o := ParseOptions{Backend: back, Expectations: true}
					parse := func(prog *Program) (string, int) {
						d, err := prog.NewDocumentWith("main", text, o)
						if err != nil {
							t.Fatal(err)
						}
						v, perr := d.ParseWith(o)
						if perr == nil {
							t.Fatalf("the Document parses %q without an error, where k recovers errors", text)
						}
						return dump(t, v, perr), d.Stats().Reused
					}
					got, reused := parse(with)
					want, _ := parse(outside)
					if got != want {
						t.Errorf("with the lookahead the Document gives\n%s\nwhere the evaluation outside it gives\n%s", got, want)
					}
					v, ferr := with.ParseWith("main", text, o)
					if fresh := dump(t, v, ferr); fresh != got {
						t.Errorf("the Document gives\n%s\nwhere the parse from scratch gives\n%s", got, fresh)
					}
					if reused == 0 {
						t.Errorf("the Document reused no entry")
					}
				})
			}
		}
	}
}

// TestDocumentLookaheadKeepsExpectationsInside checks that the expectations that a Document's call
// inside a lookahead records, as outside it, stay with its entry: the call restores the lookaheads it set
// aside before it merges them into the enclosing record, which the lookahead leaves as it is. k is called
// only inside `&(k "!")` and records "b" and "c" at the farthest position, which the error of the parse
// must not name, as the parse from scratch does not.
func TestDocumentLookaheadKeepsExpectationsInside(t *testing.T) {
	prog := mustCompile(t, "rule main = s* $$\nrule s = &(k \"!\") \"x\" / \"y\"\nrule k = \"a\" (\"b\" / \"c\") / \"d\"")
	const text, want = "a?", `1:1: syntax error: expected end of input, "y"`
	for _, back := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(back.String(), func(t *testing.T) {
			o := ParseOptions{Backend: back, Expectations: true}
			_, ferr := prog.ParseWith("main", text, o)
			d, err := prog.NewDocumentWith("main", text, o)
			if err != nil {
				t.Fatal(err)
			}
			_, derr := d.ParseWith(o)
			if ferr == nil || derr == nil {
				t.Fatalf("the parses of %q succeed: from scratch %v, the Document %v", text, ferr, derr)
			}
			if ferr.Error() != want {
				t.Errorf("the parse from scratch fails with %q, want %q", ferr, want)
			}
			if derr.Error() != ferr.Error() {
				t.Errorf("the Document fails with %q, the parse from scratch with %q", derr, ferr)
			}
		})
	}
}
