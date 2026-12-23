package complexity

import (
	"strings"
	"testing"
)

// reentryPathCases are grammars in which a later alternative of the first alternative of the rule
// X re-enters the growth of the cycle through the left call R of its leader. e30, f4, h1 and k6
// cost quadratic units (TestReentryPathsScale).
//
//   - In the first three the leader examines input with a scanning K before it reaches X again,
//     in the third after an optional space and through the call of a rule of the cycle, so the
//     first step of the growth scans the parentheses that the alternative consumed, from each
//     position of the nesting. The paths that take the place of the one that re-enters
//     (reentryPaths, mutant "paths") do not begin with other characters than the alternative.
//   - In the next four the path that re-enters ends after T or K, which the comparison removes as
//     shared with the alternative, and which can consume a character with which the rest of the
//     alternative can begin; the path then runs the alternative again one position later
//     (contSpec.ended, mutant "shared").
//   - In the others the paths that examine input first begin with other characters, share their
//     first call with an alternative whose rest begins with other characters, or examine nothing
//     that scans.
//
// An empty reason leaves the reasons open.
var reentryPathCases = []struct {
	name, src string
	class     ComplexityClass
	reason    string
	mutant    string // the hook without which the grammar is classified linear
}{
	{"scanning call before the left call of the rule of the alternative", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 4:10 in rule X is not committing against the later alternative R \"+\" at 4:22 in rule X", "paths"}, // e30
	{"scanning call through a rule of the cycle", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X", "paths"}, // f4
	{"optional space before a call of a rule of the cycle that scans", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / C Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule C = " "?
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X", "paths"}, // h1
	{"shared optional character that the scan of the alternative reads", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = "-"?
rule U = V V
rule V = [-]*
`, ClassPoly, "can start again inside the input that the repetition [\\-]* at 7:10 in rule V examined", "shared"}, // k6
	{"shared optional character that the alternative reads next", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T "(" U ")" / R "+"
rule T = "("?
rule U = V V
rule V = [(]*
`, ClassPoly, "can start again inside the input that the repetition [(]* at 7:10 in rule V examined", "shared"}, // k8
	{"shared call of optional characters through a rule", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = S S
rule S = "-"?
rule U = V V
rule V = [-]*
`, ClassPoly, "can start again inside the input that the repetition [\\-]* at 8:10 in rule V examined", "shared"}, // k9
	{"shared call of optional characters before a literal", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = K "(" X ")" / R "+"
rule K = W W
rule W = "("?
`, ClassUnknown, "the alternative at 4:10 in rule X is not committing against the later alternative R \"+\" at 4:24 in rule X", "shared"}, // h9
	{"call that scans other characters", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [\[]*
`, ClassLinear, "", ""}, // f1
	{"scanning call after the left call", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / X "*" K
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassLinear, "", ""}, // f2
	{"call that scans spaces", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, "", ""}, // f5
	{"call that scans spaces, shared with the alternative", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = K "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, "", ""}, // f6
	{"shared call of other characters than the scan of the alternative", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = W W
rule W = [ ]*
rule U = V V
rule V = [-]*
`, ClassLinear, "", ""}, // k10
	{"no scanning source", `@start
rule main = X $$
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m"
`, ClassLinear, "", ""}, // e6
	{"scanning call after a literal", `@start
rule main = X $$ / "?" U "?" U
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m" U "!"
rule U = V V
rule V = [(mn]*
`, ClassLinear, "", ""}, // e11
}

// TestReentryPaths checks the class of each grammar in reentryPathCases, and that each grammar
// with a mutant is classified linear with that hook off.
func TestReentryPaths(t *testing.T) {
	defer func() { reentryPathsOn, endedSharedOn = true, true }()
	for _, tc := range reentryPathCases {
		c := classifySource(t, tc.src)
		if c.Class != tc.class {
			t.Errorf("%s: class %v, want %v\ncauses %v\nreasons %v", tc.name, c.Class, tc.class, c.Causes, c.Reasons)
			continue
		}
		if tc.reason != "" {
			found := false
			for _, r := range c.Reasons {
				found = found || strings.Contains(r.Message, tc.reason)
			}
			for _, r := range c.Causes {
				found = found || strings.Contains(r.Message, tc.reason)
			}
			if !found {
				t.Errorf("%s: no reason or cause contains %q\nreasons %v\ncauses %v", tc.name, tc.reason, c.Reasons, c.Causes)
			}
		}
		if tc.mutant == "" {
			continue
		}
		reentryPathsOn, endedSharedOn = tc.mutant != "paths", tc.mutant != "shared"
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s with mutant %s: class %v, want linear\nreasons %v", tc.name, tc.mutant, c.Class, c.Reasons)
		}
		reentryPathsOn, endedSharedOn = true, true
	}
}
