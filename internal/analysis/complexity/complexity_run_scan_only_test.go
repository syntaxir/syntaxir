package complexity

import (
	"testing"

	"syntaxir.dev/sxir/internal/middleend/corepass"
)

// calculatorWith returns the calculator of the README with the skip ws and the rule ws given by
// body, whose repetition is a run site: the recursion of main through the operand "(" e:main ")"
// walks it again from many positions.
func calculatorWith(body string) string {
	return `type Num = node[string]
type Bin = { Left Expr; Op node[string]; Right Expr }
type Expr ~ Bin | Num

@start
rule main Expr = #operators {
    skip ws
    operand num
    operand "(" e:main ")" => $e
    level additive { infix left "+" / "-" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
    level multiplicative { infix left "*" / "/" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
    level power { infix right "^" => Bin{Left: $lhs, Op: $op, Right: $rhs} }
}

rule num Num = ([0-9]+) #atomic
` + body + "\n"
}

// nestedWith returns a grammar whose rule e nests without a bound and evaluates ws again at one
// position at each level: on "(((" followed by spaces, every level ends its inner e where the
// parentheses end and tries ws ")" there, which scans the spaces and fails. The rule ws is given by
// body.
func nestedWith(body string) string {
	return "@start\nrule main = e\nrule e = \"(\" e? (ws \")\")?\n" + body + "\n"
}

// TestScanOnlyRunSites checks that a rule whose only repetition is a run site free of the
// environment, with an element that repeats nothing without a bound, is a scan-only rule: the
// records of the run site answer the evaluations of ws that each level of e makes again at one
// position, so the grammar is linear. A run site that is not free of the environment, one whose
// element holds a repetition without a bound, and the same grammar without run sites stay unknown.
func TestScanOnlyRunSites(t *testing.T) {
	for _, tc := range []struct {
		name, ws string
		linear   bool
	}{
		{"a literal of one character", `rule ws = " "*`, true},
		{"a choice of literals of one character", `rule ws = (" " / "\t")*`, true},
		{"a class, a scan site", `rule ws = [ ]*`, true},
		{"a run site that is not free of the environment", "var n int\nrule ws = (\" \" {n < 3})*", false},
		{"a run site whose element repeats without a bound", `rule ws = (" " "a"*)*`, false},
	} {
		c := classifySource(t, nestedWith(tc.ws))
		if linear := c.Class == ClassLinear; linear != tc.linear {
			t.Errorf("%s: class %v, want linear %v: %v %v", tc.name, c.Class, tc.linear, c.Reasons, c.Causes)
		}
	}
}

// TestOperatorsSkipSharedByLevels checks that the levels of an Operators Rule that end at one position
// share one evaluation of its skip, with or without run sites: the calculator is linear whatever its
// skip ws scans, where without the carry each level evaluated ws again and only a scan-only ws kept it
// linear.
func TestOperatorsSkipSharedByLevels(t *testing.T) {
	for _, ws := range []string{`rule ws = " "*`, `rule ws = (" " / "\t")*`, `rule ws = [ ]*`, `rule ws = (" " "a"*)*`} {
		for _, sw := range []corepass.SiteSwitches{{}, {NoRunSites: true}} {
			c := classifySourceWith(t, calculatorWith(ws), sw)
			if c.Class != ClassLinear {
				t.Errorf("%s, without run sites %v: class %v, want linear: %v %v", ws, sw.NoRunSites, c.Class, c.Reasons, c.Causes)
			}
		}
	}
}

// TestScanOnlyRunSitesMinimum checks that only a run site with minimum 0 makes a rule scan-only. Each
// level of e evaluates the call of sp again where the inner e ended, with its value: a walk of
// (" " / "\t")* takes the record of its start and copies nothing, while a walk of (" " / "\t")+ takes
// the record after its first iteration and copies the rest of the recorded list behind it, which
// costs the length of the run at each level. (A repetition of one character, " "* or " "+, is a scan
// site and no run site.)
func TestScanOnlyRunSitesMinimum(t *testing.T) {
	grammar := func(sp string) string {
		return "@start\nrule main = e\nrule e = \"(\" e? (s:sp \")\")?\nrule sp = " + sp + "\n"
	}
	for _, tc := range []struct {
		sp     string
		linear bool
	}{
		{`(" " / "\t")*`, true},
		{`(" " / "\t")+`, false},
	} {
		c := classifySource(t, grammar(tc.sp))
		if linear := c.Class == ClassLinear; linear != tc.linear {
			t.Errorf("sp = %s: class %v, want linear %v: %v %v", tc.sp, c.Class, tc.linear, c.Reasons, c.Causes)
		}
	}
}

// TestScanOnlyRunSitesNegativeControl checks that the run site is what makes the nested grammar with
// ws = " "* linear: compiled and classified without run sites, the same grammar is polynomial, since
// each level scans the spaces again.
func TestScanOnlyRunSitesNegativeControl(t *testing.T) {
	c := classifySourceWith(t, nestedWith(`rule ws = " "*`), corepass.SiteSwitches{NoRunSites: true})
	if c.Class != ClassPoly {
		t.Errorf("class %v without run sites, want polynomial", c.Class)
	}
}

// TestScanOnlyChoiceOfCharacters checks that a rule whose only repetition is a choice of
// one-character literals with minimum 0 is a scan-only rule exactly as the class of those characters
// is: (" " / "\t")* is a run site free of the environment with minimum 0 whose expression repeats
// nothing without a bound, and [ \t]* a scan site. In e = "a" e (sp "!")? / "b", each level of the
// recursion evaluates sp again where the inner e ended, and the records answer those evaluations, so
// the grammar is linear with either rule. When main = e sp? "y" $$ follows e instead, the option
// (sp "!")? shares the call of sp with one of its continuations and decides the other, "y", which
// makes it no committing unit ("A unit ... decides some of them and commits against the others ...
// is not" in spec/runtime/parsing.md); that holds for the class as for the choice, so both are
// polynomial there.
func TestScanOnlyChoiceOfCharacters(t *testing.T) {
	for _, tc := range []struct {
		main  string
		class ComplexityClass
	}{
		{"e $$", ClassLinear},
		{"e", ClassLinear},
		{`e sp "y" $$`, ClassLinear},
		{`e sp? "y" $$`, ClassPoly},
	} {
		for _, sp := range []string{`(" " / "\t")*`, `[ \t]*`} {
			src := "@start\nrule main = " + tc.main + "\nrule e = \"a\" e (sp \"!\")? / \"b\"\nrule sp = " + sp + "\n"
			if c := classifySource(t, src); c.Class != tc.class {
				t.Errorf("main = %s, sp = %s: class %v, want %v: %v %v", tc.main, sp, c.Class, tc.class, c.Reasons, c.Causes)
			}
		}
	}
}
