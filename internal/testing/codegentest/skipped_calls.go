package codegentest

// SkippedCall is a call that a failure stored for skipped calls answers: the first two alternatives of a
// choice call Rule, directly or as their first step, the guard of each skips it, and an alternative that
// has no guard calls Rule at the same position Pos. Examined is the exact examined end of that call
// (spec/runtime/observability.md, Examined; spec/runtime/documents.md, Slots), stated by hand.
type SkippedCall struct {
	Name, Src, Input string
	Bytes            bool
	Rule             string
	Pos, Examined    int
}

// skippedGrammar is a grammar whose choice after "x" skips two calls of r and then calls r,
// which calls itself, so that it is memoized. Its start rule can be streamed.
func skippedGrammar(rules string) string {
	return "rule main = item* #stream\nrule item = \"x\" (r \"!\" / r \"?\" / \"-\"? r \";\")\n" + rules
}

// SkippedCalls are the cases for each kind of first terminal and each way that its first character can
// fail. The input ends before the character or holds one that differs, in its first byte or in a later
// one, is truncated or invalid.
func SkippedCalls() []SkippedCall {
	literal := func(l string) string { return skippedGrammar("rule r = " + l + " (\"(\" r \")\" / [0-9]+)") }
	class := skippedGrammar("rule r = [0-9é] (\"(\" r \")\" / [0-9]+)")
	nested := skippedGrammar("rule r = s \"1\"\nrule s = q \"2\"\nrule q = \"é\" (\"(\" r \")\" / [0-9]+)")
	inner := "rule main = item* #stream\nrule item = \"x\" (r \"!\" / r \"?\" / \"-\"? q \";\")\nrule r = s \"1\"\nrule s = q \"2\"\nrule q = \"é\" (\"(\" r \")\" / [0-9]+)"
	look := "rule main = item* #stream\nrule item = \"x\" !(r \"!\" / r \"?\") !(\"-\"? r \";\") [a-z]\nrule r = \"0\" (\"(\" r \")\" / [0-9]+)"
	far := "rule main = item* #stream\nrule item = \"x\" !(\"qrs\" \"t\") (r \"!\" / r \"?\" / \"-\"? r \";\")\nrule r = \"0\" (\"(\" r \")\" / [0-9]+)"
	return []SkippedCall{
		{"literal at the end", literal(`"0"`), "x", false, "r", 1, 2},
		{"literal at the end in bytes", literal(`"0"`), "x", true, "r", 1, 2},
		{"literal, another character", literal(`"0"`), "xq", false, "r", 1, 2},
		{"literal, a multibyte character", literal(`"0"`), "x≤", false, "r", 1, 2},
		{"literal, a multibyte character in bytes", literal(`"0"`), "x≤", true, "r", 1, 2},
		{"class at the end", class, "x", false, "r", 1, 2},
		{"class at the end in bytes", class, "x", true, "r", 1, 2},
		{"class, another character", class, "xq", true, "r", 1, 2},
		{"class, a multibyte character", class, "x≤", false, "r", 1, 2},
		// A class decodes the character.
		{"class, a multibyte character in bytes", class, "x≤", true, "r", 1, 4},
		{"class, a character of four bytes in bytes", class, "x😀", true, "r", 1, 5},
		{"class, an invalid byte in bytes", class, "x\xff", true, "r", 1, 2},
		// The first byte that rules a sequence out, or the end of the input, is examined to decode it.
		{"class, a truncated character in bytes", class, "x\xe2\x82A", true, "r", 1, 4},
		{"class, a character cut by the end in bytes", class, "x\xe2\x82", true, "r", 1, 4},
		// A literal compares bytes up to the first that differs: é is C3 A9, ì C3 AC, ¬ C2 AC.
		{"multibyte literal, first byte", literal(`"é"`), "x¬", true, "r", 1, 2},
		{"multibyte literal, second byte", literal(`"é"`), "xì", true, "r", 1, 3},
		{"multibyte literal in code points", literal(`"é"`), "xì", false, "r", 1, 2},
		{"multibyte literal cut by the end", literal(`"é"`), "x\xc3", true, "r", 1, 3},
		{"multibyte literal at the end", literal(`"é"`), "x", true, "r", 1, 2},
		// ≤ is E2 89 A4, ≥ E2 89 A5.
		{"literal of three bytes, last byte", literal(`"≤"`), "x≥", true, "r", 1, 4},
		{"literal of three bytes, second byte", literal(`"≤"`), "x\xe2\x82A", true, "r", 1, 3},
		{"literal of four bytes, last byte", literal(`"😀"`), "x😁", true, "r", 1, 5},
		// Only decoding tells U+FFFD from an invalid byte.
		{"replacement literal", literal(`"�"`), "x≤", true, "r", 1, 4},
		{"replacement literal at the end", literal(`"�"`), "x", true, "r", 1, 2},
		{"case-insensitive literal", literal(`"ab"i`), "x≤", true, "r", 1, 2},
		{"case-insensitive literal at the end", literal(`"ab"i`), "x", false, "r", 1, 2},
		{"case-insensitive multibyte literal", literal(`"éa"i`), "xì", true, "r", 1, 3},
		{"nested calls, the outermost", nested, "xì", true, "r", 1, 3},
		{"nested calls, the innermost", inner, "xì", true, "q", 1, 3},
		{"nested calls, the innermost at the end", inner, "x", false, "q", 1, 2},
		{"inside lookaheads", look, "xa", false, "r", 1, 2},
		{"inside lookaheads in bytes", look, "x≤", true, "r", 1, 2},
		// The enclosing call has examined more than the skipped calls do.
		{"after a longer lookahead", far, "xqrs", false, "r", 1, 2},
		{"after a longer lookahead in bytes", far, "xqrs", true, "r", 1, 2},
	}
}

// SkippedCallShapes are the grammars of SkippedCalls, each with the inputs of its cases, and a
// grammar without a stream whose rule calls itself.
func SkippedCallShapes() []Case {
	shapes := []Case{{Name: "call answered by the failure of a skipped call",
		Src:    "rule main = \"x\" (based \"a\" / based \"b\" / \"-\"? based \"c\")\nrule based = \"0\" (\"(\" based \")\" / [0-9]+)",
		Inputs: []string{"x", "xq", "x1", "x0", "x01b", "x-0(01)c"}}}
	at := map[string]int{}
	for _, c := range SkippedCalls() {
		i, ok := at[c.Src]
		if !ok {
			i = len(shapes)
			at[c.Src] = i
			shapes = append(shapes, Case{Name: "skipped calls: " + c.Name, Src: c.Src})
		}
		dup := false
		for _, in := range shapes[i].Inputs {
			dup = dup || in == c.Input
		}
		if !dup {
			shapes[i].Inputs = append(shapes[i].Inputs, c.Input)
		}
	}
	return shapes
}
