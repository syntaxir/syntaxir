package complexity

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// reentryPathCases are grammars in which a later alternative of the first alternative of the rule
// X re-enters the growth of the cycle through the left call R of its leader. e30, f4, h1, k6, b8,
// c5, c3, e11, g1 and j1 cost quadratic units (TestReentryPathsScale).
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
//   - In the next eight the alternative begins with a word, and the path that re-enters consumes
//     a character of it before it ends, so the alternative runs again at a later position,
//     though the word would exclude a path that examined nothing more there (wordExcludes,
//     mutant "word").
//   - In the next nine the path that re-enters ends after a call that the comparison removes as
//     shared, and the alternative reads something before the end of that call: a capture, or the
//     beginning of a line or of the input. The alternative takes other steps when it runs again
//     after the call, and calls V at another position (readsEarlier, mutant "reads"). In the
//     ninth, the binding also makes V a call that reads a variable, for which the path that
//     re-enters is not left out at all.
//   - In j1, j2 and j5 a call or literal before the alternative in its rule can consume input,
//     and the alternative reads a capture that begins there. The call of X that the growth makes
//     where the alternative stands starts after the input of that call, reads another value, and
//     calls V at another position (readsStart, mutant "start").
//   - In the others the paths that examine input first begin with other characters, share their
//     first call with an alternative whose rest begins with other characters, or examine nothing
//     that scans.
//
// A reason is looked for in the reasons and, for a polynomial class, in the causes; an empty one
// leaves them open.
var reentryPathCases = []struct {
	name, src string
	class     ComplexityClass
	reason    string
	mutant    string // the hook without which the grammar is classified linear
	degree    int    // the degree of a polynomial class
}{
	{"scanning call before the left call of the rule of the alternative", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 4:10 in rule X is not committing against the later alternative R \"+\" at 4:22 in rule X", "paths", 0}, // e30
	{"scanning call through a rule of the cycle", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X", "paths", 0}, // f4
	{"optional space before a call of a rule of the cycle that scans", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / C Y "*"
rule Y = K X
rule X = "(" X ")" / R "+"
rule C = " "?
rule K = W W
rule W = [(]*
`, ClassUnknown, "the alternative at 5:10 in rule X is not committing against the later alternative R \"+\" at 5:22 in rule X", "paths", 0}, // h1
	{"shared optional character that the scan of the alternative reads", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = "-"?
rule U = V V
rule V = [-]*
`, ClassPoly, "can start again inside the input that the repetition [\\-]* at 7:10 in rule V examined", "shared", 2}, // k6
	{"shared optional character that the alternative reads next", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T "(" U ")" / R "+"
rule T = "("?
rule U = V V
rule V = [(]*
`, ClassPoly, "can start again inside the input that the repetition [(]* at 7:10 in rule V examined", "shared", 2}, // k8
	{"shared call of optional characters through a rule", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = S S
rule S = "-"?
rule U = V V
rule V = [-]*
`, ClassPoly, "can start again inside the input that the repetition [\\-]* at 8:10 in rule V examined", "shared", 2}, // k9
	// h9 measures linear, accepted loss: 1375 units for 100 opening parentheses and "n", 5500 for
	// 400.
	{"shared call of optional characters before a literal", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = K "(" X ")" / R "+"
rule K = W W
rule W = "("?
`, ClassUnknown, "the alternative at 4:10 in rule X is not committing against the later alternative R \"+\" at 4:24 in rule X", "shared", 0}, // h9
	{"word consumed by an optional call", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "aa" U ")" / R "+"
rule M = "a" / ""
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 7:10 in rule V examined", "word", 2}, // b8
	{"word consumed by an optional literal", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "aa" U ")" / R "+"
rule M = "a"?
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 7:10 in rule V examined", "word", 2}, // b9
	{"word consumed by a call with another optional character", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "aa" U ")" / R "+"
rule M = "a" / "b"?
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 7:10 in rule V examined", "word", 2}, // b11
	{"word of two literals consumed by an optional call", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "a" "a" U ")" / R "+"
rule M = "a" / ""
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 7:10 in rule V examined", "word", 2}, // b13
	{"word before a negative lookahead consumed by an optional literal", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "aa" !K U ")" / R "+"
rule K = [x]
rule M = "a"?
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 8:10 in rule V examined", "word", 2}, // b15
	{"word consumed by two optional calls", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M N X "*"
rule X = "aaa" U ")" / R "+"
rule M = "a"?
rule N = "a"?
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 8:10 in rule V examined", "word", 2}, // b17
	{"word after a shared optional space consumed by an optional call", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T M X "*"
rule X = T "aa" U ")" / R "+"
rule T = " "?
rule M = "a" / ""
rule U = V V
rule V = [-a]*
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 8:10 in rule V examined", "word", 2}, // c3
	// b12 measures linear, accepted loss.
	{"word of other characters consumed by an optional call", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / M X "*"
rule X = "ab" U ")" / R "+"
rule M = "a" / ""
rule U = V V
rule V = [-ab]*
`, ClassPoly, "can start again inside the input that the repetition [\\-ab]* at 7:10 in rule V examined", "word", 2}, // b12
	// The six grammars below measure linear, accepted loss.
	{"word whose second character a lookahead of the optional call excludes", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = [a] "a" U ")" / R "+"
rule M = "a" !"a" / ""
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd1
	{"optional call after a lookahead of the word", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = [a] "a" U ")" / R "+"
rule M = !"aa" "a"?
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd2
	{"optional call after a positive lookahead", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = [a] "a" U ")" / R "+"
rule M = &"ab" "a" / ""
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd3
	{"alternative after a negative lookahead", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = !"ab" [a] U ")" / R "+"
rule M = &"ab" "a" / ""
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd4
	{"alternative after a positive lookahead, optional call with a lookahead", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = &"aa" [a] U ")" / R "+"
rule M = ("a" !"a")?
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd5
	{"shared optional call before a negative lookahead", `@start
rule main = X $$ / "?" U "?" U
rule U = V V
rule V = [-a]*
rule R = "n" / M X "*"
rule X = M !"aa" U ")" / R "+"
rule M = "a"?
`, ClassPoly, "can start again inside the input that the repetition [\\-a]* at 4:10 in rule V examined", "", 2}, // dd10
	{"call that scans other characters", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [\[]*
`, ClassLinear, "", "", 0}, // f1
	{"scanning call after the left call", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / X "*" K
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [(]*
`, ClassLinear, "", "", 0}, // f2
	{"call that scans spaces", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, "", "", 0}, // f5
	{"call that scans spaces, shared with the alternative", `@start
rule main = X $$ / "?" K "?" K
rule R = "n" / K X "*"
rule X = K "(" X ")" / R "+"
rule K = W W
rule W = [ ]*
`, ClassLinear, "", "", 0}, // f6
	{"shared call of other characters than the scan of the alternative", `@start
rule main = X $$ / "?" T "?" T / "?" U "?" U
rule R = "n" / T X "*"
rule X = T U ")" / R "+"
rule T = W W
rule W = [ ]*
rule U = V V
rule V = [-]*
`, ClassLinear, "", "", 0}, // k10
	{"word that a negative lookahead excludes before an optional literal", `@start
rule main = X $$ / "?" U "?" U
rule R = "n" / !"aa" "a"? X "*"
rule X = "aa" U ")" / R "+"
rule U = V V
rule V = [-a]*
`, ClassLinear, "", "", 0}, // b4
	{"no scanning source", `@start
rule main = X $$
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m"
`, ClassLinear, "", "", 0}, // e6
	{"scanning call after a literal", `@start
rule main = X $$ / "?" U "?" U
rule X = "(" X ")" "y" / R "+" / "n"
rule R = X "*" / "m" U "!"
rule U = V V
rule V = [(mn]*
`, ClassLinear, "", "", 0}, // e11
	{"predicate on the text of the shared optional call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = c:T ("c" &{ text($c) == "-" })? V ")" / R "+"
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // c5
	{"predicate on the position of a capture before the alternative", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = c:"" (T ("c" &{ $c.Start % 3 == 0 })? V ")" / R "+")
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // c3
	{"predicate on whether the shared call matched", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = c:T (!{ $c == nil } "c" / "") V ")" / R "+"
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // e7
	{"capture of the second of two shared calls", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$ / "5" P "?" P
rule R = "n" / P T X "*"
rule X = P c:T ("c" &{ $c != nil })? V ")" / R "+"
rule P = "+"?
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // e8
	{"capture in a rule that the alternative looks into", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = Q V ")" / R "+"
rule Q = c:T ("c" &{ $c != nil })?
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // e10
	{"predicate before the shared call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = c:"" ({ $c.Start % 3 == 0 } T "c" / T) V ")" / R "+"
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "reads", 0}, // e11
	{"beginning of a line before the shared call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = (^ T "c" / T) V ")" / R "+"
rule T = "-"?
rule V = "c" W / "\n" X
rule W = S S
rule S = [-c\n]*
`, ClassUnknown, "", "reads", 0}, // g1
	{"beginning of the input before the shared call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = (^^ T "c" / T) V ")" / R "+"
rule T = "-"?
rule V = "c" W / "\n" X
rule W = S S
rule S = [-c\n]*
`, ClassUnknown, "", "reads", 0}, // g2
	{"binding of a variable from a capture of the shared call", `var v bool
@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$ / "5" K "?" K
rule R = "n" / T X "*"
rule X = c:T {v := text($c) == "-"} K V ")" / R "+"
rule K = ("c" {v})?
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassUnknown, "", "", 0}, // g3
	{"shared optional call before an optional character", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = c:T "c"? V ")" / R "+"
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassLinear, "", "", 0}, // c6
	{"predicate on a capture after the shared call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = T c:[cd]? {$c != nil} V ")" / R "+"
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassLinear, "", "", 0}, // g4
	{"beginning of a line after the shared call", `@start
rule main = X $$ / "1" T "?" T / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / T X "*"
rule X = T (^ "c" / "") V ")" / R "+"
rule T = "-"?
rule V = "c" W / "\n" X
rule W = S S
rule S = [-c\n]*
`, ClassLinear, "", "", 0}, // g5
	{"predicate on the text of a call before the alternative", `@start
rule main = X $$ / "1" P "?" P / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = c:P (("c" &{ text($c) == "#" })? V ")" / R "+")
rule P = "#"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb#]*
`, ClassUnknown, "", "start", 0}, // j1
	{"predicate on whether an option before the alternative matched", `@start
rule main = X $$ / "1" P "?" P / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = c:"#"? (("c" &{ $c != nil })? V ")" / R "+")
rule P = "#"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb#]*
`, ClassUnknown, "", "start", 0}, // j2
	{"predicate on where the rule started", `@start
rule main = X $$ / "1" P "?" P / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = c:"" P (("c" &{ $c.Start % 3 == 0 })? V ")" / R "+")
rule P = "#"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb#]*
`, ClassUnknown, "", "start", 0}, // j5
	{"consuming call before an alternative that reads nothing", `@start
rule main = X $$ / "1" P "?" P / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = P ("c"? V ")" / R "+")
rule P = "#"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb#]*
`, ClassLinear, "", "", 0}, // j6
	{"predicate on a position where nothing before it consumes", `@start
rule main = X $$ / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = c:"" (("c" &{ $c.Start % 3 == 0 })? V ")" / R "+")
rule T = "-"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb]*
`, ClassLinear, "", "", 0}, // c4
	{"predicate on a capture that the alternative makes", `@start
rule main = X $$ / "1" P "?" P / "2" V $$ / "3" W "?" W / "4" V $$
rule R = "n" / X "*"
rule X = P (c:"c"? {$c == nil || true} V ")" / R "+")
rule P = "#"?
rule V = "c" W / "b" X
rule W = S S
rule S = [-cb#]*
`, ClassLinear, "", "", 0}, // j7
}

// TestReentryPaths checks the class of each grammar in reentryPathCases, and that each grammar
// with a mutant is classified linear with that hook off.
func TestReentryPaths(t *testing.T) {
	defer func() {
		reentryPathsOn, endedSharedOn, endedWordOn, endedReadsOn, startReadsOn = true, true, true, true, true
	}()
	for _, tc := range reentryPathCases {
		c := classifySource(t, tc.src)
		if c.Class != tc.class {
			t.Errorf("%s: class %v, want %v\ncauses %v\nreasons %v", tc.name, c.Class, tc.class, c.Causes, c.Reasons)
			continue
		}
		if d := classDegree(c); tc.degree != 0 && d != tc.degree {
			t.Errorf("%s: degree %d, want %d\ncauses %v", tc.name, d, tc.degree, c.Causes)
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
		endedWordOn, endedReadsOn, startReadsOn = tc.mutant != "word", tc.mutant != "reads", tc.mutant != "start"
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s with mutant %s: class %v, want linear\nreasons %v", tc.name, tc.mutant, c.Class, c.Reasons)
		}
		reentryPathsOn, endedSharedOn, endedWordOn, endedReadsOn, startReadsOn = true, true, true, true, true
	}
}

// TestReentryReads checks what capturesBefore finds before the first alternative of the choice in
// X, and whether readsCaptureOf finds that the alternative reads one of those captures. Each case
// but the controls depends on one branch of the two. In a repetition and in a line of an Operators
// Rule, the comparison keeps a path that re-enters the cycle for other reasons too (reentryPaths,
// restBounded), so no class shows those two branches.
func TestReentryReads(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		names     string
		consumes  bool
		reads     bool
	}{
		{"control: predicate on a capture before the alternative",
			`rule X = c:P ("c" &{ $c != nil } "v" / "+")`, "c", true, true},
		{"control: alternative that reads nothing",
			`rule X = c:P ("c" "v" / "+")`, "c", true, false},
		{"binding from a capture before the alternative",
			"var v bool\n" + `rule X = c:P ("c" {v := $c == nil} "v" {v} / "+")`, "c", true, true},
		{"capture around the alternative",
			`rule X = c:(P ("c" &{ $c != nil } "v" / "+"))?`, "c", true, true},
		{"repetition around the alternative",
			`rule X = (c:"" ("c" &{ $c.Start % 3 == 0 } "v" / "+"))*`, "c", true, true},
		{"line of an Operators Rule",
			`rule X = #operators { operand c:"" ("c" &{ $c.Start % 3 == 0 } "v" / "+"); level l { infix left "-" } }`, "c", true, true},
	} {
		g, err := parser.Parse(tc.src + "\nrule P = \"#\"?\n@start\nrule main = X $$\n")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		k, _, err := prepareBaseClassifier(starttest.MarkAll(g), "", nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		k.collect()
		i := slices.IndexFunc(k.units, func(u *unit) bool {
			return u.kind == unitAlt && u.rule == "X" && u.index == 0
		})
		if i < 0 {
			t.Fatalf("%s: no unit for the alternative", tc.name)
		}
		u := k.units[i]
		names, consumes := k.capturesBefore(u)
		if got := strings.Join(slices.Sorted(maps.Keys(names)), " "); got != tc.names || consumes != tc.consumes {
			t.Errorf("%s: captures %q before the alternative, consumes %v; want %q, %v", tc.name, got, consumes, tc.names, tc.consumes)
		}
		if got := k.readsCaptureOf(u.choice.Alts[u.index].Body, nil, names); got != tc.reads {
			t.Errorf("%s: the alternative reads one of them: %v, want %v", tc.name, got, tc.reads)
		}
	}
}

// TestLaterLeftPaths checks the paths that laterLeftPaths finds for the first alternative of the
// rule F, or of E without one, and the alternative after it: what follows each left call that the
// step can still make before it consumes input. A class does not show the end of a member's body or
// the refusal alone, since other checks refuse such grammars too.
func TestLaterLeftPaths(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		rule      string
		want      []string
		refused   bool
	}{
		{"after a lookahead", `rule E = E R "!" / &"x" (E "a" / "x")`, "E", []string{`"a" end E`}, false},
		{"after the choice", `rule E = (E R "!" / "") (E "a" / "x")`, "E", []string{`"a" end E`}, false},
		{"after the end of a member's body",
			`rule E = F (E "a" / "x")` + "\n" + `rule F = E R "!" / &"x"`, "F", []string{`"a" end E`}, false},
		{"two left calls in a row", `rule E = E R "!" / E "b" E "b" / "x"`, "E", []string{`"b" E "b" end E`}, false},
		{"predicate after the left call", `rule E = E R "!" / (E "b") { true } / "x"`, "E", []string{`"b" { true } end E`}, false},
		{"no left call", `rule E = E R "!" / "x"`, "E", nil, false},
		{"left call in a repetition", `rule E = E R "!" / (E "b")+ / "x"`, "E", nil, true},
		{"left call in a repetition with a fixed count", `rule E = E R "!" / (E "b") #repeat(2) / "x"`, "E", nil, true},
		{"left call in a lookahead", `rule E = E R "!" / &(E "b") "x" / "x"`, "E", nil, true},
	} {
		g, err := parser.Parse(tc.src + "\nrule R = R \"a\" / \"a\"\n@start\nrule main = E $$\n")
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		k, _, err := prepareBaseClassifier(starttest.MarkAll(g), "", nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		k.collect()
		i := slices.IndexFunc(k.units, func(u *unit) bool {
			return u.kind == unitAlt && u.rule == tc.rule && u.index == 0
		})
		if i < 0 {
			t.Fatalf("%s: no unit for the alternative", tc.name)
		}
		u := k.units[i]
		paths, ok := k.laterLeftPaths(u, u.choice.Alts[1].Body)
		if ok == tc.refused {
			t.Errorf("%s: followed %v, want %v", tc.name, ok, !tc.refused)
		}
		var got []string
		for _, p := range paths {
			var path []string
			for ; p != nil; p = p.next {
				for _, n := range p.items {
					path = append(path, k.showOf(n))
				}
				if p.next == nil {
					path = append(path, "end "+p.rule)
				}
			}
			got = append(got, strings.Join(path, " "))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: paths %q, want %q", tc.name, got, tc.want)
		}
	}
}
