package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// neverFailGrammars are the eight Operators Rule grammars of the random search that the classifier
// answered Unknown because it checked every unit of an Operators Rule. Each has an operand that
// always succeeds, so no right operand of a part fails, and no part fails after a cut.
var neverFailGrammars = []struct{ name, src string }{
	{"random search: right-associative infix of optional parts, then left infix", `@start
rule main = (E "!" / E "?" / ";")* $$
rule D = "-"?
rule X = "-"?
rule E = #operators {
    operand "-"?
    level {
        infix right ")"? ")"?
    }
    level {
        infix left [ab] "b"
    }
}
`},
	{"random search: left infix before a right infix with a cut and optional parts", `@start
rule main = (X E ";" / X)* $$
rule D = "a" "-"
rule X = ")"
rule E = #operators {
    operand "b" "-"?
    operand "a"*
    level {
        infix left "("
        infix right "+"? #cut
    }
}
`},
	{"random search: none infix with optional parts and a cut, two levels", `@start
rule main = E $$
rule D = "b"
rule X = "b"
rule E = #operators {
    operand ")"
    operand "a"*
    level {
        infix none ")"? "-"* #cut
    }
    level {
        infix none "(" "b"
    }
}
`},
	{"random search: none infix with a repeated operator after an optional operand", `@start
rule main = E $$
rule D = "a"?
rule X = "(" "b"
rule E = #operators {
    operand "("*
    level {
        infix none "-"* "("?
        infix left ("a" / ")")
    }
}
`},
	{"random search: right infix, then left infix with a cut and an optional operand", `@start
rule main = (E / ";")* $$
rule D = "+"? [ab]
rule X = ")"
rule E = #operators {
    operand "+"
    operand "-"?
    level {
        infix right "("
        infix left ")" "-"? #cut
    }
}
`},
	{"random search: right infix, then none infix and postfix after repeated operands", `@start
rule main = (E / ";")* $$
rule D = ("b" / "+")
rule X = ("a" / "a") "-"
rule E = #operators {
    operand "+"
    operand "+"
    operand "-"*
    level {
        infix right "("
    }
    level {
        infix none [ab]
        postfix [ab]
    }
}
`},
	{"random search: right infix, then postfix with a cut after an optional operand", `@start
rule main = (E / ";")* $$
rule D = (")" / "-") "("
rule X = ("a" / "-") "b"
rule E = #operators {
    operand [ab] [ab] "-"
    operand ")"*
    level {
        infix right "-"
        postfix [ab] #cut
    }
}
`},
	{"random search: right infix, then postfix with an optional part", `@start
rule main = (E / ";")* $$
rule D = "+"
rule X = "+"
rule E = #operators {
    operand "("*
    level {
        infix right "-"
        postfix ")"? "+"
    }
}
`},
	{"a cut in the skip does not fail the rule", `@start
rule main = E $$
rule E = #operators {
    skip "x"? #cut "y"?
    operand "-"*
    level {
        infix right "("
        postfix ")"? "+"
    }
}
`},
	{"postfix part needs no right operand", `@start
rule main = E $$
rule E = #operators {
    operand "a"
    level {
        postfix "-"* "!"?
        postfix "-"
    }
}
`},
}

