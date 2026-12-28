package codegentest

import (
	"fmt"
	"math/rand"
	"strings"
)

// PassedActionCases returns n seeded random grammars whose rules have actions that a parse can
// observe where an optimization passes over a call or an alternative: actions that end the parse with
// an error, always or for some matches, actions that count compute units, and constants, which do
// neither. The rules that carry them are the ones the optimizations look through: trivia of several
// forms, the tokens after it, chains of calls with trivia at their start, a left-recursive rule, an
// Operators Rule and predicates, called from choices whose alternatives differ only after their
// trivia, from options, repetitions, lookaheads, captures and discards. The inputs fail, match and
// end at each of these places. An optimization that leaves an evaluation out must leave the result,
// the error and the units of every parse as they are.
//
// The first case is fixed: an action that fails is the whole difference between the two parses.
func PassedActionCases(seed int64, n int) []Case {
	cases := []Case{{Name: "failing action of a trivia rule", Src: `@start
rule main = (ws "a" / ws "b" / ws "c" / "x") $$
rule ws int = [ ]* => 1 / 0
`, Inputs: []string{"x", "a", " x", "", "d"}}}
	rng := rand.New(rand.NewSource(seed))
	for i := range n {
		cases = append(cases, Case{Name: fmt.Sprintf("passed actions %d/%d", seed, i), Src: passedActionGrammar(rng), Inputs: passedActionInputs(rng)})
	}
	return cases
}

// passedActionGrammar returns a random grammar of PassedActionCases.
func passedActionGrammar(rng *rand.Rand) string {
	pick := func(xs ...string) string { return xs[rng.Intn(len(xs))] }
	// An action of an int rule whose body captures its match as $c, or leaves it out: the actions
	// divide by zero for some lengths of the match, or for every match.
	action := func() (capture bool, text string) {
		switch rng.Intn(8) {
		case 0:
			return false, " int = %s => 1 / 0"
		case 1:
			return true, " int = %s => 6 / (len(text($c)) - 1)"
		case 2:
			return false, " string = %s => \"k\" + \"l\""
		case 3:
			return false, " int = %s => len(\"a\" + \"bc\") + 1"
		case 4:
			return false, " string = %s => \"k\""
		case 5:
			return true, " string = %s => text($c) + \"!\""
		default:
			return false, " = %s"
		}
	}
	rule := func(name, body string) string {
		capture, text := action()
		if capture {
			body = "c:(" + body + ")"
		}
		return "rule " + name + fmt.Sprintf(text, body) + "\n"
	}
	trivia := func() string {
		return pick("[ ]*", "[ ]*", "[ ]*", "[ ]*", "[ ]+", "[ ]?", "([ ]*) #atomic", "-[ ]*", "(\" \" / \"_\")*", "\"\"")
	}
	call := func() string { return pick("ws", "ws", "ws", "sp", "chain", "tok", "sum", "ops") }
	lit := func() string {
		return pick(`"a"`, `"b"`, `"c"`, `"ab"`, `"B" #ignorecase`, `[a-c]`, `("a" / "b")`, `"+"`)
	}
	item := func() string {
		c := call()
		switch rng.Intn(12) {
		case 0:
			return "v:" + c
		case 1:
			return "-" + c
		case 2:
			return c + "?"
		case 3:
			return "&(" + c + " " + lit() + ")"
		case 4:
			return "!(" + c + " " + lit() + ")"
		case 5:
			return "(" + c + " " + lit() + ")*"
		case 6:
			return "(" + c + " " + lit() + " / " + call() + " " + lit() + ")"
		case 7:
			return pick("{1 / 0 == 1}", "{\"a\" + \"b\" == \"ab\"}", "{true}")
		}
		return c
	}
	alt := func() string {
		s := item() + " " + lit()
		if rng.Intn(3) == 0 {
			s += " " + item()
		}
		return s
	}
	var b strings.Builder
	alts := make([]string, 2+rng.Intn(4))
	for i := range alts {
		alts[i] = alt()
	}
	if rng.Intn(2) == 0 {
		alts = append(alts, `"x"`)
	}
	fmt.Fprintf(&b, "@start\nrule main = (%s)%s ws $$\n", strings.Join(alts, " / "), pick("", "*", "*"))
	b.WriteString(rule("ws", trivia()))
	b.WriteString(rule("sp", trivia()))
	b.WriteString(rule("chain", pick("ws ", "link ")+lit()+pick("", " tok")))
	b.WriteString(rule("link", "sp "+lit()))
	b.WriteString(rule("tok", pick("[0-9]+", "([0-9]+) #atomic", "[0-9]", "ws [0-9]")))
	fmt.Fprintf(&b, "rule sum = sum ws \"+\" tok / tok\n")
	fmt.Fprintf(&b, "rule ops = #operators {\n    skip %s\n    operand tok\n    level { infix left \"*\" / \"/\" }\n    level { prefix \"-\" }\n}\n", pick("ws", "sp"))
	return b.String()
}

// passedActionInputs returns inputs for a grammar of PassedActionCases: each character that can end an
// alternative, alone and after runs of trivia on both sides of the hot span of scan sites, and random
// strings.
func passedActionInputs(rng *rand.Rand) []string {
	ins := []string{"", " ", "x", "a", " b", "  c", "d", "1+2*3", " 1 + 2", strings.Repeat(" ", 15) + "d", strings.Repeat(" ", 17) + "c"}
	const alphabet = "abcxB12+*-_"
	for range 6 {
		var b strings.Builder
		for range 1 + rng.Intn(8) {
			if rng.Intn(4) == 0 {
				b.WriteString(strings.Repeat(" ", 1+rng.Intn(2)))
				continue
			}
			b.WriteByte(alphabet[rng.Intn(len(alphabet))])
		}
		ins = append(ins, b.String())
	}
	return ins
}
