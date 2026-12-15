package codegentest

import (
	"fmt"
	"math/rand"
	"strings"
)

// GuardDemandCases are stream grammars whose guards skip alternatives at the first units of their
// inputs, with inputs short enough to interrupt at each unit: guards of a literal and of a class with
// no event before the terminal, and with calls on the way, which count units before the terminal reads
// (spec/flow-ir/lowering.md#guards); a case-folded literal and multi-byte literals and classes, whose
// bytes a reader can split; guards through trivia, with runs of one-byte and of multi-byte
// characters and with a run that stops at a three-byte character; multi-byte terminals across the
// input limit, also on input loaded to its end; and random grammars of such alternatives
// (RandomGuardDemandCase), a few in the default tier and many in the long tier. A parse that reads a
// reader or a stream demands its input as it goes, and with an input limit a demand fails the parse: a guard must demand where the evaluation
// of the alternative it skips demands, after the units of its calls, so the parses interrupt with the
// same units and the same request as without guards.
func GuardDemandCases() []Case {
	cases := []Case{
		{Name: "literal guard", Src: `rule main = item* #stream
rule item = (x:"a" => text($x)) / "x"`, Inputs: []string{"xx", "ax", "xa", "ab", "aax"}},
		{Name: "class guard after a call", Src: `rule main = item* #stream
rule item = r / "x"
rule r = [a-c] "!"`, Inputs: []string{"xx", "ax", "b!xa", "xb!", "a!c"}},
		{Name: "literal guard after a call", Src: `rule main = item* #stream
rule item = r / "x"
rule r = "ab" "!"`, Inputs: []string{"xx", "ab!x", "xab", "aab!", "x!"}},
		{Name: "literal guard after two calls", Src: `rule main = item* #stream
rule item = (x:r => text($x)) / "x"
rule r = s "!"
rule s = "a"`, Inputs: []string{"xx", "a!x", "xa", "a!a!b"}},
		{Name: "folded literal guard after a call", Src: `rule main = item* #stream
rule item = r / "x"
rule r = ("ab") #ignorecase "!"`, Inputs: []string{"xx", "AB!x", "xAb!", "aBx"}},
		{Name: "multi-byte literal guard after a call", Src: `rule main = item* #stream
rule item = r / "x" / "è"
rule r = "é!"`, Inputs: []string{"xè", "é!x", "èé!", "x\xc3", "éé"}},
		{Name: "multi-byte class guard after a call", Src: `rule main = item* #stream
rule item = r / "x" / "à"
rule r = [é-ë] "!"`, Inputs: []string{"xà", "ê!x", "àé!", "x\xc3", "世"}},
		{Name: "guard through trivia", Src: `rule main = item* #stream
rule item = (ws "a" => nil) / (ws "x" => nil)
rule ws = [ ]*`, Inputs: []string{"  x", "x  a", "   ", "ax!", " a x"}},
		{Name: "guard through trivia after calls", Src: `rule main = item* #stream
rule item = a / b / "!"
rule a = sp "a"
rule b = sp "x"
rule sp = ws
rule ws = [ \t]*`, Inputs: []string{"  x", "x\t a", " !", "\t\t\t"}},
		{Name: "guard through multi-byte trivia", Src: `rule main = item* #stream
rule item = (ws "é" => nil) / (ws ("x" / [à-â]) => nil)
rule ws = [  ]*`, Inputs: []string{" x", "  à", "  ", "é á", " \xc2"}},
		// The run stops at a three-byte character, which the scan of the evaluation reads whole, while
		// the literal terms compare it only up to the byte at which it differs from them: at the last
		// byte for "丗", at the first for "a".
		{Name: "guard through trivia before a three-byte character", Src: `rule main = item* #stream
rule item = (ws "a" => nil) / (ws "丗" => nil) / "世"
rule ws = [ ]*`, Inputs: []string{" 世", "世", "a世", "  世a", " 丗世", " \xe4\xb8"}},
		// A multi-byte literal and multi-byte characters straddle each input limit: the comparison
		// and the decoding demand every unit they examine, whether or not the reader has supplied it.
		{Name: "multi-byte terminals across the input limit", Src: `rule main = item* #stream
rule item = "世界" / [ä-ü] / "a"`, Inputs: []string{"世界a", "a世界", "世x", "äa", "\xe4\xb8a", "a\xc3"}},
		{Name: "any character across the input limit", Src: `rule main = item* #stream
rule item = .`, Inputs: []string{"é", "aé", "世"}},
		// The lookahead reads to the end of the input first, so that the literals after it compare
		// input loaded to its end, which they demand as they examine it.
		{Name: "literals on input loaded to its end", Src: `rule main = &(.* $$) item* #stream
rule item = "世界" / "ab" / "a"`, Inputs: []string{"世界a", "a世界", "abab", "a世x", "aab"}},
	}
	n := 4
	if allCases {
		n = 200
	}
	for seed := range n {
		cases = append(cases, RandomGuardDemandCase(int64(seed)))
	}
	return cases
}

// RandomGuardDemandCase returns a random stream grammar whose elements are choices of alternatives
// that begin with literals, classes, calls of rules that do, and trivia, over a small alphabet of
// one-byte and multi-byte characters, with random inputs over that alphabet and an invalid byte.
func RandomGuardDemandCase(seed int64) Case {
	rng := rand.New(rand.NewSource(seed))
	chars := []string{"a", "b", "x", " ", "é", "è", "!"}
	term := func() string {
		switch rng.Intn(4) {
		case 0:
			return fmt.Sprintf("%q", chars[rng.Intn(len(chars))])
		case 1:
			return fmt.Sprintf("%q", chars[rng.Intn(len(chars))]+chars[rng.Intn(len(chars))])
		case 2:
			return "[a-bé]"
		default:
			return "[xè!]"
		}
	}
	var rules []string
	nRules := 1 + rng.Intn(3)
	for i := range nRules {
		var body string
		switch {
		case i+1 < nRules && rng.Intn(2) == 0:
			body = fmt.Sprintf("r%d %s", i+1, term())
		case rng.Intn(3) == 0:
			body = "ws " + term()
		default:
			body = term() + " " + term()
		}
		rules = append(rules, fmt.Sprintf("rule r%d = %s", i, body))
	}
	var alts []string
	for range 2 + rng.Intn(2) {
		switch rng.Intn(4) {
		case 0:
			alts = append(alts, term())
		case 1:
			alts = append(alts, "(ws "+term()+" => nil)")
		default:
			alts = append(alts, fmt.Sprintf("r%d", rng.Intn(nRules)))
		}
	}
	alts = append(alts, ".")
	src := "rule main = item* #stream\nrule item = " + strings.Join(alts, " / ") + "\n" + strings.Join(rules, "\n") + "\nrule ws = [ ]*"
	inputs := make([]string, 6)
	for i := range inputs {
		var b strings.Builder
		for range 1 + rng.Intn(5) {
			if rng.Intn(12) == 0 {
				b.WriteString("\xc3")
				continue
			}
			b.WriteString(chars[rng.Intn(len(chars))])
		}
		inputs[i] = b.String()
	}
	return Case{Name: fmt.Sprintf("random %d", seed), Src: src, Inputs: inputs}
}