func classOf(t *testing.T, src string) complexity.ComplexityClass {
	t.Helper()
	g, err := enginetest.ParseGrammar(src)
	if err != nil {
		t.Fatal(err)
	}
	c, err := complexity.ClassifyComplexityControlled(starttest.MarkAll(g), "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.Class
}

// neverFailControls are grammars that cost more than a linear time, which the classifier answers
// something else than Linear, and which a wrong proof that an Operators Rule cannot fail would
// answer Linear. A mutant that counts an operand that calls the rule as one that always succeeds
// (selfOperandOn off) and one that lets a part have items that can fail after its #cut (cutAfterOn
// off) each answer Linear for the control of their own.
var neverFailControls = []struct {
	name, src, unit, middle, suffix string                           // the input is n repeats of unit, middle and n of suffix
	mutate                          func(*complexity.NeverFailHooks) // the condition that the control pins
}{
	{"an operand that calls the rule", `@start
rule main = E $$
rule D = "+" ")"
rule X = "+"
rule E = #operators {
    operand "(" E ")"
    level {
        infix right ("a" / [ab]) "("
        prefix ([ab] / "(")
    }
}
`, "(a", "", "", func(h *complexity.NeverFailHooks) { h.SelfOperand = false }},
	{"an item that can fail after a cut", `@start
rule main = E $$
rule D = ("+" / [ab]) [ab]?
rule X = "b"*
rule E = #operators {
    operand ")"? #cut
    operand "b"? ("a" / "a") "("
    level {
        prefix "a" [ab]*
        infix right #cut ")"? "a"
    }
    level {
        infix left "b" #cut ("(" / "(")
        postfix "a"? #cut "-"
    }
}
`, "a", "", "", func(h *complexity.NeverFailHooks) { h.CutAfter = false }},
	// Each activation of E ends its operand before the blanks and scans them in its skip before it
	// tries the operator parts. A carry never passes out of an activation, and the #cut keeps the
	// repetition of the skip from being a skip-run site, so no record shares the walks: each of the
	// n activations walks the n blanks again. The blanks come after the "n", where an operator would
	// be: blanks right after the last "(" would be consumed by the skip before the operand of the
	// innermost activation, and the activations around would end after them and scan nothing.
	{"a scan in the skip of nested activations", `@start
rule main = E "?"
rule E = #operators {
    skip (" " #cut)*
    operand "(" E / "n"?
    level a { infix right "^" }
    level p { postfix "!" }
}
`, "(", "n", " ", func(h *complexity.NeverFailHooks) { h.SkipGate = false }},
	// The part "a" with its lookahead matches at each "a" of abab…, its lookahead scans the rest of
	// the input, and the part "ab" wins the selection: the round abandons the scan and the next
	// round repeats it. The minimal units at 200, 400 and 800 characters are 10302, 40602 and
	// 161202. The same holds when the winner is a sequence, when the scan is in a called rule and
	// when the skip scans too.
	{"a part that loses the selection after its lookahead scanned", `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix "a" &("b" [a-z]*); postfix "ab" } }
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
	{"a part that loses the selection to a sequence", `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix "a" &("b" [a-z]*); postfix "a" "b" } }
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
	{"a part that loses the selection after a scan in a called rule", `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix x; postfix "ab" } }
rule x = "a" &("b" [a-z]*)
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
	{"a part that loses the selection after a lookahead of a called rule scanned", `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix "a" &r; postfix "ab" } }
