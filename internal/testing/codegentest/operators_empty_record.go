package codegentest

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// EmptyRecordPair is a grammar that evaluates the Operators Rule w and then the Operators Rule v, whose
// value is the result, and the same grammar with a rule in place of w that matches the text of w and is
// no Operators Rule (Plain). An evaluation of v does not depend on the evaluations before it, so both
// have the same results.
//
// The last level of w that ends takes the recorded failure of an operator that consumed no input, in
// place of its right operand (spec/runtime/parsing.md, Expressions That Repeat Cost), and v begins with an
// expression that may apply such an operator at once. A parser that still held then that a right operand
// of such an operator follows would refuse the operator in v.
type EmptyRecordPair struct {
	Name          string
	Record, Plain string
}

// EmptyRecordSource is the grammar of the pair whose result shows a refused operator directly, and
// EmptyRecordInput an input of it.
var EmptyRecordSource = emptyRecordPair(0, 0, 0).Record

const EmptyRecordInput = "b-bz"

// emptyRecordFirst are the levels of w. Each of them parses the texts of emptyRecordTexts, juxtaposed
// operands under prefix operators.
var emptyRecordFirst = []string{
	`level { prefix "-" }; level { infix left _ }`,
	`level { prefix "-" }; level { infix right _ }`,
	`level { prefix "-" }; level { infix left "" }; level { postfix "!" }`,
	`level { prefix "-" }; level { infix left "*"? }`,
	`level { prefix "-" }; level { infix right "^" }; level { infix left _ }`,
}

// emptyRecordThen are the operands and levels of v. The parts of the last call rules, so an operator that is
// refused leaves out compute units too; the parts of the others count none where they match no input.
var emptyRecordThen = []string{
	`operand "a"*; level { infix right "^"* }`,
	`operand "a"*; level { infix left "^"* }`,
	`operand "a"?; level { infix none "^"? }`,
	`operand "a"; operand ""; level { infix right "" }`,
	`operand "a"?; level { infix left "+" }; level { infix right "^"? }`,
	`operand "a"?; level { infix left _ }; level { postfix "^" }`,
	`operand as; level { infix right hats }`,
}

// emptyRecordMains are the ways from the end of w to the begin of v: at once, after a lookahead and
// after an alternative that fails.
var emptyRecordMains = []string{
	`rule main = w x:v "z" $$ => $x`,
	`rule main = &w plain x:v "z" $$ => $x`,
	`rule main = (w "!" / plain) x:v "z" $$ => $x`,
}

func emptyRecordPair(first, then, main int) EmptyRecordPair {
	src := func(call string) string {
		return "@start\n" + strings.Replace(emptyRecordMains[main], "w", call, 1) + "\n" +
			"rule plain = [b\\-]+\n" +
			"rule o = \"b\"\n" +
			"rule w = #operators { operand o; " + emptyRecordFirst[first] + " }\n" +
			"rule v = #operators { " + emptyRecordThen[then] + " }\n" +
			"rule as = \"a\"*\n" +
			"rule hats = \"^\"*\n"
	}
	return EmptyRecordPair{
		Name:   fmt.Sprintf("w %d, v %d, main %d", first, then, main),
		Record: src("w"),
		Plain:  src("plain"),
	}
}

// EmptyRecordPairs returns the pairs of every w, v and way between them.
func EmptyRecordPairs() []EmptyRecordPair {
	var out []EmptyRecordPair
	for first := range emptyRecordFirst {
		for then := range emptyRecordThen {
			for main := range emptyRecordMains {
				out = append(out, emptyRecordPair(first, then, main))
			}
		}
	}
	return out
}

// EmptyRecordInputs returns the inputs of the pairs: every text of w before every text of v.
func EmptyRecordInputs() []string {
	var out []string
	for _, w := range []string{"b-b", "b--b", "bb-b", "b"} {
		for _, v := range []string{"", "a", "aa", "^", "a^a"} {
			out = append(out, w+v+"z")
		}
	}
	return out
}

// EmptyRecordCases returns, for the generated parsers, the pairs in which at most one of w, v and the way
// between them is not the first: the case 2i is the Record of a pair and the case 2i+1 its Plain.
func EmptyRecordCases() []Case {
	var out []Case
	add := func(first, then, main int) {
		p := emptyRecordPair(first, then, main)
		out = append(out, Case{Name: p.Name, Src: p.Record, Inputs: EmptyRecordInputs()},
			Case{Name: p.Name + ", plain", Src: p.Plain, Inputs: EmptyRecordInputs()})
	}
	for first := range emptyRecordFirst {
		add(first, 0, 0)
	}
	for then := 1; then < len(emptyRecordThen); then++ {
		add(0, then, 0)
	}
	for main := 1; main < len(emptyRecordMains); main++ {
		add(0, 0, main)
	}
	return out
}

// CheckEmptyRecord compares the results of the generated parsers of EmptyRecordCases within each pair.
// The lines are those of GeneratedParsersOutputs or TSParsersOutputs: the same number for every case,
// each beginning with a JSON object that holds the node.
func CheckEmptyRecord(t *testing.T, lines []string) {
	t.Helper()
	cases := EmptyRecordCases()
	if len(lines) == 0 || len(lines)%len(cases) != 0 {
		t.Fatalf("%d results of %d cases", len(lines), len(cases))
	}
	node := func(line string) string {
		var r struct{ Node json.RawMessage }
		if err := json.NewDecoder(strings.NewReader(line)).Decode(&r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		return string(r.Node)
	}
	per, matched := len(lines)/len(cases), 0
	for i := 0; i < len(cases); i += 2 {
		for k := range per {
			got, want := node(lines[i*per+k]), node(lines[(i+1)*per+k])
			if got != want {
				in := cases[i].Inputs[k*len(cases[i].Inputs)/per]
				t.Errorf("%s: input %q: %s after an Operators Rule, %s after another rule\n%s", cases[i].Name, in, got, want, cases[i].Src)
			}
			if want != "null" && want != `"null"` {
				matched++
			}
		}
	}
	if matched < len(lines)/4 {
		t.Errorf("only %d of %d results are nodes", matched, len(lines)/2)
	}
}
