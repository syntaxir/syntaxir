package codegentest

import "strings"

// GrowthCompareWitnesses are grammars and texts whose first Document parse counted more compute units
// than a parse of the text from scratch while a Document compared growing results (m1) or lookahead
// outcomes (m1, m2) in contexts of growths with their examined ranges. Every parse compares them by value
// alone, so the first parse counts at most the units of the parse from scratch. Edits change the texts
// before, inside and after the growths, and back.
//
// In m3 the lookahead of m reads the growing result of l, so its outcome is the same in each step of l and
// its examined range one character longer. A parse takes the kept step of m, and one that compares the
// ranges evaluates it again in each step of l, whether or not the results of a lookahead answer the calls
// outside it.
var GrowthCompareWitnesses = []struct {
	Name, Grammar, Text string
	Edits               []struct {
		Start, End int
		Text       string
	}
}{
	{"m1", "@start\nrule main = R0 !.\nrule R0 = R1 R1 / \"a\"\nrule R1 = R2 / R1 / \"b\"\nrule R2 = &R2 R0 \"c\" / \"a\"", "bac",
		[]struct {
			Start, End int
			Text       string
		}{{0, 0, "a"}, {0, 1, ""}, {2, 3, "b"}, {2, 3, "c"}, {3, 3, "ac"}}},
	{"m2", "@start\nrule main = R0 !.\nrule R0 = !R1 / R1 R0\nrule R1 = &R1 R0 / \"b\"", "bb",
		[]struct {
			Start, End int
			Text       string
		}{{0, 0, "b"}, {1, 2, ""}, {2, 2, "a"}, {2, 3, ""}}},
	{"m3", "@start\nrule main = l !.\nrule l = &m l \"a\" / &m \"t\" \";\"\nrule m = m \"c\" / !(l \"!\") d\nrule d = m \"d\" / \"t\" \";\"",
		"t;" + strings.Repeat("a", 16),
		[]struct {
			Start, End int
			Text       string
		}{{2, 2, "a"}, {0, 1, "a"}, {0, 1, "t"}, {18, 19, "b"}, {18, 19, "a"}, {19, 19, "a"}}},
}

// WithMissingTokens returns grammar, whose rule main is "R0 !.", with a second alternative of main that may
// insert a missing token after "zz". A text without "z" inserts nothing, but a parse of it with a limit of
// missing tokens is one with missing-token insertion, whose lookaheads stay in effect inside the calls of
// a Document: a result computed inside a lookahead answers only calls inside one there.
func WithMissingTokens(grammar string) string {
	return mustReplace(grammar, "rule main = R0 !.\n", "rule main = R0 !. / \"zz\" \";\" #missing !.\n")
}
