package codegentest

import (
	"math/rand"
	"strings"
)

// ScanSiteGrammars are grammars with scan sites (see "Scan Sites" in spec/runtime/parsing.md):
// repetitions of one character in rules that call no rule, which a failed alternative restarts at
// the same position, in rules called from one place or more, and under labels, captures and
// actions. Their parse trees hold the values of the scan sites, which later walks share.
var ScanSiteGrammars = []struct{ Name, Src, Alphabet string }{
	{"a scan restarted by alternatives", `rule main = (r "!" / r "?" / r "w" / [abz])* $$
rule r = [ab]*`, "abz!?w"},
	{"a repetition of groups", `rule main = (r "!" / r "?" / [ab/z\n])* $$
rule r = [ ab]* ("//" [^\n]* [ ab]*)*`, " ab/z!?\n"},
	{"calls at the same position", `rule main = e " " ws $$
rule e = "(" e? (ws ")")?
rule ws = [ ]*`, "( )"},
	{"lookahead and silent calls", `rule main = (!(ws "!") "x" / ws "!" / ws "?" / [,y ])* $$
rule ws = [ ]*`, "x!? y,"},
	{"expectations", `rule main = (ws "a" ws "b" / ws "a" ws "c" / ws "d")* $$
rule ws = [ \t]*`, "abcd \t"},
	{"recovery in the caller", `rule main = s* $$
rule s = (ws "a" ws ";" / ws "a" ws "!") #recover(skip=[^;]* ";")
rule ws = [ ]*`, "a ;!"},
	{"memoized callers of a scan", `rule main = (a ";" / a ":" / b ";" / b ":" / c ";" / c ":" / d ";" / d ":" / [;: ])* $$
rule a = ws "x"
rule b = ws "y"
rule c = ws "z"
rule d = ws "w"
rule ws = [ ]*`, "xyzw;:  "},
	{"a called scan with a minimum", `rule main = (r "!" / r "?" / [ab ])* $$
rule r = [ab]+`, "ab!? "},
	{"a minimum above the hot span in text", `rule main = (w / [ab ])* $$
rule w = (r "!" / r "?") #atomic
rule r = [ab] #repeat(5,)`, "ab!? "},
	{"a minimum above the hot span", `rule main = (r "!" / r "?" / [ab ])* $$
rule r = [ab] #repeat(5,)`, "ab!? "},
	{"several sites with labels", `rule main = (r "!" / r "?" / [abz ])* $$
rule r = x:[ab]* [ ]* y:[z]*`, "abz !?"},
	{"captures and actions", `rule main = (r "!" / r "?" / s "w" / s "z" / [ab ])* $$
rule r = xs:[ab]* => text($xs) + "."
rule s = c:[ab]+ d:[ ]* => text($c) + "," + text($d)`, "ab !?wz"},
	{"a rule called once in a recursion", `rule main = e " " ws $$
rule e = "(" e? (ws ")")? / ws "!"
rule ws = xs:[ ]* => text($xs)`, "( )!"},
	{"lookaheads around an action", `rule main = (&(r "!") r "!" / !(r "?") r "w" / r "?" / [ab ])* $$
rule r = c:[ab]* => text($c)`, "ab !?w"},
	// Walks that start at each position of one run, in rising and in falling order, and take the
	// stride records of the crossings that the walks before them passed; the lists of the walks
	// share the elements of the run.
	{"walks from inside a run", `rule main = (r "!" / [ab])* $$
rule r = [ab]*`, "ab!"},
	{"walks from inside a run in a lookahead", `rule main = ([ab] !(r "!"))* r "!"? $$
rule r = [ab]*`, "ab!"},
	{"descending starts", `rule main = x:r / [ab!?]* $$
rule r = [ab] y:r "?" / x:w "!"
rule w = xs:[ab]*`, "ab!?"},
	{"wide characters in a run", `rule main = (r "!" / r "?" / [日aé])* $$
rule r = [日aé]*`, "日aé!?"},
}

// ScanBelowMinimum is a grammar whose rule r examines a run of x and the run of y after it, and then
// walks the scan site of the lookahead, whose minimum is above the hot span and whose value the
// predicate reads: a run of 16 to 19 x fails there after the walk reached the hot span.
const ScanBelowMinimum = `@start
rule main = r* !.
rule r = [x]* [y]* "!" / &(t:[x] #repeat(20,) { len($t) > 0 }) "x" / [x] / [y] / [z]`

