package input

// Span is a range [Start, End) of the input, in the position unit of the parse that produced
// it; End is exclusive. The typed values of a generated parser embed it to report the input they
// cover.
//
// Start and End are int32: the normative input limit is 2^31−1 position units on every parse
// (LimitInput), so every position fits, and a value that embeds a Span takes 8 bytes for it
// instead of 16. Range returns them as ints for arithmetic and indexing.
type Span struct{ Start, End int32 }

// Range returns the start and the end (exclusive) of the span.
func (s Span) Range() (start, end int) { return int(s.Start), int(s.End) }
