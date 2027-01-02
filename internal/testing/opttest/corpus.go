// Package opttest holds the corpus of the backend-claims test of the optimization registry: the
// grammars on which a flag's witnesses (pass.Flag.Witnesses) show that it changes the parsers of the
// backends it lists, and on which the long tier shows that it changes no other backend's parser.
package opttest

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/bench/textcompare"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// Corpus returns the cases of the backend-claims test: the cases of the flag parity corpus, and cases of
// the shapes that the other flags act on. The inputs of a case are those that the transcripts of the
// reference controls (internal/testing/reftest) parse where it is a witness.
func Corpus() []codegentest.Case {
	cases := codegentest.FlagParityCases()
	kw, kwIn := codegentest.OutlineKeywords()
	cases = append(cases,
		codegentest.Case{Name: "outlined keywords", Src: kw, Inputs: kwIn},
		codegentest.Case{Name: "class tables", Src: "rule main = ([a-cf-hk-mp-rt-vx-z0-35-7]+ / [^a-cf-hk-mp-rt-vx-z0-35-7 ]+ / -\" \")* $$\n"},
		codegentest.Case{Name: "terminals", Src: "rule main = (-([aA] [bB] / [cC] [dD] / [eE] [fF] / [gG] [hH] / [iI] [jJ] / [kK] [lL] / [mM] [nN] / [oO] [pP]) / -\" \")* $$\n"},
		// The operand lines of the two Operators Rules call one rule, so their generated Go helpers are equal.
		codegentest.Case{Name: "equal bodies", Src: "rule main = a \",\" b $$\nrule a = #operators {\n    operand n\n    level { infix left \"+\" }\n}\nrule b = #operators {\n    operand n\n    level { infix left \"*\" }\n}\nrule n = [0-9]+\n"},
		codegentest.Case{Name: "typed text fields", Src: textcompare.Grammar, Inputs: textcompare.Inputs},
		codegentest.ListFieldsCases[0],
		codegentest.Case{Name: "many memoized rules", Src: manyMemoizedRules(70), Inputs: []string{"", "k0!", "k0? k69ab! k35?", "k1x!k2!", "k70!", "k3ab?  k3ab!", "k12"}},
		// A memoized rule called for its value and as a value-free twin at one position: the build
		// decides no setting there, so these check that no setting changes which calls take twins.
		codegentest.Case{Name: "twins of bodies", Src: codegentest.TwinBodies, Inputs: codegentest.TwinInputs},
		codegentest.Case{Name: "twins of lines", Src: codegentest.TwinLines, Inputs: codegentest.TwinInputs},
		codegentest.Case{Name: "twins of projections", Src: codegentest.TwinProjections, Inputs: codegentest.TwinInputs},
		codegentest.Case{Name: "class forms", Src: classForms, Inputs: []string{"", "a0!c", "b_#é", "c9~日", "a0!x", "d0!a", "a00a", "a0 b", "\xff", "c_\U0001F600本"}},
		// The calculator with a left-recursive rule per level: its sums and products are step rules.
		codegentest.EqualUnitsCases()[0],
		// The calculator as an Operators Rule: its operator lines are single literals, so they are span-valued.
		codegentest.EqualUnitsCases()[1],
		// Captures read only as text that call string rules: the typed parser holds the ranges of their matches.
		codegentest.Case{Name: "text captures", Src: codegentest.TextCaptures, Inputs: codegentest.TextCaptureInputs},
		codegentest.Case{Name: "capture actions", Src: captureActions, Inputs: []string{"", "ab;", "ab! cd;", "? ?cd", "=a+b", "abc; de; ?x =a+b+c", "ab", "a;\xff"}},
		codegentest.Case{Name: "rule ends", Src: codegentest.RuleEnds, Inputs: codegentest.RuleEndsInputs},
		codegentest.Case{Name: "struct literals", Src: structLiterals, Inputs: []string{"", "a=b;", "a=;", "a=b; c=; d=e;", "a=b", "=b;", "a=b;\xff"}},
		// Nodes over long multi-byte text, past an ASCII prefix and around an invalid byte: the conversions
		// of their offsets to positions in code points, at the frontier of the parse and past the blocks
		// that the position index builds ahead.
		codegentest.Case{Name: "multibyte positions", Src: multibytePositions, Inputs: []string{"", "é",
			strings.Repeat("ab ", 50) + strings.Repeat("日本 é,", 1500), strings.Repeat("𝄞x;", 2000),
			strings.Repeat("é ", 3000) + "\xff" + strings.Repeat("a ", 100)}},
		codegentest.Case{Name: "capture frames", Src: captureFrames, Inputs: []string{"", "a=1;", "a=1+2*3; b=(1+2)*c,d,e;", "x=1;", "a=1+;b=2;", "a=((1);c=d;", "a=b,c", "日=1;", "a=1;\xff", "𝄞=1; a=b,c;"}},
		// A rule that calls no rule and repeats under an attribute, so that no record of a site covers it, is
		// a threshold rule: the inputs call it from one start by several alternatives, over runs shorter and
		// longer than the threshold, in one-byte and in multi-byte characters.
		codegentest.Case{Name: "threshold rules", Src: thresholdRules, Inputs: []string{"", "a", "  b", "    c  a", strings.Repeat(" ", 14) + "c", strings.Repeat(" ", 16) + "c",
			strings.Repeat(" ", 40) + "c" + strings.Repeat(" ", 18) + "b", strings.Repeat("é", 7) + "c", strings.Repeat("é", 8) + "c", strings.Repeat("é", 20) + "b" + strings.Repeat("𝄞", 9) + "c",
			strings.Repeat(" ", 30) + "d", strings.Repeat(" ", 17)}},
	)
	return cases
}

