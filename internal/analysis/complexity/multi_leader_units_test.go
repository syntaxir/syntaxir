package complexity

import (
	"fmt"
	"strings"
	"testing"
)

// multiLeaderUnitCases are grammars of a left-recursion cycle with the two leaders S and R. In such
// a cycle a unit that is not an alternative and can make a left call, whether or not it examines
// the input first, must be committing against what follows it: its call of the cycle is the growth
// of a leader at a new position, a scanning source, and the unit nests in itself through the
// cycle. The lookaheads, which condition 5 refuses, and the units of an Operators Rule are pinned
// beside them. The linear grammars grow both leaders through alternatives alone. Degree -1 leaves
// the degree open; an empty reason leaves the reasons open.
var multiLeaderUnitCases = []struct {
	name, src string
	class     ComplexityClass
	degree    int
	reason    string
}{
	{"growth through alternatives", `@start
rule main = S $$
rule S = S "w" / "s" / R "z"
rule R = R "b" / "c" / S "y"
`, ClassLinear, 0, ""}, // q1
	{"growth through alternatives of a rule that is not a leader", `@start
rule main = S $$
rule S = S "w" / N
rule N = R "z" / R "k"
rule R = R "b" / "c" / S "y"
`, ClassLinear, 0, ""}, // q2
	{"growth through alternatives, one seed", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / "c" / S "y"
`, ClassLinear, 0, ""}, // q5
	{"option that may examine input before the left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("y"? S)? "c"
`, ClassUnknown, -1, "is not committing against what follows the option"}, // q10
	{"option that may examine input around the left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("y"? S "k")? "c"
`, ClassUnknown, -1, "is not committing against what follows the option"}, // q11
	{"repetition that may examine input before the left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("y"? S)* "c"
`, ClassUnknown, 2, "is evaluated in each step of the growth"}, // q12
	{"option in a rule of the cycle that is not a leader", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / Q "c"
rule Q = ("y"? S)?
`, ClassUnknown, -1, "is not committing against what follows the option"}, // q13
	{"option of a choice with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("x" / S)? "c"
`, ClassUnknown, -1, "the option begins with a left call"},
	{"option of a choice that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / (S / "x")? "c"
`, ClassUnknown, -1, "the option begins with a left call"},
	{"repetition of at least one", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("y"? S)+ "c"
`, ClassUnknown, -1, "its body reaches left calls of its cycle through expressions that the classifier does not follow"},
	{"repetition of at least one that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / S+ "c"
`, ClassUnknown, -1, "its body reaches left calls of its cycle through expressions that the classifier does not follow"},
	{"positive lookahead", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / &("y"? S) "c"
`, ClassUnknown, -1, "can make a left call in a cycle with more than one leader"},
	{"positive lookahead that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / &S "c"
`, ClassUnknown, -1, "can make a left call in a cycle with more than one leader"},
	{"negative lookahead", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / !("y"? S) "c"
`, ClassUnknown, -1, "can make a left call in a cycle with more than one leader"},
	{"negative lookahead that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / !S "c"
`, ClassUnknown, -1, "can make a left call in a cycle with more than one leader"},
	// An Operators Rule on the cycle: a prefix part with a left call is an operator part that is
	// not committing against the operand, and an operand with a left call makes the rule grow.
	{"operator part that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / O "c"
rule O = #operators { operand "x"; level l { prefix S } }
`, ClassUnknown, -1, "the operator part at 5:53 in rule O is not committing against the operand"},
	{"operator part that may examine input before the left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / O "c"
rule O = #operators { operand "x"; level l { prefix "y"? S } }
`, ClassUnknown, -1, "the operator part at 5:53 in rule O is not committing against the operand"},
	{"operand that begins with a left call", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / O "c"
rule O = #operators { operand S; level l { infix left "+" } }
`, ClassUnknown, -1, "its body reaches left calls of its cycle through expressions that the classifier does not follow"},
	{"option of the own leader", `@start
rule main = S $$
rule S = S "w" / R "z"
rule R = R "b" / ("y"? R)? "c"
`, ClassUnknown, -1, "is not committing against what follows the option"},
}

