package codegentest

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
)

// CarryCase is a parse that the carry of an Operators Rule acts on (spec/runtime/parsing.md,
// Expressions That Repeat Cost): Units are the compute units of the parse on every backend, and
// Repeated the units of the evaluations that the carry saves, which a parse without it repeats. A
// parse without the carry counts Units + Repeated units and has the same outcome.
type CarryCase struct {
	Name, Src, Input string
	Units, Repeated  uint64
}

// carrySelfCall is an Operators Rule with an operand that ends in a call of the rule itself: each
// call is an activation of its own, which ends where the activation around it ends its operand, and
// the postfix part scans the "ab" that follow in each of them, since no carry passes out of an
// activation.
const carrySelfCall = `@start
rule main = e $$
rule e = #operators {
    operand "n"
    operand "-" e
    level p { postfix "!" ("ab")* "?" }
}
`

// carryTwoRules is an Operators Rule with an operand that calls another Operators Rule, whose operand
// matches no input: the levels of the prefix operators of e end at one position and take there the
// outcome of the juxtaposition, the empty infix part, which the outermost level applies; its right
// operand starts f at that position, at a nesting no deeper than the carry's. An activation of f that
// took the carry of e would apply an operator part of e.
const carryTwoRules = `@start
rule main = e $$
rule e = #operators {
    operand "a"
    operand f
    level app { infix left "" }
    level neg { prefix "-" }
}
rule f = #operators {
    operand ""
    level q { postfix "?" }
}
`

// carryTwoRulesCall is carryTwoRules with a postfix part of f that calls a rule: f evaluates it at
// the position where the levels of e kept their carry, and the call counts a unit, so an activation of
// f that took the carry of e would count other units too, in a parser that compares no values.
const carryTwoRulesCall = `@start
rule main = e $$
rule e = #operators {
    operand "a"
    operand f
    level app { infix left "" }
    level neg { prefix "-" }
}
rule f = #operators {
    operand ""
    level q { postfix question }
}
rule question = "?"
`

// carryBacktrack is an Operators Rule whose prefix operator fails after the levels of its operand
// kept a carry, through the cut of the postfix part, and whose second operand line then reaches the
// position of that carry: the backtrack of the start clears the carry, so the loop after the operand
// line evaluates the postfix part again.
const carryBacktrack = `@start
rule main = e $$
rule e = #operators {
    operand "n"
    operand "-" "n"
    level neg { prefix "-" }
    level bang { postfix "!" #cut "?" }
}
`

// carryDeeper is an Operators Rule whose empty infix part applies where the levels around the prefix kept
// their carry: its right operand begins at that position one level deeper, where no carry is taken, so the
// postfix part calls its rule there again, which counts a unit. A parse that took the carry at the deeper
// level would not count it.
const carryDeeper = `@start
rule main = e $$
rule e = #operators {
    operand "a"?
    level { infix right "" }
    level { prefix "-" }
    level { postfix bang }
}
rule bang = "!"
`

// carryRefused is the example of Expressions That Repeat Cost in spec/runtime/parsing.md: the right
// operand of each prefix "-" admits "*" and parses its right operand, which fails; the "^" level
// around it takes the failure from the carry, which the loop restored after the right operand.
const carryRefused = `@start
rule main = e ";"
rule e = #operators {
    operand "a"
    operand "b"
    level low { prefix "-" }
    level mid { infix left "*" }
    level high { infix right "^" }
}
`

// carryCutFailure is an Operators Rule whose infix part passes its cut and whose right operand then
// fails, below a prefix operator: the failure fails the levels up to the right operand of the prefix,
// whose part passed no cut, and the prefix level backtracks before the carry and clears it, so the
// second operand line, which reaches the same position, evaluates the infix part again instead of
// taking a recorded failure of a part that passed a cut.
const carryCutFailure = `@start
rule main = e ";"
rule e = #operators {
    operand "a"
    operand "-" "a"
    level neg { prefix "-" }
    level mul { infix left "*" #cut }
}
`

