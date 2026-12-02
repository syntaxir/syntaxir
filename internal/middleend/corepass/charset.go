package corepass

import (
	"math"
	"slices"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/ir/core"
)

// charset is a set of characters as sorted, disjoint, non-adjacent ranges. The commit-site
// analysis uses it for the first characters of expressions. Input that is not valid UTF-8 is
// tested as the characters it decodes to, so every character a test can see is in [0, maxChar].
type charset []core.Range

const maxChar = math.MaxInt32

var allChars = charset{{Lo: 0, Hi: maxChar}}

func (s charset) union(t charset) charset {
	if len(t) == 0 {
		return s
	}
	if len(s) == 0 {
		return t
	}
	return normalizeRanges(append(slices.Clip(s), t...))
}

// normalizeRanges sorts rs and merges overlapping and adjacent ranges.
func normalizeRanges(rs []core.Range) charset {
	rs = slices.Clone(rs)
	slices.SortFunc(rs, func(a, b core.Range) int { return int(a.Lo) - int(b.Lo) })
	var out charset
	for _, r := range rs {
		if r.Lo > r.Hi {
			continue
		}
		if n := len(out); n > 0 && int64(r.Lo) <= int64(out[n-1].Hi)+1 {
			out[n-1].Hi = max(out[n-1].Hi, r.Hi)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (s charset) intersects(t charset) bool {
	i, j := 0, 0
	for i < len(s) && j < len(t) {
		switch {
		case s[i].Hi < t[j].Lo:
			i++
		case t[j].Hi < s[i].Lo:
			j++
		default:
			return true
		}
	}
	return false
}

// complement returns the characters in [0, maxChar] that are not in s.
func (s charset) complement() charset {
	var out charset
	lo := rune(0)
	for _, r := range s {
		if r.Lo > lo {
			out = append(out, core.Range{Lo: lo, Hi: r.Lo - 1})
		}
		if r.Hi == maxChar {
			return out
		}
		lo = r.Hi + 1
	}
	return append(out, core.Range{Lo: lo, Hi: maxChar})
}

// litChars is the first character of a literal of text, matched without case if fold, or the
// empty set for the empty literal. Only ASCII letters fold.
func litChars(text string, fold bool) charset {
	if text == "" {
		return nil
	}
	r, _ := utf8.DecodeRuneInString(text)
	switch {
	case fold && 'a' <= r && r <= 'z':
		return normalizeRanges([]core.Range{{Lo: r, Hi: r}, {Lo: r - 'a' + 'A', Hi: r - 'a' + 'A'}})
	case fold && 'A' <= r && r <= 'Z':
		return normalizeRanges([]core.Range{{Lo: r, Hi: r}, {Lo: r - 'A' + 'a', Hi: r - 'A' + 'a'}})
	}
	return charset{{Lo: r, Hi: r}}
}

// classChars is the characters of a class.
func classChars(c *core.Class) charset {
	s := normalizeRanges(c.Ranges)
	if c.Negated {
		return s.complement()
	}
	return s
}
