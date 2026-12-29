package codegentest

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// DocumentOrderCase is a Document that is parsed, and parsed again after each of its edits, in
// which the calls that remain after an edit come in another order than in a parse from scratch,
// since entries answer calls around them. Each parse counts at most the compute units of a parse of
// the text from scratch, because the units of a set of calls do not depend on their order (see
// "Bound of a Document Parse" in spec/runtime/documents.md).
type DocumentOrderCase struct {
	Name, Src, Initial string
	Edits              []DocumentOrderEdit
}

// DocumentOrderEdit replaces [Start, End) of the text with Text.
type DocumentOrderEdit = struct {
	Start, End int
	Text       string
}

// DocumentOrderCases are the cases of left recursion. In each, k matches a text of 1,000 characters
// that a call evaluates again if no entry answers it. An entry that no parse finds for more than
// 128 edits is dropped, so after the 140 edits of a later text only the entries that answered since
// are left.
//
// In the growth cases r, which grows M at its position and calls k in the growth, answers from its
// entry until the last edit. Then main calls k first outside every growth, and then M, whose growth
// calls k again. A parse from scratch calls k first in the growth. k calls M only in an alternative
// that it does not reach, so its result is the same in both places and is evaluated once. In the
// second case, k also grows another leader of the cycle: its evaluation reads a growing result, but
// not one of M.
//
// In the nesting cases the leaders g and h of the cycle of o reach each other through x, so g grows
// in h and h in g, at one position, inside a growth of o and outside it. A text after "A" calls o,
// and one after "B" also g and h. After 70 of the edits of the tail the text changes to "A", whose
// parse finds the entry of o but not those of g and h. After 70 more it returns to "B": o answers
// again, and the entries of g and h have expired. The results that g and h keep in the growth of o
// are then not made again, and the calls of g and h evaluate x, with its 1,000 characters, in each
// nesting. A parse from scratch must not count less because a result kept while h grew in g answers
// while g grows in h. Without the "." the edits of the first character lie next to the entries of o,
// g and h and apply to them at once, so none of them expires.
//
// In the last case the lookahead calls k outside every growth, in a growth of n and in one of l inside n,
// after the entry of r answered. k calls no leader, so its first entry answers the other calls.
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
	const orders = `@start
rule main = s "z"* $$
rule s = "A" %[1]s (o "!" / %[2]q ";") / "B" %[1]s (o "!" / g "!" / h "!" / %[2]q ";")
rule o = g "1" / h "2"
rule g = x "3"
rule h = x "4"
rule x = g "5" / h "6" / %[2]q / o "7"`
	const lookahead = `@start
rule main = s "z"* $$
rule s = "A" %[1]s r ";" / "B" %[1]s (r "!" / &(k "!" / n "!" / l "!" / .) k ";")
rule r = l
rule l = l "+" / n "+" / k
rule n = n "-" / k
rule k = %[2]q / l "*" / n "*"`
	nesting := func(name, src, dot string) DocumentOrderCase {
		text := strings.Repeat("m", 999) + "_"
		c := DocumentOrderCase{Name: name, Src: fmt.Sprintf(src, dot, text), Initial: "B" + strings.Trim(dot, `"`) + text + ";"}
		n := len(c.Initial)
		for i := range 140 {
			if i == 70 {
				c.Edits = append(c.Edits, DocumentOrderEdit{Start: 0, End: 1, Text: "A"})
			}
			c.Edits = append(c.Edits, DocumentOrderEdit{Start: n + i, End: n + i, Text: "z"})
		}
		c.Edits = append(c.Edits, DocumentOrderEdit{Start: 0, End: 1, Text: "B"})
		return c
	}
	return []DocumentOrderCase{
		growth("outside a growth before inside it", fmt.Sprintf("rule k = %q / M \"~\"", text)),
		growth("outside a growth before inside it, another leader in between",
			fmt.Sprintf("rule k = N %q / M \"~\"\nrule N = \"b\" / N \"@\" / M \"~\"", text[1:])),
		nesting("two leaders in either order", orders, `"."`),
		nesting("two leaders in either order, next to the edit", orders, ""),
		nesting("a lookahead outside and inside two growths", lookahead, `"."`),
	}
}

// RandomDocumentOrderCase returns a case whose text starts with a character that selects which
// rules of a random left-recursion cycle a rule calls at the next position, and in which order. The
// edits change that character, some of them after enough edits of the tail for the entries that no
// parse finds to expire. So entries answer different parts of what a parse from scratch evaluates
// there. The rules of the cycle share a text of 40 characters, whose evaluation outweighs the calls
// around it.
func RandomDocumentOrderCase(seed uint64) DocumentOrderCase {
	r := rand.New(rand.NewPCG(seed, 107))
	text := strings.Repeat("m", 39) + "_"
	n := 2 + r.IntN(4)
	call := func() string { return fmt.Sprintf("R%d", r.IntN(n)) }
	var b strings.Builder
	b.WriteString("@start\nrule main = s \"z\"* $$\nrule s = ")
	const heads = "ABC"
	for i, h := range heads {
		if i > 0 {
			b.WriteString(" / ")
		}
		fmt.Fprintf(&b, "%q \".\" (", string(h))
		for range r.IntN(4) {
			fmt.Fprintf(&b, "%s %q / ", call(), string("!;?"[r.IntN(3)]))
		}
		fmt.Fprintf(&b, "[m_1-9]+ \";\")")
	}
	for i := range n {
		var alts []string
		for range 1 + r.IntN(4) {
			switch r.IntN(6) {
			case 0:
				alts = append(alts, fmt.Sprintf("%q", text))
			case 1:
				alts = append(alts, call())
			default:
				alts = append(alts, fmt.Sprintf("%s %q", call(), string("123456789"[r.IntN(9)])))
			}
		}
		if r.IntN(3) == 0 {
			alts = append(alts, fmt.Sprintf("%q", text))
		}
		fmt.Fprintf(&b, "\nrule R%d = %s", i, strings.Join(alts, " / "))
	}
	tail := ""
	for range r.IntN(3) {
		tail += string("123456789"[r.IntN(9)])
	}
	c := DocumentOrderCase{Name: fmt.Sprintf("seed %d", seed), Src: b.String(), Initial: string(heads[r.IntN(3)]) + "." + text + tail + ";"}
	end := len(c.Initial)
	for range 4 {
		if r.IntN(2) == 0 {
			for range 140 {
				c.Edits = append(c.Edits, DocumentOrderEdit{Start: end, End: end, Text: "z"})
			}
		}
		c.Edits = append(c.Edits, DocumentOrderEdit{Start: 0, End: 1, Text: string(heads[r.IntN(3)])})
	}
	return c
}