rule r = "b" [a-z]*
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
	{"a part that loses the selection after an iteration scanned", `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix "a" ("b" [a-z]* "!")*; postfix "ab" } }
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
	{"a part that loses the selection beside a skip that scans", `@start
rule main = e $$
rule e = #operators { skip " "*; operand ""; level { postfix "a" &("b" [a-z]*); postfix "ab" } }
`, "ab", "", "", func(h *complexity.NeverFailHooks) { h.SelectionLoss = false }},
}

// TestOperatorsNeverFailMutants checks the two conditions of the proof that an Operators Rule
// cannot fail: each control is not classified Linear, and the mutant that proves a rule not to
// fail on a wrong ground classifies it Linear, which the condition prevents. That the controls
// grow faster than linearly is TestOperatorsNeverFailControlsGrow, of the long tier.
func TestOperatorsNeverFailMutants(t *testing.T) {
	for _, c := range neverFailControls {
		t.Run(c.name, func(t *testing.T) {
			if got := classOf(t, c.src); got == complexity.ClassLinear {
				t.Fatalf("classified linear, want another class")
			}
			h := complexity.DefaultNeverFail()
			c.mutate(&h)
			restore := h.Set()
			got := classOf(t, c.src)
			restore()
			if got != complexity.ClassLinear {
				t.Errorf("the mutant classified %v, want linear: the control does not test the condition", got)
			}
		})
	}
}

// TestOperatorsNeverFailPostfixPrecision pins the precision of a postfix part: it has no right
// operand, so a postfix part that cannot fail after a source is an unfailing unit whether or not
// the rule can fail (here the operand "a" can fail). Without it the unit is checked against the
// sibling part "-", which begins as it does.
func TestOperatorsNeverFailPostfixPrecision(t *testing.T) {
	src := neverFailGrammars[len(neverFailGrammars)-1].src
	if got := classOf(t, src); got != complexity.ClassLinear {
		t.Fatalf("classified %v, want linear", got)
	}
	h := complexity.DefaultNeverFail()
	h.PostfixFree = false
	defer h.Set()()
	if got := classOf(t, src); got == complexity.ClassLinear {
		t.Errorf("without the exemption of a postfix part the grammar is still linear: the pin tests nothing")
	}
}

// TestOperatorsSelectionPrecision pins the precision of the selection. A part with a source of its
// own that loses the selection is checked against the other parts of its round only when it can
// examine input beyond its own match (overruns), and then passes the check against a part that
// begins with other characters: the part "a" &("b" [a-z]*) scans ahead, but the part "c" never
// matches where it does. The parts "-"* "!"?, "-"* "("? and ")"? "-"* #cut of the grammars that
// the scale test runs examine one character past their match at most, so the input that they
// examine lies in that of the part that wins; with overrunGate off they are checked against the
// other parts, which begin as they do or after their empty match.
func TestOperatorsSelectionPrecision(t *testing.T) {
	disjoint := `@start
rule main = e $$
rule e = #operators { operand "x"; level { postfix "a" &("b" [a-z]*); postfix "c" } }
`
	if got := classOf(t, disjoint); got != complexity.ClassLinear {
		t.Fatalf("a part that scans ahead beside a disjoint part: classified %v, want linear", got)
	}
	for _, name := range []string{
		"postfix part needs no right operand",
		"random search: none infix with a repeated operator after an optional operand",
		"random search: none infix with optional parts and a cut, two levels",
	} {
		t.Run(name, func(t *testing.T) {
			src := ""
			for _, g := range neverFailGrammars {
				if g.name == name {
					src = g.src
				}
			}
			if src == "" {
				t.Fatalf("no grammar %q", name)
			}
			if got := classOf(t, src); got != complexity.ClassLinear {
				t.Fatalf("classified %v, want linear", got)
			}
			h := complexity.DefaultNeverFail()
			h.OverrunGate = false
			defer h.Set()()
			if got := classOf(t, src); got == complexity.ClassLinear {
				t.Errorf("without the overrun gate the grammar is still linear: the pin tests nothing")
			}
		})
	}
}

// TestOperatorsSkipOverrunChecked pins that a skip that examines input beyond its own match is no
// gap of the exemption of a scan in the skip: an option of the skip that fails after a scan, here
// after a call of the Operators Rule itself or after [a-z]*, is a unit of its own, which is checked
// against what follows the skip, the operator parts included, and is not committing against them.
// The exemption concerns only the unit of an operator part, which the other parts of its round
// follow after the same evaluation of the skip.
func TestOperatorsSkipOverrunChecked(t *testing.T) {
	for _, src := range []string{`@start
rule main = E $$
rule E = #operators {
    skip ("(" E ")")?
    operand "x"
    level { infix left "+" }
}
`, `@start
rule main = E $$
rule E = #operators {
    skip ("(" [a-z]* ")")?
    operand ""
    level { postfix "a"; postfix "(" }
}
`} {
		if got := classOf(t, src); got == complexity.ClassLinear {
			t.Errorf("classified linear:\n%s", src)
		}
	}
}

// TestOperatorsEmptyPrefixChecked pins that the operand items after a prefix part that matches
// nothing need no check of the part's unit: the lookahead, option or repetition through which the
// part overruns, in the part or in a rule that it calls, is checked against what follows it in the
// part and then the part's right operand, which parses the same operand items at the same
// position, and is not committing against them. Each case requires the cause of that check, at
// the overrunning unit, besides a class that is not Linear: the grammars are also Unknown for the
// nesting of units that are not committing through the recursion of the rule, which no hook
// isolates, so the class alone would not show a loss of the check.
func TestOperatorsEmptyPrefixChecked(t *testing.T) {
	for _, c := range []struct{ name, part, rules, cause string }{
		{"lookahead", `&("b" [a-z]*)`, "", `what follows the lookahead &("b" [a-z]*)`},
		{"option", `("b" [a-z]* "!")?`, "", `what follows the option ("b" [a-z]* "!")?`},
		{"repetition", `("b" [a-z]* "!")*`, "", `what follows the repetition ("b" [a-z]* "!")*`},
		{"called rule", `R`, "rule R = (\"b\" [a-z]* \"!\")?\n", `what follows the option ("b" [a-z]* "!")?`},
	} {
		src := "@start\nrule main = e $$\nrule e = #operators { operand \"x\"; level { infix left \"\"; prefix " +
			c.part + " } }\n" + c.rules
		g, err := enginetest.ParseGrammar(src)
		if err != nil {
			t.Fatal(err)
		}
		cx, err := complexity.ClassifyComplexityControlled(starttest.MarkAll(g), "main", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cx.Class == complexity.ClassLinear {
			t.Errorf("%s: classified linear", c.name)
		}
		found := false
		for _, x := range cx.Causes {
			found = found || strings.Contains(x.Message, c.cause)
		}
		if !found {
			t.Errorf("%s: no cause names %q\ncauses %v", c.name, c.cause, cx.Causes)
		}
	}
}

// TestOperatorsSelectionKnownLoss pins a known loss of precision of the selection check, so that a
// later gain shows here. The lookahead of the part "a" scans only the "a"s after a "b", and the
// next round needs a "b" after its own "a", where that scan stopped, so the scans do not overlap:
// the minimal units at 200, 400 and 800 characters of abab… are 501, 1001 and 2001. The part
// overruns and begins as the part "ab" does, and the first characters do not tell the overlap, so
// the classifier answers Unknown.
func TestOperatorsSelectionKnownLoss(t *testing.T) {
	const src = `@start
