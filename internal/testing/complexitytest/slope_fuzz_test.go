package complexitytest

import (
	"runtime"
	"strings"
	"testing"
)

// TestSlopeGateGrowth holds the gate to grammars that grow, whose inputs the grammars reject, as
// the controls of Controls do not: each slope stays above grows on every backend, and the class of
// the grammar must allow for it. Seeds of the gate need not reach such a grammar, so a classifier
// that claims too little of one fails here first.
func TestSlopeGateGrowth(t *testing.T) {
	cases := []struct {
		name, source string
		input        func(int) string
		grows        float64
	}{
		// The alternative r begins with a left call only when [ab]? matches nothing. After a letter
		// it starts at a new position, and the scan in w fails after it at each of them. The rule w
		// calls q, so that its repetition is no scan site, whose records would answer the restarts.
		{"left call after an option that consumed input",
			"rule main = r $$\nrule r = [ab]? (r / [a-c]) (w [ ] [b])\nrule w = [^a]* q $$\nrule q = \"\"\n",
			func(n int) string { return rep("ab", n) + rep("b", n) + " " }, 1 + slopeMargin},
		// The same alternative behind a call, and behind two calls after an option in a rule of its
		// own: the context of a call after input reaches the rules that it calls.
		{"left call after an option, behind a call",
			"rule main = r $$\nrule r = [ab]? f (w [ ] [b])\nrule f = r / [a-c]\nrule w = [^a]* q $$\nrule q = \"\"\n",
			func(n int) string { return rep("ab", n) + rep("b", n) + " " }, 1 + slopeMargin},
		{"left call after an option rule, behind two calls",
			"rule main = r $$\nrule r = p f (w [ ] [b])\nrule p = [ab]?\nrule f = g / [a-c]\nrule g = r\nrule w = [^a]* q $$\nrule q = \"\"\n",
			func(n int) string { return rep("ab", n) + rep("b", n) + " " }, 1 + slopeMargin},
		// Each step of the growth of r runs the repetition, which restarts the scan in s. The rules
		// that scan call q, so that their repetitions are no scan sites, whose records would answer
		// the restarts.
		{"restarted scan in a repetition of each growth step",
			"rule main = r* $$\nrule r = (r [ab] s . . .)*\nrule s = ([a]* q \"ab\"+ \" \"*)?\nrule q = \"\"\n",
			func(n int) string { return rep("a", n/2) }, 2 + slopeMargin},
		// The same, with the scan in a rule that the repetition reaches through another rule.
		{"restarted scan in a rule called indirectly",
			"rule main = r* $$\nrule r = (r [ab] m)*\nrule m = s . . .\nrule s = ([a]* q \"ab\"+ \" \"*)?\nrule q = \"\"\n",
			func(n int) string { return rep("a", n/2) }, 2 + slopeMargin},
		// The same growth from the next size on reaches the cap, whose cost is a lower bound.
		{"restarted scan up to the cap",
			"rule main = r* $$\nrule r = (r [ab] s . . .)*\nrule s = ([a]* q \"ab\"+ \" \"*)?\nrule q = \"\"\n",
			func(n int) string { return rep("a", n) }, 2},
		// Units that are not committing nest without bound around the scans that each step of the
		// growth of r evaluates, so the cost passes the degree 2 of the causes: a reason must make
		// the class unknown.
		{"nesting without bound around a growth",
			"rule main = r* $$\nrule r = ([ab]? (r / [a-c]) (w [ ]))*\nrule w = [ab]* q\nrule q = \"\"\n",
			func(n int) string { return " " + rep("a ", n/8) + rep("a", n/8) + "c" }, 2 + slopeMargin + 0.05},
		// The same, where the cycle can also grow from a call of a rule that is not a leader.
		{"nesting without bound around a growth from a rule that is not a leader",
			"rule main = r $$\nrule p = (!\"a\" \"b\")?\nrule f = r / [a-c]\nrule r = (p f (w [ ] [b]))*\nrule w = [^ ]* q\nrule q = \"\"\n",
			func(n int) string { return "aab" + rep("a b", n/8) + rep("b", n/8) + "a" }, 2 + slopeMargin + 0.05},
		// The inner map copies $y for each element of each element, which the degree 2 of the
		// restarted scan in B does not cover.
		{"copies of an outer value",
			"rule main = v:V (B / \"a\")* $$ => $v\nrule V = xs:\"x\"* y:\"y\"* => map($xs, (p) => map($xs, (q) => text($y) + \"!\"))\nrule B = \"a\"* \"c\"\n",
			func(n int) string { return rep("x", n/6) + rep("y", n/6) + "a" }, 2 + slopeMargin + 0.05},
		// The value of e holds the value of the e nested inside it twice, so it doubles on each
		// level: the slope passes any that a copy outside the value, of degree 2, allows.
		{"fold holding a recursive value twice",
			"rule main = e $$\nrule e string = l:a rest:(o:\"+\" r:a)* => foldl($l, $rest, (acc, i) => acc + text(i.$o) + i.$r + i.$r)\nrule a string = (\"x\" => \"x\") / (\"(\" v:e \")\" => $v)\n",
			func(n int) string { return rep("x+(", n/12) + "x" + rep(")", n/12) }, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p, err := Compile(c.source)
			if err != nil {
				t.Fatal(err)
			}
			limit, class := slopeLimit(c.source)
			if limit != 0 && limit <= c.grows {
				t.Errorf("%v of degree %d, below its measured growth", class.Class, class.Degree)
			}
			for _, b := range Backends {
				if slopeHit(p, c.input, b, c.grows) == "" {
					t.Errorf("%s stays below a slope of %.2f", BackendName(b), c.grows)
				}
				if limit != 0 {
					if hit := slopeHit(p, c.input, b, limit); hit != "" {
						t.Errorf("%v of degree %d, but %s", class.Class, class.Degree, hit)
					}
				}
			}
		})
	}
}