// ScanExamined is a grammar whose rule r examines a run of x and the run of y after it, and then tries
// the alternative Alt, which walks the run of x again and ends before the y.
type ScanExamined struct{ Name, Alt string }

// ScanExaminedForms are the alternatives that walk 50 x in different ways: in a lookahead and outside
// it, with a minimum above and below the count, with and without a value.
var ScanExaminedForms = []ScanExamined{
	{"capture in a lookahead", `&(t:[x] #repeat(100,)) "x"`},
	{"capture read in a lookahead", `&(t:[x] #repeat(100,) { len($t) >= 0 }) "x"`},
	{"capture outside a lookahead", `t:[x] #repeat(100,) "x"`},
	{"no capture", `&([x] #repeat(100,)) "x"`},
	{"minimum reached", `&(t:[x] #repeat(10,) { len($t) >= 0 }) "x"`},
}

// ScanExaminedText is a text of the grammars of ScanExaminedForms. When its last character becomes
// "!", the first alternative of r matches all of it.
var ScanExaminedText = strings.Repeat("x", 50) + strings.Repeat("y", 100) + "z"

// Grammar returns the grammar of the form.
func (f ScanExamined) Grammar() string {
	return `@start
rule main = r* !.
rule r = [x]* [y]* "!" / ` + f.Alt + ` / [x] / [y] / [z]`
}

// ScanBelowMinimumUnits is a grammar whose rule r walks its scan site from one start five times, short
// of the minimum of the site when the input has fewer than 100 x.
const ScanBelowMinimumUnits = `rule main = r "a" / r "b" / r "c" / r "d" / r "e"
rule r = t:[x] #repeat(100,) => len(text($t))
`

// ScanPastBelowMinimum is a grammar whose rule r walks its scan site from the 13th x first, in
// lookaheads and outside them, and then from the first x: on 30 x the walks from the 13th fall short
// of the minimum and leave records, and those from the first match. With a hot span of 2 they take a
// record of the walks that fell short.
const ScanPastBelowMinimum = `rule main = &(xs r "a") "x" / &(xs r "b") "x" / &(xs r "c") "x" / &(xs r "d") "x" / xs r "a" / xs r "b" / xs r "c" / xs r "d" / r "a" / r "b" / r "c" / r "d" / n:r "w" => $n
rule xs = "xxxxxxxxxxxx"
rule r = t:[x] #repeat(20,) => len(text($t))
`

// ScanThroughBelowMinimum is a grammar whose rule r walks its scan site from the 15th x first and then
// from the first: on 33 x the walks from the 15th match 19 characters, fall short of the minimum and
// leave a record at the stride position 32, which the first walk from the first x takes, so that its
// list, the value of the parse, ends with an element that a walk that failed gathered.
const ScanThroughBelowMinimum = `rule main = xs r "a" / xs r "b" / xs r "c" / xs r "d" / n:r "w" => $n
rule xs = "xxxxxxxxxxxxxx"
rule r = t:[x] #repeat(20,) => $t
`

// ScanSiteInputs returns the inputs a grammar of ScanSiteGrammars is parsed with: n random strings
// over alphabet (SkipRunInputs) and strings with long runs of each character that the walks restart
// at.
func ScanSiteInputs(alphabet string, n int, rng *rand.Rand) []string {
	in := SkipRunInputs(alphabet, n, rng)
	for _, c := range alphabet {
		for _, n := range []int{3, 40, 150} {
			run := strings.Repeat(string(c), n)
			in = append(in, run+"x;", run+"z:")
			in = append(in, run, run+"!", run+"?", run+"x", "("+run, "("+run+"("+run+")", run+" "+run+"!")
		}
	}
	return in
}

// ScanSiteCases returns the cases of ScanSiteGrammars, each with n random inputs and the inputs
// with long runs.
func ScanSiteCases(n int) []Case {
	rng := rand.New(rand.NewSource(134))
	var cases []Case
	for _, g := range ScanSiteGrammars {
		cases = append(cases, Case{Name: "scan sites/" + g.Name, Src: g.Src, Inputs: ScanSiteInputs(g.Alphabet, n, rng)})
	}
	return cases
}