rule main = e $$
rule e = #operators { operand ""; level { postfix "a" &("b" "a"*); postfix "ab" } }
`
	if got := classOf(t, src); got != complexity.ClassUnknown {
		t.Errorf("classified %v, want unknown: if it is linear now, the precision improved; update the pin", got)
	}
}

// skipFreeGrammars are grammars whose skip scans and whose parts "^" and "!" can fail after that
// scan, which the classifier answers Linear only because the other parts of a round share its skip
// and the enclosing levels take the carry, so that only what follows a refusal is checked. Each has
// the probe families of its input: n repeats of unit, then middle and n repeats of suffix.
var skipFreeGrammars = []struct {
	name, src string
	inputs    []struct{ unit, middle, suffix string }
}{
	{
		// The control "a scan in the skip of nested activations" without its nesting operand: no
		// enclosing activation evaluates the skip again, so only what follows the rule examines the
		// blanks again, once.
		name: "a scan in the skip without nesting",
		src: `@start
rule main = E "?"
rule E = #operators {
    skip (" " #cut)*
    operand "n"?
    level a { infix right "^" }
    level p { postfix "!" }
}
`,
		inputs: []struct{ unit, middle, suffix string }{
			{"", "n", " "}, {"n ^ ", "n", " "}, {"n! ", "n", " "}, {" ", "n", " "},
		},
	},
	{
		// The rule nests through a call, but the call is followed by ")", which no skip precedes
		// inside an operand: what follows a refusal in the inner activation is that ")", where the
		// inner expression ended, before the blanks that its skip scanned. It examines one character,
		// so it is committing, and the enclosing activation evaluates its own skip only after the ")".
		name: "a scan in the skip of activations nested in parentheses",
		src: `@start
rule main = E "?"
rule E = #operators {
    skip (" " #cut)*
    operand "(" E ")" / "n"?
    level a { infix right "^" }
    level p { postfix "!" }
}
`,
		inputs: []struct{ unit, middle, suffix string }{
			{"(", "n", " )"}, {"(", "n ", ")"}, {"( ", "n", ") "}, {"(n ^ ", "n", ")"},
		},
	},
}

// TestOperatorsNeverFailSkipPrecision pins the precision of a scan in the skip: a part that can
// fail after the skip scanned input is an unfailing unit when it cannot fail after a source of its
// own, since the other parts of its round share the skip, and it is checked only against what
// follows a refusal (the control "a scan in the skip of nested activations" fails that check).
// Without the exemption the unit is checked against the other parts of the round as well.
func TestOperatorsNeverFailSkipPrecision(t *testing.T) {
	for _, g := range skipFreeGrammars {
		t.Run(g.name, func(t *testing.T) {
			if got := classOf(t, g.src); got != complexity.ClassLinear {
				t.Fatalf("classified %v, want linear", got)
			}
			h := complexity.DefaultNeverFail()
			h.SkipFree = false
			defer h.Set()()
			if got := classOf(t, g.src); got == complexity.ClassLinear {
				t.Errorf("without the exemption of a scan in the skip the grammar is still linear: the pin tests nothing")
			}
		})
	}
}

// TestOperatorsSkipCutIsLocal checks on every backend that a #cut in the skip of an Operators Rule
// does not fail the rule: the skip is evaluated as a lookahead is, so the skip "a" #cut "b" on the
// input "ac" fails, skips nothing, and the operand "ac" matches. The proof that a rule cannot fail
// (operatorsNeverFail) relies on it.
func TestOperatorsSkipCutIsLocal(t *testing.T) {
	const src = "@start\nrule main = E $$\nrule E = #operators {\n    skip \"a\" #cut \"b\"\n    operand \"ac\"\n    level { infix left \"+\" }\n}\n"
	p, err := complexitytest.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range complexitytest.Backends {
		for _, in := range []string{"ac", "ac+ac"} {
			if c, err := complexitytest.StepsLenient(p, in, b, complexitytest.Cap); err != nil || c.ParseErr != nil {
				t.Errorf("%s: %q: %v, parse error %v", complexitytest.BackendName(b), in, err, c.ParseErr)
			}
		}
	}
}

// neverFailGuards are grammars that violate exactly one hypothesis of the Lemma 4 claim "Units that
// cannot fail" (spec/proofs/linear-cost.md) and are not known to be super-linear. The hypothesis is
// kept because the proof needs it, not because a witness exists, so each grammar must classify
// non-Linear today and Linear with that hypothesis switched off. Whether the hypotheses are needed
// is open: about 40,000 random operators grammars with each mutant gave no super-linear case.
var neverFailGuards = []struct {
	name, src string
	mutate    func(*complexity.NeverFailHooks)
}{
	{
		// The first operand commits the choice after "a", so a later operand never rescues the rule:
		// the rule can fail, which is the case "the rule cannot fail" of the claim excludes.
		name: "a #cut in an operand before the total one",
		src: `@start
