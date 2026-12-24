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

// WalkKeyUnitsCases are FirstParseUnitsCases whose walks count their keys. A parse from scratch walks
// the site cold, counting no key and evaluating the rest of each walk, while a Document keeps records
// from the start and takes the rest from them, so it counts the key of each walk but at most the
// iterations it takes:
//   - keyed m/L takes the rests of m walks of a site whose element is one character, with a key of
//     L bytes, so that the last walks take fewer iterations than the key's units;
//   - keyed heavy takes the rests of a site whose element e is memoized and matches eight
//     characters: the parse from scratch evaluates e once more at each position and from its third
//     walk on takes e from the memo for one unit, so that the rest of a walk counts fewer units there
//     than in the walk that made the record, but never fewer than its iterations.
var WalkKeyUnitsCases = []FirstParseUnitsCase{
	{"keyed 50/1", keyedWalkGrammar(`"x"`), "a;" + strings.Repeat("x", 50)},
	{"keyed 50/64", keyedWalkGrammar(`"x"`), strings.Repeat("a", 64) + ";" + strings.Repeat("x", 50)},
	{"keyed 400/64", keyedWalkGrammar(`"x"`), strings.Repeat("a", 64) + ";" + strings.Repeat("x", 400)},
	{"keyed heavy", keyedWalkGrammar(`"xxxxxxxx"`), strings.Repeat("a", 64) + ";" + strings.Repeat("xxxxxxxx", 80)},
}
