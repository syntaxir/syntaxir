package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
)

// sharedCopyCase is a grammar whose rule r nests to the depth of the input and tries, at the end of
// each level, an expression that shares its first calls with what follows. One with a hook is
// linear without the rule of the hook, and costs about n^2 on n letters a, n letters b and end. A
// control has no hook, is linear and costs about n.
type sharedCopyCase struct {
	name, src string
	hook      string
	end       string
}

func (c sharedCopyCase) input(n int) string {
	return strings.Repeat("a", n) + strings.Repeat("b", n) + c.end
}

// sharedCopyCases returns the grammars of TestSharedCopyClasses and TestSharedCopyScale.
func sharedCopyCases() []sharedCopyCase {
	// g returns the grammar in which follow comes after the levels of r, each of which ends with try.
	g := func(follow, try string, rules ...string) string {
		return "@start\nrule main = r " + follow + " $$\nrule w = [b]+\nrule r = \"a\" r? " + try + "\n" +
			strings.Join(append(rules, ""), "\n")
	}
	return []sharedCopyCase{
		// The alternative copies in an action between the calls that it shares and its failure.
		{name: "action of a called rule", hook: "actionMarks", end: "ce",
			src: g(`w "ce"`, `(s "d" / "")`, `rule s = x:(w "c") => text($x) + "y"`)},
		{name: "inline action", hook: "actionMarks", end: "ce",
			src: g(`w "ce"`, `((x:(w "c") => text($x) + "y") "d" / "")`)},
		{name: "inline action before a choice", hook: "actionMarks", end: "ce",
			src: g(`w "ce"`, `((x:(w "c") => text($x) + "y") ("d" / "f") / "")`)},
		{name: "inline action in an option", hook: "actionMarks", end: "ce",
			src: g(`w "ce"`, `((x:(w "c") => text($x) + "y") "d")?`)},
		{name: "inline action before a word", hook: "actionMarks", end: "cde",
			src: g(`w "cde"`, `((x:(w "c") => text($x) + "y") "df" / "")`)},
		{name: "action that visits a list", hook: "actionMarks", end: "ce",
			src: g(`w "ce"`, `(s "d" / "")`, `rule s = x:w "c" => foldl(0, $x, (n, e) => n + 1)`)},

		// The alternative and the continuation evaluate one copy each on what the calls that they
		// share matched.
		{name: "predicate", hook: "sharedCopies",
			src: g(`w`, `(x:w &{text($x) + "y" == "q"})?`)},
		{name: "predicate that visits a list", hook: "sharedCopies",
			src: g(`w`, `(x:w &{foldl(0, $x, (n, e) => n + 1) < 0})?`)},
		{name: "predicates of two rules that call each other", hook: "sharedCopies",
			src: "@start\nrule main = r w $$\nrule w = [b]+\nrule r = \"a\" s? (x:w &{text($x) + \"y\" == \"q\"})?\n" +
				"rule s = \"a\" r? (x:w &{text($x) + \"z\" == \"q\"})?\n"},
		{name: "member of a captured node", hook: "sharedCopies",
			src: g(`n`, `(z:n &{text($z.$x) + "y" == "q"})?`, `rule n = x:w`)},
		{name: "text of a captured node", hook: "sharedCopies",
			src: g(`w`, `(y:n &{text($y) + "y" == "q"})?`, `rule n = w`)},
		{name: "predicate in a lookahead", hook: "sharedCopies",
			src: g(`w`, `(x:w !(&{text($x) + "y" == "q"} / ""))?`)},
		{name: "predicate after a shared literal", hook: "sharedCopies", end: "c",
			src: g(`w "c"`, `(x:w "c" &{text($x) + "y" == "q"})?`)},
		{name: "predicate after a longer shared literal", hook: "sharedCopies", end: "cd",
			src: g(`w "cd"`, `(x:w "cd" &{text($x) + "y" == "q"} / "")`)},
		{name: "predicate in a called rule", hook: "sharedCopies",
			src: g(`w`, `u`, `rule u = (y:w &{text($y) + "y" == "q"})?`)},
		{name: "action before a predicate that fails", hook: "sharedCopies",
			src: g(`w`, `(s:(x:w => text($x) + "y") &{false})?`)},
		{name: "action of a rule that another calls", hook: "sharedCopies",
			src: g(`w`, `(s &{false})?`, `rule s = t`, `rule t = x:w => text($x) + "y"`)},
		{name: "action between two shared calls", hook: "sharedCopies", end: "cz",
			src: g(`w "c" "z"`, `((x:w => text($x) + "y") "c" "d")?`)},
		{name: "step of a growth", hook: "sharedCopies",
			src: "@start\nrule main = s w $$\nrule w = [b]+\nrule s = s x:w &{text($x) + \"y\" == \"q\"} / \"a\" s / \"a\"\n"},
		{name: "step of a growth through another rule", hook: "sharedCopies",
			src: "@start\nrule main = s w $$\nrule w = [b]+\nrule s = t / \"a\" s / \"a\"\nrule t = s x:w &{text($x) + \"y\" == \"q\"}\n"},
		{name: "action on the value of an Operators Rule", hook: "sharedCopies",
			src: g(`w`, `(e {false})?`, "rule e = #operators {\n\toperand w\n\tlevel l { infix left _|_ }\n} => text($value) + \"y\"")},
		{name: "action of an operand", hook: "sharedCopies",
			src: g(`w`, `(e {false})?`, "rule e = #operators {\n\toperand x:w => text($x) + \"y\"\n\tlevel l { infix left _|_ }\n}")},
		{name: "element of a list in a lambda", hook: "sharedCopies",
			src: g(`w`, `(x:w {foldl(false, list($x), (a, e) => a || text(e) + "y" == "q")})?`)},
		{name: "accumulator of a fold in a lambda", hook: "sharedCopies",
			src: g(`w`, `(x:w {foldl(text($x), list("y"), (a, e) => a + e) == "q"})?`)},
		// The copy reads the accumulator alone, which holds $x from the second step on.
		{name: "value of the body of a fold in its accumulator", hook: "sharedCopies",
			src: "type T = {\n\tA node[_]\n\tB string\n}\n@start\nrule main = r w $$\nrule w = [b]+\nrule r = z:\"z\"* \"a\" r? (x:w " +
				"{foldl(T{A: $z, B: \"\"}, list(\"1\", \"2\"), (a, e) => T{A: $x, B: text(a.A) + \"y\"}).B == \"q\"})?\n"},

		{name: "predicate that the continuation does not evaluate", end: "c",
			src: g(`(x:w &{text($x) + "y" != "q"} "d" / w "c")`, `""`)},
		{name: "predicate in a repetition, on other input each time", end: "c",
			src: g(`(x:w &{text($x) + "y" != "q"} "d" / w "c")*`, `""`)},
		{name: "predicate that copies nothing",
			src: g(`w`, `(x:w &{text($x) == "q"})?`)},
		{name: "predicate on a capture before the shared call",
			src: "@start\nrule main = r w $$\nrule w = [b]+\nrule r = x:([c]+)? &{text($x) + \"y\" != \"q\"} \"a\" r? (w \"d\")?\n"},
		{name: "predicate that copies a capture before the shared call and reads another",
			src: "@start\nrule main = r w $$\nrule w = [b]+\nrule r = y:\"z\"* \"a\" r? (x:w {text($x) != \"\" && text($y) + \"q\" == \"r\"})?\n"},
		{name: "fold over a list before the shared call that reads another capture",
			src: "@start\nrule main = r w $$\nrule w = [b]+\nrule r = y:\"z\"* \"a\" r? (x:w {foldl(text($x) == \"q\", $y, (a, e) => a)})?\n"},
		{name: "predicate that both evaluate before the shared call",
			src: "@start\nrule main = r w $$\nrule w = [b]+\nrule r = \"a\" y:[c]* r? ({text($y) + \"q\" != \"\"} y:w \"d\")?\n"},
		{name: "predicates that both evaluate only after other input",
			src: "@start\nrule main = r $$\nrule w = [b]+\n" +
				"rule r = (\"a\"+ (x:w \"c\" {text($x) + \"y\" != \"q\"} \"d\" / x:w {text($x) + \"y\" != \"q\"}))*\n"},
		{name: "action that copies nothing", end: "ce",
			src: g(`w "ce"`, `(s "d" / "")`, `rule s = x:(w "c") => text($x)`)},
		{name: "action in an alternative that does not nest", end: "e",
			src: g(`(s "d" / w "e")`, `""`, `rule s = x:(w "c") => text($x) + "y"`)},
	}
}

