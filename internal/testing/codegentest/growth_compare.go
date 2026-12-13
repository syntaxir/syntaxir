package codegentest

// GrowthCompareWitnesses are grammars and texts whose first Document parse counted more compute units
// than a parse of the text from scratch while a Document compared growing results (m1) or lookahead
// outcomes (m1, m2) in contexts of growths with their examined ranges. Every parse compares them by value
// alone, so the first parse counts at most the units of the parse from scratch. Edits change the texts
// before, inside and after the growths, and back.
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
}
