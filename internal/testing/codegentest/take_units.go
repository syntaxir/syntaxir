package codegentest

import "strings"

// The grammars of TakeCases. In each, the start rule calls a rule that walks a site at every position, and
// fails after the walk, so the walks restart one position later each time.
const (
	// NestedTakesGrammar walks two sites without a key inside a repetition that is no site, as it has a
	// maximum: once both sites are hot, the iterations of that repetition advance only by takes.
	NestedTakesGrammar = `@start
rule main = item* #stream $$
rule item = (-r "!" / [abcd])* ";"
rule r = (("ab")* ("cd")*)#repeat(0,1000000000)
`
	// fixedKeyTakes walks a site keyed by a variable that its element reads and does not bind.
	fixedKeyTakes = `var v string
@start
rule main = item* #stream $$
rule item = { v := "bb" } (-r "!" / [ab])* ";"
rule r = ({ v != "" } "ab")*
`
	// boundKeyTakes walks a site whose element binds the variable of its key.
	boundKeyTakes = `var v string
@start
rule main = item* #stream $$
rule item = { v := "bb" } (-r "!" / [ab])* ";"
rule r = ({ v != "" } "ab" { v := v })*
`
	// skipTakes walks the skip of a recovery.
	skipTakes = `@start
rule main = item* #stream $$
rule item = (-y "!" / [ac])* ";"
rule y = ("b" #recover(skip=([a] X)*)) "c"
rule X = ""
`
	// emptyLastTakes walks a site whose walks end with an iteration that matches the empty string, and
	// walks it again where they end.
	emptyLastTakes = `@start
rule main = item* #stream $$
rule item = (-r "!" / [ab])* (-r "?")? ";"
rule r = E*
rule E = "ab"?
`
	// emptyLastKeyTakes is emptyLastTakes with a key.
	emptyLastKeyTakes = `var v string
@start
rule main = item* #stream $$
rule item = { v := "bb" } (-r "!" / [ab])* (-r "?")? ";"
rule r = ({ v != "" } E)*
rule E = "ab"?
`
	// thresholdTakes walks a site without a key over characters of one to four bytes, and thresholdKeyTakes
	// one with a key.
	thresholdTakes = `@start
rule main = item* #stream $$
rule item = (-r "!" / x)* ";"
rule r = x*
rule x = [^;!]
`
	thresholdKeyTakes = `var v string
@start
rule main = item* #stream $$
rule item = { v := "é" } (-r "!" / x)* ";"
rule r = ({ v != "" } x)*
rule x = [^;!]
`
)

// TakeCases are the grammars of EqualUnitsCases in whose parses walks of hot sites take records, or stop
// just before a site turns hot. A walk that takes a record counts 1 at a site without a key where the
// record holds an iteration that advanced, and the key of a keyed site in any case, so the units of each
// parse depend on which walks take one. The inputs of the last two are runs of a character of one to four
// bytes, or of an invalid byte, around the hot span of run sites (64 position units) in characters and in
// bytes.
func TakeCases() []Case {
	var runs []string
	for _, c := range []struct {
		char string
		span int // the characters of the first run of 64 bytes or more
	}{{"a", 64}, {"é", 32}, {"日", 22}, {"😀", 16}, {"\xff", 64}} {
		for _, n := range []int{c.span - 1, c.span, c.span + 1, c.span + 2, 63, 64, 65, 66} {
			runs = append(runs, strings.Repeat(c.char, n)+";")
		}
		// Runs on both sides of the span one after another, which share the state of the site.
		runs = append(runs, strings.Repeat(c.char, 40)+";"+strings.Repeat(c.char, 70)+";"+strings.Repeat(c.char, 9)+";")
	}
	nested := strings.Repeat("ab", 40) + strings.Repeat("cd", 40) + strings.Repeat("abcd", 10) + ";"
	ab := strings.Repeat("ab", 40) + ";"
	return []Case{
		{Name: "takes, nested sites", Src: NestedTakesGrammar, Inputs: []string{nested, nested + "ab;" + nested, nested + "x"}},
		{Name: "takes, fixed key", Src: fixedKeyTakes, Inputs: []string{ab, ab + "aab;" + ab, ab + "x"}},
		{Name: "takes, bound key", Src: boundKeyTakes, Inputs: []string{ab, ab + "aab;" + ab, ab + "x"}},
		{Name: "takes, skip run", Src: skipTakes, Inputs: []string{strings.Repeat("a", 30) + "c;", strings.Repeat(strings.Repeat("a", 30)+"c;", 2)}},
		{Name: "takes, empty last iteration", Src: emptyLastTakes, Inputs: []string{ab, ab + "aab;" + ab, ab[:80] + "?;"}},
		{Name: "takes, empty last iteration and key", Src: emptyLastKeyTakes, Inputs: []string{ab, ab + "aab;" + ab, ab[:80] + "?;"}},
		{Name: "takes, hot span", Src: thresholdTakes, Inputs: runs},
		{Name: "takes, hot span and key", Src: thresholdKeyTakes, Inputs: runs},
	}
}
