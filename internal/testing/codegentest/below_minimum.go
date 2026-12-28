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
}

// Edits returns the edits of all rounds in order, for a driver that parses after each.
func (c BelowMinimumCase) Edits() []DocumentEdit {
	var es []DocumentEdit
	for _, r := range c.Rounds {
		es = append(es, r...)
	}
	return es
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
	const free = "@start\nrule main = &(PRE L \"!\") R / &(L \"?\") . R / . . R\nrule R = [xabce!?]*\n"
	families := []struct {
		name, head, main, l, element string
		empty                        bool
	}{
		{"values", "", values, `rule L = ("x" / "ab")#repeat(3,)`, "ab", false},
		{"value-free", "", free, `rule L = ("x" / "ab")#repeat(3,)`, "ab", false},
		{"keyed", "var v int = 0\n", values, `rule L = ({ v != 3 } ("x" / "ab"))#repeat(3,)`, "ab", false},
		{"recovered", "", values, `rule L = ("x" / "a" ("b" @error("need b") #recover(skip=[c])))#repeat(3,)`, "ac", false},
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
	return cs
}

// emptyLastBelow is the family "empty last" of BelowMinimumCases whose first alternative walks from the
// end of the first iteration, so that the second takes the record after one iteration of its own.
const emptyLastBelow = `@start
rule main = "xab" L "!" / L "?" / . R
rule R = [xab!?]*
rule L = ("x"? "ab"?)#repeat(3,)`