// TestSlopeGateCountsRecoveredErrors holds Linear grammars whose results hold recovered errors to a
// linear slope on every backend, with the work on those errors counted: each item of the first
// two holds the errors of all the items after it, and a call reuses a list of errors at each
// position of the third. While the parser copied the lists, each of them cost the square of n.
func TestSlopeGateCountsRecoveredErrors(t *testing.T) {
	for _, c := range []struct {
		name, src string
		input     func(int) string
	}{
		{"nested items", `rule main = s $$
rule s = item s "!" / item s / item
rule item = ("a" ";") #recover(skip=[^;]* ";")
`, func(n int) string { return rep("b;", n) }},
		{"left recursion", `rule main = e $$
rule e = e "," item / item
rule item = ("a" ";") #recover(skip=[^;]* ";")
`, func(n int) string { return strings.TrimSuffix(rep("b;,", n), ",") }},
		{"reused lists", `rule main = (("a"+ &r3)*)* $$
rule r0 = ([b] r3)?
rule r1 = (([^a] [ac]) #recover(skip="a"i+)) / "a"i / (("aa" / r0) r4 &r2)
rule r2 = !(!r0)
rule r3 = (([ac] "a") / (r2 / r4)) ((r1 r0 .) / "ba"?)
rule r4 = &[^ ]
`, func(n int) string { return rep("ab", n) + rep("aab", n) + "b" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := Compile(c.src)
			if err != nil {
				t.Fatal(err)
			}
			limit, class := slopeLimit(c.src)
			if class.Class != ClassLinear {
				t.Fatalf("class %v, want Linear", class.Class)
			}
			for _, b := range Backends {
				if hit := slopeHit(p, c.input, b, limit); hit != "" {
					t.Error(hit)
				}
			}
		})
	}
}

// TestSlopeLimits holds the limits of the gate to the classes that they hold grammars to.
func TestSlopeLimits(t *testing.T) {
	for _, c := range []struct {
		source string
		want   float64
	}{
		{"rule main = (a / \"a\")* $$\nrule a = \"a\" \"c\"\n", 1 + slopeMargin},
		{"rule main = (a / \"a\")* $$\nrule a = \"a\"* \"c\"\n", 2 + slopeMargin},
		{"rule main = (a / \"a\")* $$\nrule a = (b / \"a\")* \"c\"\nrule b = \"a\"* \"d\"\n", 3 + slopeMargin},
	} {
		if got, class := slopeLimit(c.source); got != c.want {
			t.Errorf("%v of degree %d: limit %.2f, want %.2f", class.Class, class.Degree, got, c.want)
		}
	}
}

func TestSlopeGate(t *testing.T) {
	grammars := uint64(5000)
	if reduced() {
		grammars = 150
	}
	rep := SlopeGate(SlopeSeeds(grammars), SlopeInputs, runtime.GOMAXPROCS(0))
	for _, f := range rep.Findings {
		t.Error(f)
	}
	// The counts of the report are those that the performance board publishes.
	classes := 0
	for _, n := range rep.Classes {
		classes += n
	}
	if classes != rep.Compiled || rep.Compiled > len(rep.Seeds) || rep.Checked > rep.Compiled ||
		rep.Linear > rep.Checked || rep.Passed+len(rep.Findings) != rep.Checked || rep.LinearPassed > rep.Linear ||
		rep.Linear-rep.LinearPassed > len(rep.Findings) || rep.Linear == 0 {
		t.Errorf("inconsistent report: %d seeds, %d compiled, classes %v, %d checked, %d passed, %d linear, %d linear passed, %d findings",
			len(rep.Seeds), rep.Compiled, rep.Classes, rep.Checked, rep.Passed, rep.Linear, rep.LinearPassed, len(rep.Findings))
	}
	t.Logf("%d seeds, %d compiled, classes %v, %d checked, %d passed, %d linear (%d passed)",
		len(rep.Seeds), rep.Compiled, rep.Classes, rep.Checked, rep.Passed, rep.Linear, rep.LinearPassed)
}
