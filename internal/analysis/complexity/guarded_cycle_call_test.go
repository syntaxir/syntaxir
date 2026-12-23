package complexity

import (
	"strings"
	"testing"
)

// guardedCycleCallCases are grammars whose alternative (X "z" / "ab") "c" of the leader X has the
// word "ab" and whose continuation calls Y, a rule of the cycle that guards its calls of the cycle
// with !"ab": on an input that begins with the word, the parse evaluates none of them, and every
// path of the continuation through Y ends at the lookahead.
var guardedCycleCallCases = []struct{ name, src string }{
	{"guarded calls of the cycle", `@start
rule main = X .* $$
rule X = (X "z" / "ab") "c" / Y "k"
rule Y = !"ab" (Y "m" / X "n" / "q")
`},
	{"guarded calls, the guarded rule can match nothing", `@start
rule main = X .* $$
rule X = (X "z" / "ab") "c" / Y "k"
rule Y = !"ab" (Y "m" / X "n" / "q" / "")
`},
	{"guarded calls, the leader can match nothing", `@start
rule main = X .* $$
rule X = (X "z" / "ab") "c" / Y "k" / ""
rule Y = !"ab" (Y "m" / X "n" / "q")
`},
	{"guarded calls at the end of the leader", `@start
rule main = X .* $$
rule X = (X "z" / "ab") "c" / Y
rule Y = !"ab" (Y "m" / X "n" / "")
`},
}

// TestGuardedCycleCall checks that the words of a unit do not exclude a continuation whose path
// ends at a negative lookahead behind a call of a rule of a left-recursion cycle
// (guardedCycleCallOn): the classifier gives the alternative of X as not committing against the
// alternative that calls Y, and without the rule it gives no such reason. Each grammar is refused
// through the alternatives of Y as well, so the class does not show the difference. The hook is a
// package variable, so the test does not run in parallel.
func TestGuardedCycleCall(t *testing.T) {
	defer func() { guardedCycleCallOn = true }()
	const reason = "the alternative at 3:10 in rule X is not committing against the later alternative Y"
	has := func(c *Complexity) bool {
		for _, r := range c.Reasons {
			if strings.Contains(r.Message, reason) {
				return true
			}
		}
		return false
	}
	for _, tc := range guardedCycleCallCases {
		guardedCycleCallOn = true
		c := classifySource(t, tc.src)
		if c.Class == ClassLinear || !has(c) {
			t.Errorf("%s: class %v, want the reason %q\nreasons %v", tc.name, c.Class, reason, c.Reasons)
		}
		guardedCycleCallOn = false
		if c := classifySource(t, tc.src); has(c) {
			t.Errorf("%s without the rule: the reason %q is given\nreasons %v", tc.name, reason, c.Reasons)
		}
	}
}

// TestGuardedCycleCallControls checks grammars that stay linear: a keyword excludes an identifier
// that begins with !keyword, in a rule on no left-recursion cycle, and a left-recursive expression
// whose body begins with the same lookahead, which fails at the keyword before its left call.
func TestGuardedCycleCallControls(t *testing.T) {
	const tail = "rule ident = !kw [a-z]+\nrule kw = (\"if\" / \"let\") !idc\nrule idc = [a-z]\n"
	for _, tc := range []struct{ name, src string }{
		{"identifier after a keyword", "@start\nrule main = stmt* $$\n" +
			"rule stmt = \"let\" !idc [ ]* ident \"=\" \";\" / ident \";\"\n" + tail},
		{"guarded left-recursive expression after a keyword", "@start\nrule main = stmt* $$\n" +
			"rule stmt = \"let\" !idc [ ]* ident \"=\" \";\" / E \";\"\n" +
			"rule E = !kw (E \"+\" ident / ident)\n" + tail},
	} {
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s: class %v, want linear\nreasons %v", tc.name, c.Class, c.Reasons)
		}
	}
}