// TestSharedCopyClasses checks the classes of sharedCopyCases, and that each refused grammar is
// linear without the rule that refuses it (the mutant).
func TestSharedCopyClasses(t *testing.T) {
	for _, g := range sharedCopyCases() {
		c := visitClass(t, g.src)
		if linear := c.Class == complexity.ClassLinear; linear != (g.hook == "") {
			t.Errorf("%s: class %v, want linear %v\ncauses %v\nreasons %v", g.name, c.Class, g.hook == "", c.Causes, c.Reasons)
		}
		if g.hook == "" {
			continue
		}
		restore := complexity.SetSharedCopyRule(g.hook, false)
		c = visitClass(t, g.src)
		restore()
		if c.Class != complexity.ClassLinear {
			t.Errorf("%s without %s: class %v, want linear", g.name, g.hook, c.Class)
		}
	}
}

// TestCopiesBeyondCost checks grammars that the rule on repeated copies refuses although no input
// is known on which they cost more than about n: the rule looks at what a unit and a continuation
// can evaluate, not at how often they do. Each is linear without the rule (the mutant).
func TestCopiesBeyondCost(t *testing.T) {
	for _, g := range []struct{ name, src string }{
		{"predicate before the end of the word", `@start
rule main = (k n "!" / n "?") $$
rule k = "aa"
rule n = x:(k "a"? "c"*) &{text($x) + "y" != "q"}
`},
		{"action before the end of the word", `@start
rule main = (k n "!" / n "?") $$
rule k = "aa"
rule n = x:(k "a"? "c"*) => text($x) + "y"
`},
		// The path t X of R takes the place of the one through X "+", and ends where it reaches
		// the alternative again.
		{"action on a path that ends at the alternative", `@start
rule main = X $$ / "?" t "?" T
rule R = "n" / t X "*"
rule X = (t "d" / T "e") ")" / R "+"
rule t = x:T => text($x) + "y"
rule T = S
rule S = [b]*
`},
		{"action at the end of a rule before the end of the word", `@start
rule main = r $$
rule k = [b]+
rule r = x:k ("aa" r "!" / "a"?) => text($x) + "y"
`},
		// The step of the growth ends its path at the end of s, whose action copies.
		{"action at the end of the rule of a step", `@start
rule main = s $$
rule s = (s y:("ab" [c]*) "!" / "x" s "a" / "x") => text($y) + "y"
`},
		// $x holds the growth of s, and with it the calls of w in its steps.
		{"capture around a growth", `@start
rule main = x:s w {text($x) + "y" != "q"} $$
rule w = [b]+
rule s = s w "z" / "a"
`},
		// $x holds the first of the two shared calls, which p evaluates after s.
		{"capture that ends between two shared calls", `@start
rule main = x:p "c" {text($x) + "y" != "q"} $$
rule w = [b]+
rule p = s w
rule s = s w "c" "z" / "a"
`},
		// $x holds the call of w of the inner evaluation of r, though the value of r is a constant.
		{"capture around a call in which the continuation starts", `@start
rule main = r $$
rule w = [b]+
rule r = "a" x:r? (y:w {text($x) + text($y) == "q"} "z" / w "c") => "1"
`},
	} {
		if c := visitClass(t, g.src); c.Class == complexity.ClassLinear {
			t.Errorf("%s: linear, want refused", g.name)
		}
		restore := complexity.SetSharedCopyRule("sharedCopies", false)
		c := visitClass(t, g.src)
		restore()
		if c.Class != complexity.ClassLinear {
			t.Errorf("%s without the rule: class %v, want linear", g.name, c.Class)
		}
	}
}

// TestSharedCopyMessages checks that a cause that comes from a copy names what is copied again, not
// input that is examined again.
func TestSharedCopyMessages(t *testing.T) {
	want := map[string]string{
		"actionMarks":  "copied, which can then be copied again",
		"sharedCopies": "again, which again copies what the calls or literals that the two share matched",
	}
	for _, g := range sharedCopyCases() {
		for _, c := range visitClass(t, g.src).Causes {
			if !strings.Contains(c.Message, want[g.hook]) || strings.Contains(c.Message, "examined") {
				t.Errorf("%s: cause %q, want it to contain %q", g.name, c.Message, want[g.hook])
			}
		}
	}
}
