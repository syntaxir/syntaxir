package codegentest

// StreamTopEntriesCases returns stream grammars whose start rule is memoized and whose elements
// recover errors, with inputs that recover some: a start rule called from two places, and one that
// its own elements call. The top call of the start rule of a stream takes no entries of recovered
// errors where it stores its result, so the compute units of a stream do not depend on its diagnostic
// options, which decide how many of those entries the stream still holds when the call ends
// (spec/runtime/streaming.md).
func StreamTopEntriesCases() []Case {
	return []Case{
		{Name: "start rule called from two places", Src: `@start
rule main = item+ #stream $$
rule item = "ab" @error(message="record") #recover(skip=[^a]+)
rule other = main "x" / main "y"
`, Inputs: []string{"ab", "abXab", "abX!abY?abZ#abW!ab", "X"}},
		{Name: "recursive start rule", Src: `@start
rule main = stmt* #stream fin
rule stmt = "(" main ")" / ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;!()]* ";")
rule fin = "!" #recover(skip=[^!()]* "!") / ""
`, Inputs: []string{"a=1;b;c=2;", "(a=1;b;)", "a;(b;(c=1;d;)e;)f;", "x;(y;!z!)!"}},
	}
}
