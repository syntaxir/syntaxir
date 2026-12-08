package codegentest

import (
	"math/rand/v2"
	"strings"
)

// utf8Fragments are pieces of invalid UTF-8 (a stray lead or continuation byte, a truncated
// sequence, an overlong encoding, a surrogate, a code point past U+10FFFF), and U+FFFD itself,
// which a parse in code points must count as the invalid bytes are counted.
var utf8Fragments = []string{"\xff", "\x80", "\xe6\x97", "\xc0\xaf", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xf0\x9d", "\xef\xbf\xbd"}

// utf8Wide are characters of two, three and four bytes.
var utf8Wide = []string{"é", "日", "𝄞"}

// UTF8FragmentInputs returns inputs that mix the fragments of invalid UTF-8 with characters of
// every width: each fragment, and each character, placed so that it ends at, crosses or starts at
// the edge of a 64-byte block (the blocks of the position index and the words of the ASCII scans),
// and token sequences drawn with a fixed seed.
func UTF8FragmentInputs() []string {
	var ins []string
	pieces := append(append([]string{}, utf8Fragments...), utf8Wide...)
	for i, f := range pieces {
		c := utf8Wide[i%len(utf8Wide)]
		for _, edge := range []int{64, 128} {
			for k := 0; k <= len(f); k++ {
				ins = append(ins, strings.Repeat("a", edge-k)+f+c+"ok,"+c+f+"é")
			}
		}
	}
	tokens := append([]string{"a", "z", ",", ";", "ok", "OK", "straße", "STRASSE", "本", "日本", " "}, pieces...)
	r := rand.New(rand.NewPCG(1, 2))
	for range 24 {
		var b strings.Builder
		for b.Len() < 200 {
			b.WriteString(tokens[r.IntN(len(tokens))])
		}
		ins = append(ins, b.String())
	}
	return ins
}

// UTF8FragmentCases returns grammars whose non-ASCII and case-folded tokens, classes, lookaheads
// and inserted tokens read the inputs of UTF8FragmentInputs, with values that report positions and
// lengths, which differ in the two units.
func UTF8FragmentCases() []Case {
	in := UTF8FragmentInputs()
	return []Case{
		{"non-ASCII and folded tokens", `@start
rule main = items:item* $$ => $items
rule item = t:("é" / "日本" / "𝄞" / "straße"i / "ok"i / [^,;]) ("," / ";")? => (text($t), $t.Start, len($t))
`, in},
		{"non-ASCII classes", `@start
rule main = runs:run* $$ => $runs
rule run = word / other
rule word = w:[a-zé日-本𝄞]+ => (text($w), $w.Start, $w.End)
rule other = o:[^a-zé日-本𝄞]+ => (text($o), $o.Start, len($o))
`, in},
		{"lookahead over non-ASCII", `@start
rule main = xs:x* $$ => $xs
rule x = wide / nihon / any
rule wide = !"日" &[é𝄞] c:. => (text($c), $c.Start)
rule nihon = &"日本" "日" => ("N", 0)
rule any = c:. => (text($c), $c.End)
`, in},
		{"inserted tokens after non-ASCII", `@start
rule main = xs:pair* $$ => $xs
rule pair = keyed / stray
rule keyed = k:[é日𝄞a-z]+ e:(";" #missing) => (text($k), $e.Start, $e.End)
rule stray = c:. => ("", $c.Start, 0)
`, in},
	}
}