// carryRefusedAfterCut is carryRefused with a right operand that fails after its own levels kept
// a carry: the postfix part passes its cut and fails, which fails the expression of the right operand
// of "*" after the loop there settled it. The loop restores the carry from before the right operand,
// so the levels around take the failure from it.
const carryRefusedAfterCut = `@start
rule main = e ";"
rule e = #operators {
    operand "a"
    operand "b"
    level low { prefix "-" }
    level mid { infix left "*" }
    level high { infix right "^" }
    level bang { postfix "!" #cut "?" }
}
`

// carryEnvironment is an Operators Rule whose empty infix part binds a variable that no part reads:
// the level around the prefix takes the parts' outcome from the carry and applies the infix part, and
// its right operand, an empty operand at the same position, no deeper than the carry, tries the parts
// again, and the postfix part scans the "ab" that follow again, since the environment is another one.
// The carry is keyed by the environment, not by the variables that the parts read: a key of those,
// which holds none here, would take the carry there, and the parse would count 22 units.
const carryEnvironment = `var y int = 0
@start
rule main = e $$
rule e = #operators {
    operand "a"?
    level { infix right { y := 2 } }
    level { prefix "-" }
    level { postfix "!" ("ab")* "?" }
}
`

// carryEqualString is carryEnvironment with a string variable that the start rule binds before the
// expression, and an infix part that binds it to the string it holds: an equal binding keeps the
// environment, in a Document parse too, where the binding of the start rule holds the stamp of its
// assignment (spec/exec-ir/operations.md, env.bind), so the level around the prefix takes the carry.
const carryEqualString = `var s string = ""
@start
rule main = { s := "k" } e $$
rule e = #operators {
    operand "a"?
    level { infix right { s := "k" } }
    level { prefix "-" }
    level { postfix "!" ("ab")* "?" }
}
`

// CarryCases are the parses of the carry tests: the calculator on the input of its benchmark, the
// example of the specification, nested activations of one rule and of two rules, a right operand
// deeper than the carry, assignments that change the environment and that keep it, a backtrack before
// the carry, and one after a right operand that fails past a cut. The units are those of the parse in code points and in bytes alike.
func CarryCases() []CarryCase {
	return []CarryCase{
		{Name: "calculator", Src: CalcOps, Input: inputs.ArithInput(20000), Units: 229089, Repeated: 54930},
		{Name: "refused right operand", Src: carryRefused, Input: strings.Repeat("a^-", 8) + "b*" + strings.Repeat("-", 8) + ";", Units: 37, Repeated: 80},
		{Name: "right operand that fails after a cut", Src: carryRefusedAfterCut, Input: strings.Repeat("a^-", 8) + "b*a!;", Units: 31, Repeated: 32},
		{Name: "nested activations of one rule", Src: carrySelfCall, Input: strings.Repeat("-", 8) + "n!" + strings.Repeat("ab", 8) + "?", Units: 37},
		{Name: "nested activations of one rule that fail", Src: carrySelfCall, Input: strings.Repeat("-", 8) + "n!" + strings.Repeat("ab", 8), Units: 173},
		{Name: "right operand deeper than the carry", Src: carryDeeper, Input: "a", Units: 5},
		{Name: "activations of two rules", Src: carryTwoRules, Input: "-----a", Units: 9},
		{Name: "activations of two rules after a postfix", Src: carryTwoRules, Input: "--a?", Units: 8},
		{Name: "activations of two rules with a call in a part", Src: carryTwoRulesCall, Input: "-----a", Units: 10},
		{Name: "environment changed by an applied empty part", Src: carryEnvironment, Input: "-a!" + strings.Repeat("ab", 8), Units: 39, Repeated: 17},
		{Name: "environment kept by an equal assignment", Src: carryEqualString, Input: "-a!" + strings.Repeat("ab", 8), Units: 22, Repeated: 34},
		{Name: "backtrack before the carry", Src: carryBacktrack, Input: "-n!", Units: 9},
		{Name: "backtrack before the carry, then a match", Src: carryBacktrack, Input: "-n!?!?", Units: 8},
		{Name: "backtrack after a failure past a cut", Src: carryCutFailure, Input: "-a*;", Units: 9},
	}
}

