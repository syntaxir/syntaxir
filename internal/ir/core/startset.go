package core

import (
	"slices"
	"unicode/utf8"
)

// Start sets and lead bytes (design record 095).
//
// First (Attrs.First) is defined only where the outcome of a node outside its set is a failure,
// which a guard needs. Dispatch over the exits of an option or over nullable alternatives reads
// the start set instead: what can begin a match, and before what the node can succeed without
// consuming input. It is defined for every node, where no refinement is defined by taking the
// node as able to begin with, and to succeed empty before, any character.

// Start is the start set of a node: Set holds the characters that can begin a match that consumes
// input, Null the next characters before which the node can succeed without consuming input, and
// End whether it can succeed without consuming input at the end of the input. Set and Null are
// sorted, disjoint ranges that do not touch.
type Start struct {
	Set, Null []Range
	End       bool
}

var allRunes = []Range{{0, utf8.MaxRune}}

// anyStart is the start of a node with no refinement: any character, and empty before any.
var anyStart = Start{Set: allRunes, Null: allRunes, End: true}

// emptyStart is the start of a node that matches the empty input only.
var emptyStart = Start{Null: allRunes, End: true}

// StartSets computes the start set of every node of the rules of m, as a fixpoint over the rules
// (a call's start is that of its rule's body). Lookaheads refine the null set: a positive
// lookahead requires its body to be able to begin there, a negative lookahead of a literal of one
// character, of a class or of `.` excludes those characters, and the end-of-input anchor allows only
// the end of the input. The lines of an Operators Rule and the bodies of recoveries and #missing have no
// refinement.
func StartSets(m *Module) *Starts {
	s := &Starts{m: m, rules: make([]Start, len(m.Rules)), nodes: map[Node]Start{}}
	for changed := true; changed; {
		changed = false
		clear(s.nodes)
		for _, r := range m.Rules {
			m.Control.Poll()
			if r == nil {
				continue
			}
			st := s.of(r.Body)
			if !sameStart(st, s.rules[r.ID]) {
				s.rules[r.ID] = st
				changed = true
			}
		}
	}
	return s
}

// Starts holds the start sets of a module (StartSets).
type Starts struct {
	m     *Module
	rules []Start
	nodes map[Node]Start
}

// Of returns the start set of the node n. It never writes s: the start set of a node that the
// rules of the module do not reach, such as a copy, is computed into a cache of its own.
func (s *Starts) Of(n Node) Start {
	if st, ok := s.nodes[n]; ok {
		return st
	}
	t := &Starts{m: s.m, rules: s.rules, nodes: map[Node]Start{}}
	return t.of(n)
}

// Rule returns the start set of the body of the rule id.
func (s *Starts) Rule(id int) Start { return s.rules[id] }

func (s *Starts) of(n Node) Start {
	if st, ok := s.nodes[n]; ok {
		return st
	}
	st := s.compute(n)
	s.nodes[n] = st
	return st
}

func (s *Starts) compute(n Node) Start {
	switch n := n.(type) {
	case *Lit:
		if n.Text == "" {
			return emptyStart
		}
		return Start{Set: litRanges(n)}
	case *ClassNode:
		return Start{Set: classRanges(n.Class)}
	case *ClassRun:
		if len(n.Classes) == 0 {
			return emptyStart
		}
		return Start{Set: classRanges(n.Classes[0])}
	case *Any:
		return Start{Set: allRunes}
	case *Scan:
		if n.Max == 0 {
			return emptyStart
		}
		set := allRunes
		if n.Class != nil {
			set = classRanges(n.Class)
		}
		if n.Min == 0 {
			return Start{Set: set, Null: allRunes, End: true}
		}
		return Start{Set: set}
	case *Anchor:
		if n.Kind == EndInput {
			return Start{End: true}
		}
		return emptyStart
	case *Succeed, *Cut, *Pred, *BindNode:
		return emptyStart
	case *FailNode:
		return Start{}
	case *Seq:
		acc := emptyStart
		for _, it := range n.Items {
			x := s.of(it)
			acc = Start{
				Set:  unionRanges(acc.Set, intersectRanges(x.Set, acc.Null)),
				Null: intersectRanges(acc.Null, x.Null),
				End:  acc.End && x.End,
			}
		}
		return acc
	case *Choice:
		var acc Start
		for _, alt := range n.Alts {
			acc = unionStart(acc, s.of(alt.Body))
		}
		return acc
	case *Opt:
		return Start{Set: s.of(n.Body).Set, Null: allRunes, End: true}
	case *Repeat:
		if n.Max == 0 {
			return emptyStart
		}
		x := s.of(n.Body)
		if n.Min == 0 {
			return Start{Set: x.Set, Null: allRunes, End: true}
		}
		return x
	case *Stream:
		return s.of(n.Repeat)
	case *Look:
		x := s.of(n.Body)
		if !n.Neg {
			return Start{Null: unionRanges(x.Set, x.Null), End: x.End}
		}
		if one, ok := oneChar(n.Body); ok {
			return Start{Null: complementRanges(one), End: true}
		}
		return emptyStart
	case *Capture:
		return s.of(n.Body)
	case *Text:
		return s.of(n.Body)
	case *Drop:
		return s.of(n.Body)
	case *Terminal:
		return s.of(n.Body)
	case *Label:
		return s.of(n.Body)
	case *Nest:
		return s.of(n.Body)
	case *Call:
		if n.Rule < 0 || n.Rule >= len(s.rules) {
			return anyStart
		}
		return s.rules[n.Rule]
	}
	return anyStart
}