// thresholdRules calls the threshold rule w from one start by three alternatives.
const thresholdRules = "rule main = (w \"a\" / w \"b\" / w \"c\")* $$\nrule w = ((\"  \" / \"é\" / \"𝄞\") @error(\"pair\"))*\n"

// classForms is a grammar that matches single characters of classes of one, two and more ranges, negated
// and beyond ASCII, so that each is a class match of its own.
const classForms = `rule main = (t / -" ")* $$
rule t = [a-c] [0-9_] [^a-z0-9 ] [a-cf-hé日-本]
`

// captureActions is a grammar whose rule actions return one of their captures (=> $x): a node, a value
// that travels boxed and is boxed again with the range of the action's input, and an absent capture;
// the whole-rule action of its Operators Rule reads $value, which is not a capture, and stays evaluated.
const captureActions = `rule main = (i:item -" "*)* $$
rule item = sized / bang / query / sum
rule sized = n:size ";" => $n
rule bang = w:word "!" => $w
rule query = "?" o:opt => $o
rule sum = "=" e:expr => $e
rule size = w:word => len($w)
rule opt = x:word? => $x
rule expr = #operators {
    operand word
    level { infix left "+" }
} => $value
rule word = [a-z]+ #atomic
`

// structLiterals is a grammar whose actions build struct literals: each field is set and its value
// covered, a node and an absent one.
const structLiterals = `type Pair = { Key node[string]; Value *node[string] }
rule main = (p:pair -" "*)* $$
rule pair Pair = k:word "=" v:word? ";" => Pair{Key: $k, Value: $v}
rule word = [a-z]+ #atomic
`

// captureFrames is a grammar whose rules keep captures where a parse backtracks over them: in
// repetitions, left recursion, an Operators Rule, a predicate and recovery.
const captureFrames = `rule main = (s:stmt #recover(skip=(![;] .)* ";") -" "*)* $$
rule stmt = n:name "=" e:expr ";" {text($n) != "x"}
rule expr = #operators {
    operand atom
    level { infix left "+" }
    level { infix left "*" }
}
rule atom = d:[0-9]+ #atomic / "(" e:expr ")" / l:list
rule list = l:list "," x:name / x:name
rule name = [a-z]+ #atomic
`

const multibytePositions = `rule main = (w:word / s:sep)* $$
rule word = [^ ,;\n]+
rule sep = [ ,;\n]
`

// manyMemoizedRules returns a grammar of n rules that the parse memoizes, each called at two places, so
// that the first-call table of its parser has more entries than a dense table holds.
func manyMemoizedRules(n int) string {
	var alts, rules []string
	for i := range n {
		alts = append(alts, fmt.Sprintf("r%d \"!\" / r%d \"?\"", i, i))
		rules = append(rules, fmt.Sprintf("rule r%d = \"k%d\" w\n", i, i))
	}
	return "rule main = (item / -\" \")* $$\nrule item = " + strings.Join(alts, " / ") + "\nrule w = [a-z]*\n" + strings.Join(rules, "")
}
