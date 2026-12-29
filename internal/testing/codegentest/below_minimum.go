package codegentest

import (
	"fmt"
	"strings"
)

// BelowMinimumCase is a Document in which walks of run sites or skip runs with a minimum reach records
// before they have matched it, where the iterations of the record decide whether they do ("Run Sites" in
// spec/runtime/parsing.md). The Document is parsed first and after each round of edits.
type BelowMinimumCase struct {
	Name, Grammar, Text string
	Rounds              [][]DocumentEdit
	// Short reports that in some parse the iterations of a record leave a walk below its minimum, so
	// that taking the record as one of enough iterations changes the result. Empty reports that in some
	// parse only the last iteration of a record, which matched the empty string, reaches the minimum.
	Short, Empty bool
	// Both reports that in a parse of Text without a Document, walks with values and walks without them
	// evaluate the element at one position of a site that keeps records. In a parse of a Document none do,
	// since the rule of such a site is merged ("Evaluations of Rules" in spec/runtime/parsing.md).
	Both bool
}

// belowMinimumLetters is the literal of BelowMinimumLag, long enough that evaluating one iteration
// again outweighs what a Document saves around it.
const belowMinimumLetters = "abcdefghijklmnopqrstuvwxyzABCD"

// BelowMinimumLag returns a Document of n items whose rule L, a repetition of a literal with a minimum
// of least, is walked for each item in calls that see different values of the variable v, while the
// site of L reads only whether v is 3. The first round makes 2n edits without a parse between them,
// after which the entries of L lag too far behind to be reused, and the second changes the alternative
// that every item matches. The walks of L that the last parse makes then reach records before their
// minimum: where they evaluate the iterations up to the minimum again, as an ordinary parse does, the
// parse counts more units than one from scratch, whose entries answer the calls.
func BelowMinimumLag(least, n int) BelowMinimumCase {
	const lit = belowMinimumLetters
	min := "+"
	if least > 1 {
		min = fmt.Sprintf("#repeat(%d,)", least)
	}
	lits := strings.Repeat(lit, least)
	q := func(s string) string { return "\"" + s + "\"" }
	grammar := `var v int = 0

@start
rule main = Warm ";" Item* !.
rule Warm = (&(L "x") "q" / ` + q(lit) + `)*
rule L = { v != 3 } (` + q(lit) + ` X)` + min + `
rule X = ""
rule C = { v := 3 } !L { v := 1 } &(L ";") { v := 2 } &(L ";")
rule Item = "x" ` + q(lit) + ` C ` + q(lits) + ` ";" "." [0-9] "!" / "x" &(L "z") / "x" ` + q(lit) +
		` { v := 1 } &(L ";") { v := 2 } &(L ";") ` + q(lits) + ` ";" "." [0-9] "?"`
	head := strings.Repeat(lit, 4) + ";"
	item := "x" + lit + lits + ";.0!"
	digits := make([]DocumentEdit, 0, 2*n)
	for i := range 2 * n {
		at := len(head) + i%n*len(item) + len(item) - 2
		digits = append(digits, DocumentEdit{Start: at, End: at + 1, Text: []string{"1", "0"}[i/n]})
	}
	marks := make([]DocumentEdit, 0, n)
	for i := range n {
		at := len(head) + i*len(item) + len(item) - 1
		marks = append(marks, DocumentEdit{Start: at, End: at + 1, Text: "?"})
	}
	return BelowMinimumCase{Name: fmt.Sprintf("lag/%d", least), Grammar: grammar,
		Text: head + strings.Repeat(item, n), Rounds: [][]DocumentEdit{digits, marks}}
}

// belowMinimumEvery calls L, with a minimum of 3, at every element of the text, so that its walks from
// the later ones begin at a record of an earlier walk: the last two hold fewer iterations than the
// minimum, and the one before them exactly as many. An ordinary parse evaluates the last two walks, as
// it takes a record only from the minimum on.
const belowMinimumEvery = `@start
rule main = (&L "a" "b" / "ab")* !.
rule L = ("ab" X)#repeat(3,)
rule X = ""`

