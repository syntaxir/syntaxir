package diagnostic

import (
	"slices"

	"syntaxir.dev/sxir/pkg/runtime/value"
)

// Repeats reports whether e, a later error of a parse with recovery, reports the mistake of first,
// the first error of the same parse, again: at the same position, expecting something, and nothing
// that first does not. The first error is that of the strict pass, and a recovery pass can report
// its mistake a second time with fewer expectations. A tool that lists mistakes shows first for both.
func Repeats(first, e *value.SyntaxError) bool {
	return e.Pos == first.Pos && len(e.Expected)+len(e.Messages) > 0 &&
		among(e.Expected, first.Expected) && among(e.Messages, first.Messages)
}

// Mistakes returns list without the errors that repeat its first one.
func Mistakes(list value.SyntaxErrors) value.SyntaxErrors {
	if len(list) == 0 {
		return list
	}
	out := value.SyntaxErrors{list[0]}
	for _, e := range list[1:] {
		if !Repeats(list[0], e) {
			out = append(out, e)
		}
	}
	return out
}

func among(a, b []string) bool {
	return !slices.ContainsFunc(a, func(x string) bool { return !slices.Contains(b, x) })
}
