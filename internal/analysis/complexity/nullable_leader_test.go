package complexity

import (
	"strings"
	"testing"
)

// nullableLeaderCases are grammars of a left-recursion cycle in which a call of a rule of the
// cycle can run after a left call of a leader that can match nothing, before input is consumed.
// With more than one leader the classifier refuses them: where the leader matches nothing, the
// call runs at the position where the growth started, and the growth that it starts there can be
// one of another leader, which the step tails after the left call do not show. In v1 the units are
// 62656, 245248 and 971776 on "q" and k times "yq" for k = 100, 200 and 400. A literal between the
// left call and the call keeps the grammar linear, and with one leader the steps of the growth
// refuse the shape already. An empty reason leaves the reasons open.
var nullableLeaderCases = []struct {
	name, src string
	class     ComplexityClass
	reason    string
}{
	{"call after a nullable leader in the first alternative", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R S "y" / "c" / &"q"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v1
	{"call after a nullable leader in the second alternative", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R "b" / R S "y" / "c" / &"q"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v2
	{"call after a nullable leader in the last alternative", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = "c" / &"q" / R S "y"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v3
	// This grammar measures linear, accepted loss.
	{"call after a nullable leader, the leader matching only nothing otherwise", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = &"q" / R S "y"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v4
	// This grammar measures linear, accepted loss.
	{"call after a nullable leader after a growing alternative", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R "b" / &"q" / R S "y"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v5
	{"call through a rule after a nullable leader", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R N / "c" / &"q"
rule N = S "y"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v6
	{"call in a choice after a nullable leader", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R ("b" / S "y") / "c" / &"q"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v7
	{"call after a nullable leader declared second", `@start
rule main = S $$
rule S = R "q" / S "w"
rule R = R S "y" / &"q"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"}, // v8
	{"call after a nullable leader through the end of a member body", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = P S "y" / "c" / &"q"
rule P = R
`, ClassUnknown, "after the left call R at 5:10 in rule P, of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"},
	{"call after a nullable leader reached through a member", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R P "y" / "c" / &"q"
rule P = S
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"},
	{"call after a nullable leader and a lookahead", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R &"x" S "y" / "c" / &"q"
`, ClassUnknown, "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"},
	{"literal between a nullable leader and the call", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R "k" S "y" / "c" / &"q"
`, ClassLinear, ""},
	{"literal between a nullable leader through a member and the call", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = P "k" S "y" / "c" / &"q"
rule P = R
`, ClassLinear, ""},
	{"literal after a nullable leader, u1", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / "c" / &"q" / S "y"
`, ClassLinear, ""}, // u1
	{"literal after a nullable leader, u2", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R "b" / "c" / &"q" / S "y"
`, ClassLinear, ""}, // u2
	{"literal after a nullable leader, u3", `@start
rule main = S $$
rule S = S "w" / &"q" / R "z"
rule R = R "b" / "c" / S "y"
`, ClassLinear, ""}, // u3
	{"literal after a nullable leader, u4", `@start
rule main = S $$
rule S = S "w" / "s" / R "z"
rule R = R "b" / &"q" / S "y"
`, ClassLinear, ""}, // u4
	{"literal after a nullable leader, u5", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / "c" / {true} / S "y"
`, ClassLinear, ""}, // u5
	{"literal after a nullable leader, u6", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / "c" / !"s" / S "y"
`, ClassLinear, ""}, // u6
	{"literal after a nullable leader, u7", `@start
rule main = S $$
rule S = S "q" / R "q"
rule R = R "b" / "c" / &"q" / S "y"
`, ClassLinear, ""}, // u7
	{"literal after a nullable leader, u8", `@start
rule main = S $$
rule S = S "w" / R
rule R = R "b" / "c" / &"q" / S "y"
`, ClassLinear, ""}, // u8
	{"literal after a nullable leader, u9", `@start
rule main = S $$
rule S = S "w" / "s" / R "z"
rule R = R "b" / "c" / S "y"
rule main2 = "x" R
`, ClassLinear, ""}, // u9
	{"one leader, call after its nullable left call", `@start
rule main = S $$
rule S = S S "y" / "c" / &"q"
`, ClassUnknown, "a step of the growth of S at 3:10 in rule S can fail after the growth of the left-recursive rule S at a new position"},
	{"one leader matching only nothing otherwise", `@start
rule main = S "q" $$
rule S = S S "y" / &"q"
`, ClassUnknown, "a step of the growth of S at 3:10 in rule S can fail after the growth of the left-recursive rule S at a new position"},
}

// TestNullableLeaderCalls checks the class of each grammar in nullableLeaderCases.
func TestNullableLeaderCalls(t *testing.T) {
	t.Parallel()
	for _, tc := range nullableLeaderCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := classifySource(t, tc.src)
			if c.Class != tc.class {
				t.Fatalf("class %v, want %v\ncauses %v\nreasons %v", c.Class, tc.class, c.Causes, c.Reasons)
			}
			if tc.reason == "" {
				return
			}
			for _, r := range c.Reasons {
				if strings.Contains(r.Message, tc.reason) {
					return
				}
			}
			t.Errorf("no reason contains %q\nreasons %v", tc.reason, c.Reasons)
		})
	}
}

// TestNullableLeaderCallsMutant checks that without the refusal of a call of the cycle after a
// left call of a nullable leader (nullLeaderCallOn), and without what follows the growth of a
// second leader (leaderStartsOn), the grammars v1 to v5 and v7 are classified linear. Either rule
// alone refuses them.
func TestNullableLeaderCallsMutant(t *testing.T) {
	defer func() { nullLeaderCallOn, leaderStartsOn = true, true }()
	for _, tc := range nullableLeaderCases[:7] {
		if tc.name == "call through a rule after a nullable leader" {
			continue // v6, polynomial through another cause
		}
		for _, only := range []*bool{&nullLeaderCallOn, &leaderStartsOn} {
			nullLeaderCallOn, leaderStartsOn = false, false
			*only = true
			if c := classifySource(t, tc.src); c.Class == ClassLinear {
				t.Errorf("%s with one of the two rules: class linear", tc.name)
			}
		}
		nullLeaderCallOn, leaderStartsOn = false, false
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s without the refusal: class %v, want linear\nreasons %v", tc.name, c.Class, c.Reasons)
		}
	}
}

// nullableLeaderAttributeCases are grammars of nullableLeaderCases whose call of the cycle after
// the left call of the nullable leader lies in or after an attribute. The units of each are 62521,
// 245021 and 970021 on "q" and k times "yq" for k = 100, 200 and 400
// (TestNullableLeaderAttributeScale).
var nullableLeaderAttributeCases = []struct{ name, src string }{
	{"call in an @error after a nullable leader", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R (S "y") @error(message="m") / "c" / &"q"
`},
	{"call after an @error that can match nothing", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R ("z"? @error(message="m")) S "y" / "c" / &"q"
`},
	{"call after a #recover that can match nothing", `@start
rule main = S $$
rule S = S "w" / R "q"
rule R = R ("z"? #recover(skip="!")) S "y" / "c" / &"q"
`},
}

// TestNullableLeaderAttributes checks that the classifier refuses each grammar of
// nullableLeaderAttributeCases for the call after the nullable leader, and that the scan into the
// attributes (leftAttrsOn) is what finds the call of the first two: without it, and without what
// follows the growth of a second leader (leaderStartsOn), which refuses them too, they are
// classified linear. The hooks are package variables, so the test does not run in parallel.
func TestNullableLeaderAttributes(t *testing.T) {
	defer func() { leftAttrsOn, leaderStartsOn = true, true }()
	const reason = "of a leader that can match nothing, before it consumes input, in a cycle with more than one leader"
	for i, tc := range nullableLeaderAttributeCases {
		leftAttrsOn, leaderStartsOn = true, true
		c := classifySource(t, tc.src)
		found := false
		for _, r := range c.Reasons {
			found = found || strings.Contains(r.Message, reason)
		}
		if c.Class == ClassLinear || !found {
			t.Errorf("%s: class %v, want the refusal %q\nreasons %v", tc.name, c.Class, reason, c.Reasons)
		}
		if i >= 2 {
			continue // refused through the #recover as well
		}
		leftAttrsOn, leaderStartsOn = false, false
		if c := classifySource(t, tc.src); c.Class != ClassLinear {
			t.Errorf("%s without the scan into attributes: class %v, want linear\nreasons %v", tc.name, c.Class, c.Reasons)
		}
	}
}
