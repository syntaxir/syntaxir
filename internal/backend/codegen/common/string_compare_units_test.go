package common_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// stringCompareGrammar compares strings in predicates and in the value of the start rule, under
// every relation, on operands that share their bytes in Go and on equal operands that do not:
//
//   - same compares the variable v with itself, and lit compares it with the literal it was set
//     from, which the Go linker gives the same bytes;
//   - span compares the text of a capture with itself, which Go takes as the same slice of the input;
//   - built compares the text of a capture with v, equal bytes in other memory;
//   - order compares texts of other lengths, and multi texts of multi-byte characters.
const stringCompareGrammar = `type R = { N int; Last string; Eq bool }
var v string
var last string
rule main R = {v := "word"} xs:(item " "?)* $$ => R{N: len($xs), Last: last, Eq: last == v}
rule item = same / lit / span / built / order / multi
rule same = "S" w:word {v == v} {last := text($w)}
rule lit = "L" w:word {v == "word" && "word" <= v} {last := text($w)}
rule span = "P" w:word {text($w) == text($w) && !(text($w) != text($w))} {last := text($w)}
rule built = "B" w:word {text($w) == v || text($w) > v} {last := text($w)}
rule order = "O" w:word {text($w) < "m" || text($w) >= "zz"} {last := text($w)}
rule multi = "M" w:[^ ]+ #atomic {text($w) != "é" && text($w) >= "é"} {last := text($w)}
rule word = [a-z]+ #atomic`

var stringCompareInputs = []string{
	"Sword", "Sab", "Lword", "Lwordy", "Pab", "Pwordwordword", "Bword", "Bwore", "Bwor", "Bzz",
	"Oab", "Ozzz", "Om", "Mé", "Méé", "Mz", "Mée", "Sword Lword Pword Bword Oa Méé", "Bwo Sword", "",
}

// TestStringComparisonUnitsAgree checks that a comparison of strings counts the same compute units in
// the engine, generated Go and generated TypeScript, node and typed parses alike: the length in bytes
// of the shorter operand (spec/runtime/parsing.md, Cost), whether or not the operands share memory.
// Go shares the bytes of equal literals and of slices of the input, the engine's values share them
// differently, and TypeScript strings have no identity at all, so a count that depended on sharing
// would differ between the targets on the inputs of same, lit and span.
func TestStringComparisonUnitsAgree(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	codegentest.NeedsBudgetControls(t)
	actionUnitsAgree(t, "strcmp", stringCompareGrammar, stringCompareInputs)
}
