package valueimpl

// PartElem is an element of a Parts tree: a recorded element of a run, whose positions the tree
// summarizes and shifts. X is the type of the expectations of the element.
type PartElem[E any, X comparable] interface {
	// Summarize returns the summary of the one element.
	Summarize() PartSummary[X]
	// SummarizeAll returns the summary of elems, consecutive elements and at least one, whatever the
	// element it is called on: that of Summarize for each, combined in order (PartSummary.Then). A leaf
	// takes it in one call.
	SummarizeAll(elems []E) PartSummary[X]
	// Shifted returns the element with every position moved by delta. It leaves its value as it is.
	Shifted(delta int) E
}

// PartSummary is what a Parts tree knows about a span of consecutive elements without reading
// them. The zero value is the summary of no element.
type PartSummary[X comparable] struct {
	// Count is the number of elements.
	Count int
	// Start is where the first element started, and LastStart where the last did. The starts of
	// consecutive elements of a run increase.
	Start, LastStart int
	// From is the least start of the input that an element examined, and Examined the greatest end
	// of it, exclusive.
	From, Examined int
	// Far is the greatest position at which an element that recorded expectations recorded them,
	// and Exp the union of the expectations of the elements recorded at Far, in the order the
	// elements recorded them. Exp is empty, and Far meaningless, when no element recorded any.
	Far int
	Exp []X
}

// Shifted returns the summary of the same elements with every position moved by delta. It is the
// one function that moves a summary.
func (s PartSummary[X]) Shifted(delta int) PartSummary[X] {
	if delta == 0 || s.Count == 0 {
		return s
	}
	s.Start += delta
	s.LastStart += delta
	s.From += delta
	s.Examined += delta
	if len(s.Exp) > 0 {
		s.Far += delta
	}
	return s
}

// Then returns the summary of the elements of s followed by those of t.
func (s PartSummary[X]) Then(t PartSummary[X]) PartSummary[X] {
	s.add(&t)
	return s
}

// add makes s the summary of its elements followed by those of t. It is the one function that
// combines two summaries, and it is associative: the summary of a span is the same however the span
// is divided into parts. A field of a summary that the span of two parts needs from the two of them,
// such as the distance that record 082 adds, is combined here.
func (s *PartSummary[X]) add(t *PartSummary[X]) {
	switch {
	case s.Count == 0:
		*s = *t
		return
	case t.Count == 0:
		return
	}
	s.Count += t.Count
	s.LastStart = t.LastStart
	s.From, s.Examined = min(s.From, t.From), max(s.Examined, t.Examined)
	s.AddExp(t.Far, t.Exp)
}

// unionExp returns the entries of a followed by those of b that a lacks, in order. Each of them
// holds an entry once. It shares a when b adds none.
func unionExp[X comparable](a, b []X) []X {
	var out []X
	for _, x := range b {
		if containsExp(a, x) {
			continue
		}
		if out == nil {
			out = append(make([]X, 0, len(a)+len(b)), a...)
		}
		out = append(out, x)
	}
	if out == nil {
		return a
	}
	return out
}

// AddExp adds to s the expectations exp that an element recorded at the position far, as the combination with the
// summary of that element does. It serves SummarizeAll.
func (s *PartSummary[X]) AddExp(far int, exp []X) {
	switch {
	case len(exp) == 0 || len(s.Exp) > 0 && far < s.Far:
	case len(s.Exp) == 0 || far > s.Far:
		s.Far, s.Exp = far, exp
	default:
		s.Exp = unionExp(s.Exp, exp)
	}
}

func containsExp[X comparable](s []X, x X) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

// A partTest is the test of a search: it holds for a summary when it holds for some element that the
// summary covers, so a search reads no part that holds no such element. The tests are values, not
// functions, so that the summary a test reads does not escape (a leaf summarizes each element it
// searches).
type partTest uint8

const (
	// examinedPast holds where an element examined input beyond the limit.
	examinedPast partTest = iota
	// startAtLeast holds where an element starts at or after the limit.
	startAtLeast
	// fromBelow holds where an element examined input before the limit.
	fromBelow
)

// holds reports whether the test t holds for the summary s at limit.
func holds[X comparable](t partTest, s *PartSummary[X], limit int) bool {
	switch t {
	case examinedPast:
		return s.Examined > limit
	case startAtLeast:
		return s.LastStart >= limit
	default:
		return s.From < limit
	}
}