// BelowMinimumEvery returns the Document of belowMinimumEvery with n elements, and an edit that adds one.
func BelowMinimumEvery(n int) BelowMinimumCase {
	return BelowMinimumCase{Name: fmt.Sprintf("every/%d", n), Grammar: belowMinimumEvery, Text: strings.Repeat("ab", n),
		Rounds: [][]DocumentEdit{{{Start: 2 * n, End: 2 * n, Text: "ab"}}}, Short: true}
}

// BelowMinimumCases are the walks that reach a record before their minimum of 3 at each distance from
// it. The first alternative of main walks L after the k elements "x" at the start of the text, and
// leaves a record of n iterations there; the second walks L from the start, so that it reaches the
// record with k iterations of its own. The edits change the end of the text, which decides the
// alternative, and take an iteration away. The families hold a list record, a record without values, one
// of a site that reads a variable, one that holds recovered errors, one whose last iteration matched the
// empty string, and one of a recovery skip.
func BelowMinimumCases() []BelowMinimumCase {
	const values = "@start\nrule main = PRE L \"!\" / L \"?\" / . R\nrule R = [xabce!?]*\n"
	// A repetition whose element is no pure scan is a run site only under a loop that can walk it again.
	const loop = "@start\nrule main = (PRE L \"!\" / L \"?\" / .)* !.\n"
	const free = "@start\nrule main = &(PRE L \"!\") R / &(L \"?\") . R / . . R\nrule R = [xabce!?]*\n"
	families := []struct {
		name, head, main, l, element string
		empty                        bool
	}{
		{"values", "", values, `rule L = ("x" / "ab")#repeat(3,)`, "ab", false},
		{"value-free", "", free, `rule L = ("x" / "ab")#repeat(3,)`, "ab", false},
		{"keyed", "var v int = 0\n", loop, `rule L = ({ v != 3 } ("x" / "ab"))#repeat(3,)`, "ab", false},
		{"recovered", "", loop, `rule L = ("x" / "a" ("b" #recover(skip=[c])))#repeat(3,)`, "ac", false},
		{"empty last", "", values, `rule L = ("x"? "ab"?)#repeat(3,)`, "ab", true},
	}
	var cs []BelowMinimumCase
	for _, f := range families {
		for k := 1; k <= 2; k++ {
			for n := 1; n <= 4; n++ {
				main := strings.ReplaceAll(f.main, "PRE", strings.TrimSpace(strings.Repeat("\"x\" ", k)))
				text := strings.Repeat("x", k) + strings.Repeat(f.element, n) + "?"
				end := len(text)
				c := BelowMinimumCase{Name: fmt.Sprintf("%s/%d+%d", f.name, k, n), Grammar: f.head + main + f.l, Text: text,
					Rounds: [][]DocumentEdit{
						{{Start: end - 1, End: end, Text: "!"}},
						{{Start: end - 1, End: end, Text: "?"}},
						{{Start: k, End: k + len(f.element)}},
					}}
				if !f.empty {
					// The record of the first parse, or after the last edit one of an iteration less, is short.
					c.Short = k+n-1 < 3 && n > 1 || k+n < 3
				}
				cs = append(cs, c)
			}
		}
	}
	// "x" and "ab" are one iteration, so a walk from the start has n iterations and the empty one after
	// them: two for the text of one "ab", which is short, and three for the text of two.
	cs = append(cs,
		BelowMinimumCase{Name: "empty last/short", Grammar: emptyLastBelow, Text: "xab?", Short: true},
		BelowMinimumCase{Name: "empty last/reaches", Grammar: emptyLastBelow, Text: "xabab?", Empty: true},
		BelowMinimumCase{Name: "skip run", Grammar: `@start
rule main = (y "!" / [ac])* !.
rule y = ("b" #recover(skip=([a] X)#repeat(3,))) "c"
rule X = ""`, Text: strings.Repeat("a", 6) + "c",
			Rounds: [][]DocumentEdit{{{Start: 0, End: 1}}, {{Start: 5, End: 6}}}})
	for _, n := range []int{2, 3} {
		cs = append(cs, BelowMinimumCase{Name: fmt.Sprintf("skip run/%d", n), Grammar: skipBelow, Text: strings.Repeat("a", n) + "c?",
			Rounds: [][]DocumentEdit{{{Start: 0, End: 0, Text: "a"}}, {{Start: 0, End: 1}}}, Short: n == 2})
	}
	// The record that the second walk takes after one iteration of its own holds 69,999, more than 16 bits
	// count: with them the walk has exactly its minimum, and after the last edit one less.
	const long = 70000
	text := "x" + strings.Repeat("ab", long-1) + "?"
	cs = append(cs, BelowMinimumCase{Name: "long", Grammar: strings.ReplaceAll(values, "PRE", `"x"`) + fmt.Sprintf(`rule L = ("x" / "ab")#repeat(%d,)`, long), Text: text,
		Rounds: [][]DocumentEdit{
			{{Start: len(text) - 1, End: len(text), Text: "!"}},
			{{Start: len(text) - 1, End: len(text), Text: "?"}},
			{{Start: 1, End: 3}},
		}, Short: true})
	return append(cs, valueFreeFirstCases()...)
}