// CarryCorpus returns the carry cases as cases of the differential tests, one for each case.
func CarryCorpus() []Case {
	var cs []Case
	for _, c := range CarryCases() {
		cs = append(cs, Case{Name: c.Name, Src: c.Src, Inputs: []string{c.Input}})
	}
	return cs
}

// NoCarryLibPatch returns the patch of the library source (LibCopyWith) that never takes a carry nor
// a recorded failure of a right operand: the library of a parse without the carry. It fails the test
// if the library does not hold the code that the patch expects. A parser that runs its Operators
// Rules through functions of its own (the setting go-static-operators) holds the test of a recorded
// failure itself, which NoCarryParserPatch takes out.
func NoCarryLibPatch(t testing.TB) func(name, src string) string {
	edits := map[string][][2]string{
		"lib.go":            {{"\treturn c.valid && c.pos == p.Pos &&", "\treturn false && c.valid && c.pos == p.Pos &&"}},
		"typed.go":          {{"\treturn c.valid && c.pos == p.Pos &&", "\treturn false && c.valid && c.pos == p.Pos &&"}},
		"operators_exec.go": noRecordedFailure,
	}
	return LibEditsPatch(t, edits)
}

// noRecordedFailure are the edits of the library's Operators Rule compositions, as printed in the
// library and in a parser, that never take a recorded failure of a right operand.
var noRecordedFailure = [][2]string{
	{"if p.Carry.FailOp == op && p.Carry.FailMin == rmin {", "if false && p.Carry.FailOp == op && p.Carry.FailMin == rmin {"},
	{"if p.TCarry.FailOp == op && p.TCarry.FailMin == rmin {", "if false && p.TCarry.FailOp == op && p.TCarry.FailMin == rmin {"},
}

// NoCarryParserPatch returns the mutation of the generated parsers (GeneratedParsersUnitsMismatches)
// that never takes a recorded failure of a right operand in the functions of their Operators Rules;
// with NoCarryLibPatch, the parse without the carry. It fails the test if a parser holds neither
// form of the test.
func NoCarryParserPatch(t testing.TB) func([]byte) []byte {
	return func(src []byte) []byte {
		s, n := string(src), 0
		for _, e := range noRecordedFailure {
			n += strings.Count(s, e[0])
			s = strings.ReplaceAll(s, e[0], e[1])
		}
		if n == 0 {
			t.Fatal("a generated parser holds no test of a recorded failure of a right operand")
		}
		return []byte(s)
	}
}

// LibEditsPatch returns the patch of the library source (LibCopyWith) that replaces, in each file
// that edits names, each old text with its new one. It fails the test if a file does not hold an old
// text.
func LibEditsPatch(t testing.TB, edits map[string][][2]string) func(name, src string) string {
	return func(name, src string) string {
		for _, e := range edits[name] {
			if !strings.Contains(src, e[0]) {
				t.Fatalf("libgo/%s holds no %q", name, e[0])
			}
			src = strings.ReplaceAll(src, e[0], e[1])
		}
		return src
	}
}

// NoCarryTS returns the mutation of the generated TypeScript parsers (TSParsersUnitsMismatches) that
// never takes a carry nor a recorded failure of a right operand, with the carry an object or, if fields is
// set, the parser's fields (ts-carry-fields), and the check, to call after the parsers ran, that it changed
// what it expects to.
func NoCarryTS(t testing.TB, fields bool) (mutate func(string) string, check func()) {
	if fields {
		return TSEdits(t, [][2]string{
			{"return this.carryPos === this.pos &&", "return false && this.carryPos === this.pos &&"},
			{"(this.carryFailOp === ", "(false && this.carryFailOp === "},
		})
	}
	return TSEdits(t, [][2]string{
		{"return c !== null && c.pos === this.pos &&", "return false && c !== null && c.pos === this.pos &&"},
		{"(this.carry !== null && this.carry.failOp === ", "(false && this.carry !== null && this.carry.failOp === "},
	})
}