// oneChar returns the characters of n where n matches exactly one character of a set: a literal of
// one character, a class, or any character (so that `!.`, the end of the input, allows only it).
func oneChar(n Node) ([]Range, bool) {
	switch n := n.(type) {
	case *Lit:
		if _, size := utf8.DecodeRuneInString(n.Text); size > 0 && size == len(n.Text) {
			return litRanges(n), true
		}
	case *ClassNode:
		return classRanges(n.Class), true
	case *Any:
		return allRunes, true
	}
	return nil, false
}

// litRanges returns the first character of the non-empty literal n, both cases where it ignores the
// case of an ASCII letter.
func litRanges(n *Lit) []Range {
	r, _ := utf8.DecodeRuneInString(n.Text)
	if n.Fold && ('A' <= r && r <= 'Z' || 'a' <= r && r <= 'z') {
		lo := r | 0x20
		up := lo - ('a' - 'A')
		return []Range{{up, up}, {lo, lo}}
	}
	return []Range{{r, r}}
}

func unionStart(x, y Start) Start {
	return Start{Set: unionRanges(x.Set, y.Set), Null: unionRanges(x.Null, y.Null), End: x.End || y.End}
}

func sameStart(x, y Start) bool {
	return x.End == y.End && slices.Equal(x.Set, y.Set) && slices.Equal(x.Null, y.Null)
}

// intersectRanges returns the characters in both x and y, normal ranges.
func intersectRanges(x, y []Range) []Range {
	var out []Range
	i, j := 0, 0
	for i < len(x) && j < len(y) {
		lo, hi := max(x[i].Lo, y[j].Lo), min(x[i].Hi, y[j].Hi)
		if lo <= hi {
			out = append(out, Range{lo, hi})
		}
		if x[i].Hi < y[j].Hi {
			i++
		} else {
			j++
		}
	}
	return out
}

// complementRanges returns the characters not in the normal ranges x.
func complementRanges(x []Range) []Range {
	return classRanges(&Class{Ranges: x, Negated: true})
}

// ByteSet is a set of bytes.
type ByteSet [4]uint64

// Add adds the byte b.
func (s *ByteSet) Add(b byte) { s[b>>6] |= 1 << (b & 63) }

// Has reports whether s holds the byte b.
func (s *ByteSet) Has(b byte) bool { return s[b>>6]&(1<<(b&63)) != 0 }

func (s *ByteSet) addRange(lo, hi byte) {
	for b := int(lo); b <= int(hi); b++ {
		s.Add(byte(b))
	}
}

// LeadBytes returns the bytes that can begin the UTF-8 encoding of a character of set: the exact
// bytes, ASCII bytes that decide membership alone, and the maybe bytes, lead bytes of multi-byte
// characters that need the test of the decoded character. A set holding U+FFFD has every byte from
// 0x80 as a maybe byte, since the input decodes an invalid or truncated sequence, whatever its
// first byte, as U+FFFD.
func LeadBytes(set []Range) (exact, maybe ByteSet) {
	for _, r := range set {
		if r.Lo <= 0x7F {
			exact.addRange(byte(r.Lo), byte(min(r.Hi, 0x7F)))
		}
		for _, c := range [...]struct{ lo, hi rune }{{0x80, 0x7FF}, {0x800, 0xFFFF}, {0x10000, utf8.MaxRune}} {
			lo, hi := max(r.Lo, c.lo), min(r.Hi, c.hi)
			if lo <= hi {
				maybe.addRange(leadByte(lo), leadByte(hi))
			}
		}
		if r.Lo <= utf8.RuneError && utf8.RuneError <= r.Hi {
			maybe.addRange(0x80, 0xFF)
		}
	}
	return exact, maybe
}

// leadByte returns the first byte of the UTF-8 encoding of the non-ASCII character r, surrogates
// included (they share the lead byte of their neighbours).
func leadByte(r rune) byte {
	switch {
	case r <= 0x7FF:
		return byte(0xC0 | r>>6)
	case r <= 0xFFFF:
		return byte(0xE0 | r>>12)
	}
	return byte(0xF0 | r>>18)
}
