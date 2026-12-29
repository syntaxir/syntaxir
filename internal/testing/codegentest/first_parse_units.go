package codegentest

import "strings"

// FirstParseUnitsCase is a grammar, with start rule main, and a text whose first parse as a Document
// must count at most the compute units of a parse of the text from scratch
// (spec/runtime/documents.md, Bound, item 1), where the Document does work that the parse from scratch
// does not.
type FirstParseUnitsCase struct {
	Name, Grammar, Text string
}

// FirstParseUnitsCases are the cases of FirstParseUnitsCase. In each, a memoized rule recovers an
// error at many positions where the parse from scratch calls it once, so that it defers the rule's
// memoization and neither stores nor takes the error, while the Document stores the first call:
//   - memoized item calls item once at each of 400 positions;
//   - memoized list of items calls x, a repetition of items, twice at the start, so that the parse
//     from scratch stores x on its second call.
var FirstParseUnitsCases = []FirstParseUnitsCase{
	{"memoized item",
		"rule main = s* $$\nrule s = item \".\"\nrule t = item \"?\"\n" +
			"rule item = (\"a\" @error(\"need a\") #recover(skip=[b])) z\nrule z = \"\"",
		strings.Repeat("b.", 400)},
	{"memoized list of items",
		"rule main = (x / y) $$\nrule y = x \"!\"\nrule x = item* z\nrule z = \"\"\n" +
			"rule item = \"a\" @error(\"need a\") #recover(skip=.)",
		strings.Repeat("ab", 20)},
}

// keyedWalkGrammar is a grammar whose run site in blk is keyed by the string v, which main binds to
// the text of head, and walked from every position of the repetitions of e that follow, so that each
// walk but the first takes the record of the first at its start.
func keyedWalkGrammar(e string) string {
	return "var v string\nrule main = h:head { v := text($h) } \";\" blk* $$\nrule head = [a-z]* #atomic\n" +
		"rule blk = ({ v != \"\" } e)* \"!\" / e\nrule e = " + e
}

// WalkUnitsCases are FirstParseUnitsCases whose walks count what they take from records. A parse from
// scratch walks the site cold, evaluating the rest of each walk, while a Document keeps records from the
// start and takes the rest from them, so it counts the key of each walk, and at least one unit, but at
// most the bound of the record:
//   - keyed m/L takes the rests of m walks of a site whose element is one character, with a key of
//     L bytes, so that the last walks take fewer iterations than the key's units;
//   - keyed heavy takes the rests of a site whose element e is memoized and matches eight
//     characters: the parse from scratch evaluates e once more at each position and from its third
//     walk on takes e from the memo for one unit, so that the rest of a walk counts fewer units there
//     than in the walk that made the record, but never fewer than its iterations;
//   - keyed rebinding n/L walks the site in c twice from each of n even positions, with v bound to
//     a key of L bytes there: the element's first iteration matches one character and binds v to the
//     empty string, and every later iteration matches two, so the key is shorter at every position
//     after a walk's start. The Document takes the record of the start on the second walk, whose
//     bound is 1 plus the short key's units, not the iterations of the rest;
//   - keyed nested n walks a site keyed by v, whose element advances only by a walk of a site without a
//     key, three times from the start of each of n segments: the Document takes the record of the outer
//     site on the third walk, where the parse from scratch evaluates it and takes the record of the inner
//     one. A take of the inner record must count a unit, as an iteration that a terminal advances does;
//   - keyed nested cold n does so with a key longer than the rest and an outer site that stays cold in
//     the parse from scratch, whose inner sites are hot from the first segment on;
//   - the plus forms have a minimum of 1 on the outer site, so that the Document takes the records
//     before the walk has it;
//   - keyed empty n walks a site twice from each of n positions where its element matches only the
//     empty string: the evaluation counts nothing, so the take of its record must count nothing.
var WalkUnitsCases = []FirstParseUnitsCase{
	{"keyed 50/1", keyedWalkGrammar(`"x"`), "a;" + strings.Repeat("x", 50)},
	{"keyed 50/64", keyedWalkGrammar(`"x"`), strings.Repeat("a", 64) + ";" + strings.Repeat("x", 50)},
	{"keyed 400/64", keyedWalkGrammar(`"x"`), strings.Repeat("a", 64) + ";" + strings.Repeat("x", 400)},
	{"keyed heavy", keyedWalkGrammar(`"xxxxxxxx"`), strings.Repeat("a", 64) + ";" + strings.Repeat("xxxxxxxx", 80)},
	{"keyed rebinding 50/64", rebindingWalkGrammar, strings.Repeat("a", 64) + ";" + strings.Repeat("xy", 50)},
	{"keyed rebinding 400/64", rebindingWalkGrammar, strings.Repeat("a", 64) + ";" + strings.Repeat("xy", 400)},
	{"keyed nested 1000", nestedWalkGrammar("*"), nestedWalkText(1000)},
	{"keyed nested plus 1000", nestedWalkGrammar("+"), nestedWalkText(1000)},
	{"keyed nested cold 100", nestedColdWalkGrammar("*"), nestedColdWalkText(100)},
	{"keyed nested cold plus 100", nestedColdWalkGrammar("+"), nestedColdWalkText(100)},
	{"keyed empty 200", emptyWalkGrammar, strings.Repeat("y", 200)},
}

