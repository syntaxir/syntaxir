package codegentest

import (
	"math/rand"
	"strings"
)

// HeldErrorsGrammar is a stream whose skip records hold lists of recovered errors that share one another: a
// lookahead over all elements up to the next "$" leaves a record at each of them, and an error is recovered in an
// element, in nested groups and in no element.
const HeldErrorsGrammar = `@start
rule main = head* (item* #stream) tail* !.
rule head = "%" bad ";"
rule tail = "^" bad ";"
rule item = &(one* "$") one / "$" / one
rule one = grp / bad ";" / .
rule grp = "[" (grp / bad ",")* "]"
rule bad = ("<" [0-9] ">") #recover(skip=[^,;$\]]*)
`

// HeldErrorsStream returns a stream of HeldErrorsGrammar, the same for the same seed, that spans several prunes.
func HeldErrorsStream(seed int64) string {
	rng := rand.New(rand.NewSource(seed))
	var b strings.Builder
	var group func(depth int)
	group = func(depth int) {
		b.WriteString("[")
		for range 1 + rng.Intn(4) {
			if depth < 4 && rng.Intn(2) == 0 {
				group(depth + 1)
			} else {
				b.WriteString([]string{"<1>,", "<x,", "<,"}[rng.Intn(3)])
			}
		}
		b.WriteString("]")
	}
	for b.Len() < 6000 {
		switch rng.Intn(8) {
		case 0, 1, 2:
			group(0)
		case 3, 4:
			b.WriteString("<x;")
		case 5:
			b.WriteString("<1>;")
		case 6:
			b.WriteString("a")
		default:
			if rng.Intn(40) == 0 {
				b.WriteString("$")
			}
		}
	}
	b.WriteString("$")
	return b.String()
}