// skipBelow walks the skip of y from the second "a" and then from the first, which takes the record of
// the first walk after one iteration of its own. With two "a" the skip stays below its minimum and y
// fails, and with three it has it, by the iterations of the record alone.
const skipBelow = `@start
rule main = ("a" y "!" / y "?" / [ac?])* !.
rule y = ("b" #recover(skip=([a] X)#repeat(3,))) "c"
rule X = ""`

// valueFreeFirst walks the site of L from the second element for F, whose action uses no value, and then
// from the first for its values. L is a merged rule, so both walks have values, and the second takes the
// record of the first, below its minimum too.
const valueFreeFirst = `@start
rule main = ("x" F "!" / L "?")* !.
rule F = L => 1
rule L = ("x" / "ab")#repeat(3,)`

// valueFreeFirstCases returns the Documents of valueFreeFirst with n elements "x". The walk from the first
// has fewer than its minimum of 3 at n = 2, and the one from the second up to n = 3. The first parse
// fails, as the text has not the end that the second alternative needs; the edits add it, and add and
// take away an element.
func valueFreeFirstCases() []BelowMinimumCase {
	var cs []BelowMinimumCase
	for n := 2; n <= 4; n++ {
		cs = append(cs, BelowMinimumCase{Name: fmt.Sprintf("value-free first/%d", n), Grammar: valueFreeFirst, Text: strings.Repeat("x", n),
			Rounds: [][]DocumentEdit{
				{{Start: n, End: n, Text: "?"}},
				{{Start: 0, End: 0, Text: "x"}},
				{{Start: 1, End: 2}},
			}, Short: n == 2})
	}
	// With the third alternative the two walks begin at every element, so that the site keeps records in
	// other parses than those of a Document too, where the walks above, two in all, turn no site hot in time.
	cs = append(cs, BelowMinimumCase{Name: "value-free first/stepped", Grammar: strings.Replace(valueFreeFirst, `L "?")*`, `L "?" / "x")*`, 1),
		Text: strings.Repeat("x", 12), Rounds: [][]DocumentEdit{{{Start: 0, End: 0, Text: "x"}}, {{Start: 5, End: 7}}}, Both: true})
	return cs
}

// emptyLastBelow is the family "empty last" of BelowMinimumCases whose first alternative walks from the
// end of the first iteration, so that the second takes the record after one iteration of its own.
const emptyLastBelow = `@start
rule main = "xab" L "!" / L "?" / . R
rule R = [xab!?]*
rule L = ("x"? "ab"?)#repeat(3,)`
