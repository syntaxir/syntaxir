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
