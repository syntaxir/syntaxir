package codegentest

import (
	"fmt"
	"strings"
)

// DocumentOrderCase is a Document that is parsed, and parsed again after each of its edits, in which the
// calls that remain after an edit come in another order than in a parse from scratch, since entries
// answer calls around them. Each parse counts at most the compute units of a parse of the text from
// scratch, because the units of a set of calls do not depend on their order (see "Bound of a Document
// Parse" in spec/runtime/documents.md).
type DocumentOrderCase struct {
	Name, Src, Initial string
	Edits              []DocumentOrderEdit
}

// DocumentOrderEdit replaces [Start, End) of the text with Text.
type DocumentOrderEdit = struct {
	Start, End int
	Text       string
}

// DocumentOrderCases are the cases of left recursion. In each, k matches a text of 1,000 characters that
// a call evaluates again if no entry answers it. An entry that no parse finds for more than 128 edits is
// dropped, so after the 140 edits of a later text only the entries that answered since are left.
//
// In the growth cases r, which grows M at its position and calls k in the growth, answers from its entry
// until the last edit. Then main calls k first outside every growth, and then M, whose growth calls k
// again. A parse from scratch calls k first in the growth. k calls M only in an alternative that it does
// not reach, so its result is the same in both places and is evaluated once. In the second case, k also
// grows another leader of the cycle: its evaluation reads a growing result, but not one of M.
func DocumentOrderCases() []DocumentOrderCase {
	text := strings.Repeat("b", 1000)
	growth := func(name, k string) DocumentOrderCase {
		c := DocumentOrderCase{Name: name, Src: `@start
rule main = pre "#" (r rest1 / k "%" / M rest2 / r "%") $$
rule pre = (k ";" / k "," / ",")*
rule r = M
rule M = M "+" k / k
` + k + `
rule rest1 = xs "!"
rule rest2 = xs "?"
rule xs = "x"*`, Initial: strings.Repeat(",", 20) + "#" + text + "x!"}
		n := len(c.Initial)
		for i := range 140 {
			c.Edits = append(c.Edits, DocumentOrderEdit{Start: n - 1 + i, End: n - 1 + i, Text: "x"})
		}
		c.Edits = append(c.Edits, DocumentOrderEdit{Start: n + 139, End: n + 140, Text: "?"})
		return c
	}
	return []DocumentOrderCase{
		growth("outside a growth before inside it", fmt.Sprintf("rule k = %q / M \"~\"", text)),
		growth("outside a growth before inside it, another leader in between",
			fmt.Sprintf("rule k = N %q / M \"~\"\nrule N = \"b\" / N \"@\" / M \"~\"", text[1:])),
	}
}