rule main = E $$
rule E = #operators {
    operand "a" #cut "-"
    operand "-"*
    level {
        prefix "a"? ")"*
    }
}
`,
		mutate: func(h *complexity.NeverFailHooks) { h.LooseCut = false },
	},
	{
		// The prefix part can match nothing and carries a #cut, so it is rejected as a cut failure:
		// the third cut failure of the claim, a part rejected for matching nothing.
		name: "a prefix part that can match nothing and has a #cut",
		src: `@start
rule main = E $$
rule E = #operators {
    operand "-"* [ab]* #cut
    level {
        prefix #cut "-"*
    }
}
`,
		mutate: func(h *complexity.NeverFailHooks) { h.EmptyCut = false },
	},
}

func TestOperatorsNeverFailGuards(t *testing.T) {
	for _, c := range neverFailGuards {
		t.Run(c.name, func(t *testing.T) {
			if got := classOf(t, c.src); got == complexity.ClassLinear {
				t.Fatalf("classified linear: the hypothesis is not guarded")
			}
			h := complexity.DefaultNeverFail()
			c.mutate(&h)
			defer h.Set()()
			if got := classOf(t, c.src); got != complexity.ClassLinear {
				t.Errorf("classified %v without the hypothesis, want linear: the guard tests nothing", got)
			}
		})
	}
}

// TestOperatorsSkipCutPassedAtOperatorPosition checks that a skip whose #cut is passed before an
// operator part, and that then fails, skips nothing and does not fail the expression.
func TestOperatorsSkipCutPassedAtOperatorPosition(t *testing.T) {
	const src = "@start\nrule main = E $$\nrule E = #operators {\n    skip \"a\" #cut \"b\"\n    operand \"x\"\n    level { infix left \"a+\" }\n    level { prefix \"a-\" }\n}\n"
	p, err := complexitytest.Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range complexitytest.Backends {
		for _, in := range []string{"xa+x", "a-x", "xa+a-x"} {
			if c, err := complexitytest.StepsLenient(p, in, b, complexitytest.Cap); err != nil || c.ParseErr != nil {
				t.Errorf("%s: %q: %v, parse error %v", complexitytest.BackendName(b), in, err, c.ParseErr)
			}
		}
	}
}

// siblingRestartGrammars are Operators Rules whose operator parts both evaluate the rule Ident
// after the dot, so the source [a-z]+ starts again at a position where an earlier part iterated
// (spec/proofs/linear-cost.md, "Restarts in the parts of a round"). Where condition 2 checks a part
// that can fail after a source against the others, the parts pass the calls of Ident alike; where
// it checks neither part of a pair, because neither can fail after a source or overruns, the pair
// is unchecked, and the activations at its sibling indices number at most J - 1 for each other
// one, J being the greatest number of parts that a round or head evaluates. A round evaluates the
// postfix parts of every level, and a head the prefix parts. In the last, the second alternative
// of main evaluates E again, and the activation in its second part is at a sibling index whose
// partner lies in the second part of the first evaluation, not at the first activation there
// (spec/proofs/linear-cost.md, "Reference links"). In the eight parts that call a rule, the
// activations of W at the b are sibling repeats, each a root of its own in the reference parse
// (the remark after "Descent in the reference parse"). Each stays linear: the input is "x" and then
// unit repeated, or unit repeated and then "x" when prefix is set.
var siblingRestartGrammars = []struct {
	name, src, unit string
	prefix          bool
}{
	{"a part that can fail checked against one that cannot", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Ident; postfix "." Name "(" ")" } }
rule Name = Ident
rule Ident = [a-z]+
`, ".abc()", false},
	{"two parts that cannot fail and do not overrun", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Ident; postfix "." "q"? Ident } }