// TSEdits returns the mutation of the generated TypeScript parsers that replaces each old text with
// its new one, and the check, to call after the parsers ran, that fails the test if a text was in no
// source.
func TSEdits(t testing.TB, edits [][2]string) (mutate func(string) string, check func()) {
	var mu sync.Mutex
	applied := make([]bool, len(edits))
	mutate = func(src string) string {
		for i, e := range edits {
			if strings.Contains(src, e[0]) {
				src = strings.ReplaceAll(src, e[0], e[1])
				mu.Lock()
				applied[i] = true
				mu.Unlock()
			}
		}
		return src
	}
	check = func() {
		for i, e := range edits {
			if !applied[i] {
				t.Errorf("the generated TypeScript holds no %q", e[0])
			}
		}
	}
	return mutate, check
}

var (
	goUnitsLine = regexp.MustCompile(`(?s)^(.*) units: (\d+)/(\d+) recognize units: (\d+)$`)
	tsUnitsLine = regexp.MustCompile(`^(\d+)/(\d+|-)$`)
)

// NoCarryMismatches checks the mismatches of the parsers of the carry cases (CarryCorpus) without
// the carry against the engine's, as GeneratedParsersUnitsMismatchesWithLib or
// TSParsersUnitsMismatches report them: each case whose carry saves nothing has none, and every
// other differs from the engine only in its units, by the repeated units of the case in each parse.
func NoCarryMismatches(t *testing.T, mismatches []string) {
	t.Helper()
	cases := CarryCases()
	seen := map[string]int{}
	for _, m := range mismatches {
		first, _, _ := strings.Cut(m, "\n")
		var c *CarryCase
		for i := range cases {
			if strings.HasPrefix(first, cases[i].Name+" (") {
				c = &cases[i]
			}
		}
		if c == nil {
			t.Errorf("a mismatch of no carry case: %s", m)
			continue
		}
		seen[c.Name]++
		_, rest, _ := strings.Cut(m, "\n generated ")
		got, want, _ := strings.Cut(rest, "\n engine    ")
		var gotUnits, wantUnits []uint64
		if gm, wm := goUnitsLine.FindStringSubmatch(got), goUnitsLine.FindStringSubmatch(want); gm != nil && wm != nil {
			if gm[1] != wm[1] {
				t.Errorf("%s: the result differs from the engine's, not only the units: %s", c.Name, Clip(m, 2000))
				continue
			}
			gotUnits, wantUnits = parseUnits(gm[2:]), parseUnits(wm[2:])
		} else if gm, wm := tsUnitsLine.FindStringSubmatch(got), tsUnitsLine.FindStringSubmatch(want); gm != nil && wm != nil &&
			strings.Contains(first, ": units (node/typed)") {
			gotUnits, wantUnits = parseUnits(gm[1:]), parseUnits(wm[1:])
		} else {
			t.Errorf("%s: a mismatch other than the units: %s", c.Name, Clip(m, 2000))
			continue
		}
		for i := range gotUnits {
			if i < len(wantUnits) && gotUnits[i] != wantUnits[i]+c.Repeated {
				t.Errorf("%s: %d units without the carry, want %d: the engine's %d and the %d repeated: %s",
					c.Name, gotUnits[i], wantUnits[i]+c.Repeated, wantUnits[i], c.Repeated, first)
			}
		}
	}
	for _, c := range cases {
		if c.Repeated != 0 && seen[c.Name] == 0 {
			t.Errorf("%s: the parsers without the carry count the units of the engine, want %d more", c.Name, c.Repeated)
		}
	}
}

// parseUnits returns the numbers of ss, without those that are "-" (no typed parse).
func parseUnits(ss []string) []uint64 {
	var us []uint64
	for _, s := range ss {
		if n, err := strconv.ParseUint(s, 10, 64); err == nil {
			us = append(us, n)
		}
	}
	return us
}

// CarryCaseString describes the carry case c for test messages.
func CarryCaseString(c CarryCase) string {
	return fmt.Sprintf("%s on %q", c.Name, Clip(c.Input, 60))
}
