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