rule Ident = [a-z]+
`, ".qbc", false},
	{"two unchecked parts in two levels", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Ident }; level { postfix "." "q"? Ident } }
rule Ident = [a-z]+
`, ".qbc", false},
	{"three parts whose last pair is unchecked", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Ident "(" ")"; postfix "." Ident; postfix "." Ident "!"? } }
rule Ident = [a-z]+
`, ".abc", false},
	{"two unchecked prefix parts of a head", `@start
rule main = E $$
rule E = #operators { operand "x"?; level { prefix "." Ident; prefix "." "q"? Ident } }
rule Ident = [a-z]+
`, ".qbc", true},
	{"an unchecked part with a cut", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." #cut Ident; postfix "." "q"? Ident } }
rule Ident = [a-z]+
`, ".qbc", false},
	{"an unchecked pair evaluated again by a later alternative", `@start
rule main = E "!" / E $$
rule E = #operators { operand "x"; level { postfix "." Ident; postfix "." "q"? Ident } }
rule Ident = [a-z]+
`, ".qbc", false},
	{"eight unchecked parts whose repeats are roots", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Id; postfix "." "a" Id; postfix "." "aa" Id; postfix "." "aaa" Id; postfix "." "aaaa" Id; postfix "." "aaaaa" Id; postfix "." "aaaaaa" Id; postfix "." "aaaaaaa" Id } }
rule Id = W
rule W = [a-z]+
`, ".aaaaaaaab", false},
}

// siblingCheckedGrammars are parts of one round that condition 2 checks against one another and
// that the classifier rejects. In the first, the part that can fail after a source is checked
// against "." "q"? Ident, whose first characters after the dot meet those of Name. In the second,
// the parts call the Operators Rule R, which contains a scanning source, so they can fail after
// one (spec/runtime/parsing.md, condition 2), and the check fails as in the first; the same parts
// with a plain repetition in place of R are the second of siblingRestartGrammars.
var siblingCheckedGrammars = []struct{ name, src string }{
	{"a part that can fail beside an unchecked pair", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." Name "(" ")"; postfix "." Ident; postfix "." "q"? Ident } }
rule Name = Ident
rule Ident = [a-z]+
`},
	{"parts that call an Operators Rule with a scanning source", `@start
rule main = E $$
rule E = #operators { operand "x"; level { postfix "." R; postfix "." "q"? R } }
rule R = #operators { operand "b"*; level { postfix "x"* } }
`},
}

// TestOperatorsSiblingChecksRejected pins the class and the reason of siblingCheckedGrammars.
func TestOperatorsSiblingChecksRejected(t *testing.T) {
	for _, g := range siblingCheckedGrammars {
		t.Run(g.name, func(t *testing.T) {
			pg, err := enginetest.ParseGrammar(g.src)
			if err != nil {
				t.Fatal(err)
			}
			c, err := complexity.ClassifyComplexityControlled(starttest.MarkAll(pg), "main", nil)
			if err != nil {
				t.Fatal(err)
			}
			if c.Class != complexity.ClassUnknown {
				t.Fatalf("classified %v, want unknown", c.Class)
			}
			found := false
			for _, r := range c.Reasons {
				if strings.Contains(r.Message, `is not committing against the operator part "." "q"?`) {
					found = true
				}
			}
			if !found {
				t.Fatalf("no reason names the check against the part with \"q\"?: %v", c.Reasons)
			}
		})
	}
}

// TestOperatorsSiblingRestartsLinear pins the class of siblingRestartGrammars; that their cost grows
// linearly is TestOperatorsSiblingRestartsScale, of the long tier.
func TestOperatorsSiblingRestartsLinear(t *testing.T) {
	for _, g := range siblingRestartGrammars {
		t.Run(g.name, func(t *testing.T) {
			if got := classOf(t, g.src); got != complexity.ClassLinear {
				t.Fatalf("classified %v, want linear", got)
			}
		})
	}
}