// nestedWalkGrammar is the grammar of the cases keyed nested, whose outer repetition is rep. The first
// walk of a segment, by the value-free f, fails in its first iteration and leaves the inner site a record
// without values; the second, with values, replaces it; the third is by f again. The variable w keeps the
// memo from answering the calls of c.
func nestedWalkGrammar(rep string) string {
	return `var v string
var w string
rule main = s* $$
rule s = { v := "" } { w := "1" } f "1" / { v := "b" } { w := "2" } g "2" / { v := "b" } { w := "3" } f "3" / [ab]* ";"
rule f = c => 1
rule g = c
rule c = { w != "" } (("ab")* { v != "" })` + rep
}

// nestedWalkText is a text of nestedWalkGrammar: a segment that turns the sites hot, then n short ones.
func nestedWalkText(n int) string { return strings.Repeat("ab", 32) + ";" + strings.Repeat("ab;", n) }

// nestedColdWalkGrammar is the grammar of the cases keyed nested cold, whose outer repetition is rep. The
// walks of the first segment, which "#" begins, fail in their first iteration, so that only the inner
// sites turn hot; those of the others are too short to turn the outer one hot.
func nestedColdWalkGrammar(rep string) string {
	return `var v string
var w string
rule main = s* $$
rule s = "#" { v := "" } ({ w := "1" } c "!" / { w := "2" } c "!" / [abcd]* ";") / !"#" { v := "bbbbbbbbbbbbbbb" } ({ w := "1" } c "!" / { w := "2" } c "!" / { w := "3" } c "!" / { w := "4" } c "!" / { w := "5" } c "!" / { w := "6" } c "!" / [abcd]* ";")
rule c = { w != "" } (("ab")* ("cd")* { v != "" })` + rep
}

// nestedColdWalkText is a text of nestedColdWalkGrammar with n segments after the first.
func nestedColdWalkText(n int) string {
	return "#" + strings.Repeat("ab", 32) + strings.Repeat("cd", 32) + ";" + strings.Repeat(strings.Repeat("abcd", 15)+";", n)
}

// emptyWalkGrammar is the grammar of the case keyed empty.
const emptyWalkGrammar = `var v string
var w string
rule main = { v := "b" } s* $$
rule s = { w := "1" } c "!" / { w := "2" } c "?" / "y"
rule c = { w != "" } ({ v != "" } "x"?)*`

// rebindingWalkGrammar is the grammar of the cases keyed rebinding: the run site in c is keyed by v,
// which its element binds, and c is called twice at each start with w bound to different values, which
// c reads outside the site, so that the memo does not answer the second call.
const rebindingWalkGrammar = "var v string\nvar w string\nvar k string\n" +
	"rule main = h:head { k := text($h) } \";\" s* $$\nrule head = [a-z]* #atomic\n" +
	"rule s = { w := \"1\" } c \"!\" / { w := \"2\" } c \"?\" / [xy][xy]\n" +
	"rule c = { w != \"\" } { v := k } ({ v != \"\" } [xy] { v := \"\" } / { v == \"\" } [xy][xy])*"

// TakeUnitsCase is a grammar, whose start rule main has a #stream repetition, and a text in whose parses
// from scratch walks take records, so that the units of the takes count in every kind of parse.
type TakeUnitsCase struct {
	Name, Grammar, Text string
}