// TestMultiLeaderUnitForms checks that the classifier refuses each form of a unit that is not an
// alternative and can make a left call in a cycle with more than one leader, and is not committing
// against what follows it: an option, an iteration of a repetition and the base of a #recover,
// each with and without input that it may examine before the left call, with and without a literal
// after the call at which it can fail after its scanning source, with the left call made directly,
// through a rule T of the cycle that is not a leader, or through the leader S where the cycle
// reaches the rule of the unit through a third leader Q, and in the leader R or in N, a rule of the
// cycle that is not a leader. The symbol "c" after the unit is one with which the unit can begin.
// The reason names the rule that refuses:
//   - an option or a base that may begin with a left call is a unit that begins with a left call,
//     which the classifier does not analyze; its call is a scanning source, the growth of a leader
//     called from another rule;
//   - one that may examine input first is not committing: its call, after input it may have
//     consumed, is the growth of a rule of the cycle at a new position, a scanning source that can
//     fail after it examined input, and the unit nests in itself through the cycle;
//   - a repetition with a left call makes a step of the growth that the classifier does not follow.
func TestMultiLeaderUnitForms(t *testing.T) {
	t.Parallel()
	for _, form := range []string{"option", "iteration", "recover"} {
		for _, first := range []bool{false, true} {
			for _, fail := range []bool{false, true} {
				for _, through := range []string{"direct", "rule", "leader"} {
					for _, leader := range []bool{true, false} {
						call, extra, cycle := "S", "", "rule S = S \"w\" / R \"z\"\n"
						switch through {
						case "rule":
							call, extra = "T", "rule T = S \"q\"\n"
						case "leader":
							cycle = "rule S = S \"w\" / Q \"z\"\nrule Q = Q \"v\" / R \"k\"\n"
						}
						body := call
						if first {
							body = "\"y\"? " + body
						}
						if fail {
							body += " \"k\""
						}
						var unit, reason string
						switch form {
						case "option":
							unit, reason = "("+body+")?", "the option begins with a left call"
						case "iteration":
							unit, reason = "("+body+")*", "its body reaches left calls of its cycle through expressions that the classifier does not follow"
						case "recover":
							unit, reason = "("+body+") #recover(skip=\"e\")", "the base of the #recover begins with a left call"
						}
						if first && form != "iteration" {
							reason = "is not committing against"
						}
						src := "@start\nrule main = S $$\n" + cycle
						if leader {
							src += "rule R = R \"b\" / " + unit + " \"c\"\n"
						} else {
							src += "rule R = R \"b\" / N \"c\"\nrule N = " + unit + "\n"
						}
						src += extra
						name := fmt.Sprintf("%s/first=%v/fail=%v/through=%s/leader=%v", form, first, fail, through, leader)
						t.Run(name, func(t *testing.T) {
							t.Parallel()
							c := classifySource(t, src)
							if c.Class != ClassUnknown {
								t.Fatalf("class %v, want %v\n%s\ncauses %v\nreasons %v", c.Class, ClassUnknown, src, c.Causes, c.Reasons)
							}
							for _, r := range c.Reasons {
								if strings.Contains(r.Message, reason) {
									return
								}
							}
							t.Errorf("no reason contains %q\n%s\nreasons %v", reason, src, c.Reasons)
						})
					}
				}
			}
		}
	}
}

// TestMultiLeaderUnits checks the class of each grammar in multiLeaderUnitCases.
func TestMultiLeaderUnits(t *testing.T) {
	t.Parallel()
	for _, tc := range multiLeaderUnitCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := classifySource(t, tc.src)
			if c.Class != tc.class {
				t.Fatalf("class %v, want %v\ncauses %v\nreasons %v", c.Class, tc.class, c.Causes, c.Reasons)
			}
			if tc.degree >= 0 && classDegree(c) != tc.degree {
				t.Errorf("degree %d, want %d\ncauses %v\nreasons %v", classDegree(c), tc.degree, c.Causes, c.Reasons)
			}
			if tc.reason == "" {
				return
			}
			for _, r := range append(c.Reasons, c.Causes...) {
				if strings.Contains(r.Message, tc.reason) {
					return
				}
			}
			t.Errorf("no reason or cause contains %q\ncauses %v\nreasons %v", tc.reason, c.Causes, c.Reasons)
		})
	}
}
