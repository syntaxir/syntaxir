package complexity

import (
	"strings"
	"testing"
)

// reentryPathCases are grammars in which a later alternative of the alternative "(" X ")" of the
// rule X re-enters the growth of the cycle through the left call R of its leader. In the first
// three the leader examines input with K before it reaches X again, in the third after an optional
// space and through the call of a rule of the cycle, so the first step of the growth scans the
// parentheses that the alternative consumed, from each position of the nesting: the cost is
// quadratic (TestReentryPathsScale), and the path through K, compared with the alternative, does
// not begin with other characters. In the others the paths that examine input first begin with
// other characters, share their first call with the alternative, or examine nothing that scans.
// An empty reason leaves the reasons open.
var reentryPathCases = []struct {
	name, src string
	class     ComplexityClass
	reason    string
}{
	{"scanning call before the left call of the alternative's rule", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 4:10 in rule X is not committing against the later alternative R \"+\" at 4:22 in rule X"}, // e30
	{"scanning call through a rule of the cycle", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X"}, // f4
	{"optional space before a call of a rule of the cycle that scans", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / C Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule C = " "?
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X"}, // h1
	{"call that scans other characters", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [\[]*
`, ClassLinear, ""}, // f1
	{"scanning call after the left call", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / X "*" K
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassLinear, ""}, // f2
	{"call that scans spaces", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, ""}, // f5
	{"call that scans spaces, shared with the alternative", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = K "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, ""}, // f6
	{"no scanning source", `@start
rule main = X $$
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m"
`, ClassLinear, ""}, // e6
	{"scanning call after a literal", `@start
rule main = X $$ / "?" U "?" U
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m" U "!"
rule U = V V
rule V = [(mn]*
`, ClassLinear, ""}, // e11
}

// TestReentryPaths checks the class of each grammar in reentryPathCases, and that without the
// paths that take the place of the one that re-enters (the mutant) the three quadratic grammars
// are classified linear.
func TestReentryPaths(t *testing.T) {
	for _, tc := range reentryPathCases {
		c := classifySource(t, tc.src)
		if c.Class != tc.class {
			t.Errorf("%s: class %v, want %v\ncauses %v\nreasons %v", tc.name, c.Class, tc.class, c.Causes, c.Reasons)
			continue
		}
		if tc.reason == "" {
			continue
		}
		found := false
		for _, r := range c.Reasons {
			found = found || strings.Contains(r.Message, tc.reason)
		}
		if !found {
			t.Errorf("%s: no reason contains %q\nreasons %v", tc.name, tc.reason, c.Reasons)
		}
	}
	defer func() { reentryPathsOn = true }()
	reentryPathsOn = false
	for _, tc := range reentryPathCases[:3] {
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s without the paths that examine input first: class %v, want linear\nreasons %v", tc.name, c.Class, c.Reasons)
		}
	}
}