// TakeUnitsCases are the cases of TakeUnitsCase:
//   - nested takes walks two sites without a key from every position: each iteration of the repetition
//     around them, which is no site as it has a maximum, advances only by takes, one unit each;
//   - keyed takes walks a site whose key has 3 units from every position, so that the takes near its end
//     count the iterations left and the others the key;
//   - skip takes walks the skip of a recovery from every position.
var TakeUnitsCases = []TakeUnitsCase{
	{"nested takes", `@start
rule main = item* #stream $$
rule item = (-r "!" / [abcd])* ";"
rule r = (("ab")* ("cd")*)#repeat(0,1000000000)`,
		strings.Repeat(strings.Repeat("ab", 40)+strings.Repeat("cd", 40)+strings.Repeat("abcd", 40)+";", 2)},
	{"keyed takes", `var v string
@start
rule main = item* #stream $$
rule item = { v := "bb" } (-r "!" / [ab])* ";"
rule r = ({ v != "" } "ab")*`,
		strings.Repeat(strings.Repeat("ab", 100)+";", 2)},
	{"skip takes", `@start
rule main = item* #stream $$
rule item = (-y "!" / [ac])* ";"
rule y = ("b" #recover(skip=([a] X)*)) "c"
rule X = ""`,
		strings.Repeat(strings.Repeat("a", 100)+"c;", 2)},
}

// ResumeTakeCase is a Document whose walks resume a recorded run and then take a record, or take one
// that a walk made of evaluated iterations and a resumed run. Units are the units of its parses after
// the edits, and NoTake the numbers of the edits, from 1, after which no walk takes a record.
type ResumeTakeCase struct {
	Name, Grammar, Text string
	Edits               []DocumentEdit
	Units               []uint64
	NoTake              []int
}

// resumeTakeGrammar walks the site of c from the fourth iteration and then from the first. The variable w
// keeps the memo from answering the second call of c.
const resumeTakeGrammar = `var w string
@start
rule main = s* $$
rule s = { w := "1" } "ababab" c "!" / { w := "2" } c "?" / [ab?]
rule c = { w != "" } ("ab" X)*
rule X = ""`

// resumeEmptyGrammar walks the site of c from the first iteration and then from the end of that walk, where
// its last iteration matched the empty string.
const resumeEmptyGrammar = `var w string
@start
rule main = s* $$
rule s = { w := "1" } c "!" / ("ab" X)* { w := "2" } c "?" / [ab?]
rule c = { w != "" } E*
rule E = "ab"?
rule X = ""`

// ResumeTakeCases returns the cases of ResumeTakeCase over n iterations "ab". Resuming a run counts
// nothing, so the units of the parses after the edits are the same for every n:
//   - after the edit of the end, the walk from the fourth iteration resumes the iterations before the
//     edit and evaluates the rest, and the walk from the first resumes them too and takes the record of the
//     edited place;
//   - after the edit at the front, the walk from the fourth iteration resumes the iterations before
//     the edit, evaluates two and resumes the rest, and the one from the first takes a record of those
//     evaluated iterations and that resumed run, for the one unit that a record of evaluated ones counts;
//   - empty last ends with an iteration that matched the empty string, where the second walk starts.
//     After the first two edits, which leave the text that this iteration examined, the first walk
//     resumes it as part of a run, which leaves no record of its position, so the second walk evaluates
//     it; the third edit changes that text, so the first walk evaluates the iteration and the second
//     takes its record, for nothing.
func ResumeTakeCases(n int) []ResumeTakeCase {
	text := strings.Repeat("ab", n) + "?"
	return []ResumeTakeCase{
		{"edit of the end", resumeTakeGrammar, text, []DocumentEdit{{2*n - 2, 2*n - 2, "ab"}}, []uint64{20}, nil},
		{"edit at the front", resumeTakeGrammar, text, []DocumentEdit{{10, 10, "ab"}}, []uint64{20}, nil},
		{"empty last", resumeEmptyGrammar, text, []DocumentEdit{{10, 10, "ab"}, {2*n + 2, 2*n + 2, "ab"}, {2*n + 4, 2*n + 5, "??"}}, []uint64{16, 16, 20}, []int{1, 2}},
	}
}

func init() {
	for _, c := range ResumeTakeCases(40) {
		SiteRecordCases = append(SiteRecordCases, SiteRecordCase{"resume then take, " + c.Name, c.Grammar, c.Text, c.Edits, SiteRecordTakes{Walk: true, Run: true}})
	}
}
