package core

import (
	"fmt"
	"slices"
	"strings"
)

// TriviaGuard is the guard of an alternative through leading trivia: the way to the first terminal
// of the alternative passes the calls Calls, the last of which calls a scan rule, whose body is a
// repetition of the class Scan and nothing else, and the item after that call is a terminal whose
// first characters are Terms. Where the scan stops and no term can begin there, the evaluation of
// the alternative is a fixed sequence of events: it enters the calls, the scan walks the run, as the
// walks of its scan site Site go if it is one (taking or making a record), and records Scan's
// expectation where it stops, and the terminal fails there, recording the expectation of each term
// in order. A target may skip the alternative, making those events (Alt.Trivia).
type TriviaGuard struct {
	// Calls are the rules called on the way, outermost first; the last is the scan rule.
	Calls []int
	// Scan is the class of the scan rule's repetition.
	Scan *Class
	// Site, if not 0, is the scan site the scan rule's repetition is (Scan.Site), whose walk the skip
	// makes as the evaluation would: with the records and the state of the site.
	Site int
	// Terms are the first characters of the terminal: one for a literal or a class, one for each
	// alternative of a choice of them, in order. Each Depth is the number of calls of recursive
	// rules on the way, which the skip must leave within the nesting limit.
	Terms []First
}

// Depth returns the number of calls of recursive rules on the way of g.
func (g *TriviaGuard) Depth() int { return g.Terms[0].Depth }

// TriviaGuardOf returns the guard through leading trivia of an alternative whose body is n, or nil if
// n has none. The way follows what GuardCalls follows (the first item of a sequence, a capture, a
// text, a discard, a terminal region, the call of a rule) to a sequence whose first item is the
// call of a scan rule and whose second item is the terminal, possibly inside a capture, a text, a
// discard or a terminal region: a literal that is not empty, a class, or a choice of those. Every
// rule called on the way is called at level 0, is no leader and no Operators Rule, is memoized only
// by Documents if at all, and reads no variables. A scan rule's body is a Scan with no minimum and
// no maximum, and its evaluation is that walk and nothing else (finishesUnseen), so it is no threshold
// rule, whose long evaluation leaves an entry. The scan rule is the
// only rule on the way that the skipped evaluation completes: every other one fails with the
// terminal, before it finishes, so what it would make of its match does not matter.
//
// The guard rules the alternative out where the next character could also, so an alternative that
// has a first terminal (Alt.Guard) has no guard through trivia.
func TriviaGuardOf(m *Module, n Node) *TriviaGuard {
	var calls []int
	depth := 0
	for steps := 0; steps <= len(m.Rules); {
		switch x := n.(type) {
		case *Seq:
			if len(x.Items) == 0 {
				return nil
			}
			if c, ok := x.Items[0].(*Call); ok && len(x.Items) > 1 {
				if scan := scanRule(m, c); scan != nil {
					terms := termsOf(unwrapped(x.Items[1]))
					if terms == nil {
						return nil
					}
					for i := range terms {
						terms[i].Depth = depth
					}
					return &TriviaGuard{Calls: append(calls, c.Rule), Scan: scan.Class, Site: scan.Site, Terms: terms}
				}
			}
			n = x.Items[0]
		case *Capture:
			n = x.Body
		case *Text:
			n = x.Body
		case *Drop:
			n = x.Body
		case *Terminal:
			n = x.Body
		case *Call:
			r := wayRule(m, x)
			if r == nil {
				return nil
			}
			calls = append(calls, x.Rule)
			if r.Policy.Rec {
				depth++
			}
			n = r.Body
			steps++
		default:
			return nil
		}
	}
	// A way that calls more rules than the module has goes round a cycle.
	return nil
}

// wayRule returns the rule that the call c on the way of a guard through trivia calls, or nil if the
// way may not pass it.
func wayRule(m *Module, c *Call) *Rule {
	if c.Level != 0 || c.Rule >= len(m.Rules) {
		return nil
	}
	r := m.Rules[c.Rule]
	if r == nil || r.Policy.Leader || r.Policy.Memo && !r.Policy.Transient || len(r.Policy.Vars) > 0 {
		return nil
	}
	if _, ops := r.Body.(*OperatorsRule); ops {
		return nil
	}
	return r
}

// finishesUnseen reports whether an evaluation of the rule r that completes does nothing after its
// body: r makes no value (FinishNone), as a value-free twin. A rule that makes one, by an action
// above all, does work after its body that a parse can observe: it counts compute units, can end the
// parse with an error, and makes a node. A skip that passes over r would leave that work out.
func finishesUnseen(r *Rule) bool { return r.Finish.Kind == FinishNone }

// scanRule returns the repetition that the rule c calls is, if it is a scan rule that the way may
// pass, or nil. A threshold rule is none: a scan rule with an action is one, and so is its value-free
// twin, which has no action. A long evaluation of it stores a threshold entry, which later calls take and
// which the skip would leave out.
func scanRule(m *Module, c *Call) *Scan {
	r := wayRule(m, c)
	if r == nil || !finishesUnseen(r) || r.Policy.Threshold {
		return nil
	}
	s, ok := r.Body.(*Scan)
	if !ok || s.Class == nil || s.Min != 0 || s.Max >= 0 {
		return nil
	}
	return s
}

// unwrapped returns n without the captures, texts, discards and terminal regions around it.
func unwrapped(n Node) Node {
	for {
		switch x := n.(type) {
		case *Capture:
			n = x.Body
		case *Text:
			n = x.Body
		case *Drop:
			n = x.Body
		case *Terminal:
			n = x.Body
		default:
			return n
		}
	}
}

// termsOf returns the first characters of the terminal n of a guard through trivia (TriviaGuard.Terms),
// or nil if n is not one.
func termsOf(n Node) []First {
	if c, ok := n.(*Choice); ok {
		var terms []First
		for _, a := range c.Alts {
			f := termOf(unwrapped(a.Body))
			if f == nil {
				return nil
			}
			terms = append(terms, *f)
		}
		return terms
	}
	if f := termOf(n); f != nil {
		return []First{*f}
	}
	return nil
}

// termOf returns the first character of a literal that is not empty or a class, or nil for any other
// node. It is the node's First (Analyze).
func termOf(n Node) *First {
	switch x := n.(type) {
	case *Lit:
		if x.Text == "" || x.Attrs().First == nil {
			return nil
		}
	case *ClassNode:
		if x.Attrs().First == nil {
			return nil
		}
	default:
		return nil
	}
	f := *n.Attrs().First
	return &f
}

// Equal reports whether g and h are the same guard.
func (g *TriviaGuard) Equal(h *TriviaGuard) bool {
	if g == nil || h == nil {
		return g == h
	}
	return slices.Equal(g.Calls, h.Calls) && g.Scan == h.Scan && g.Site == h.Site && slices.Equal(g.Terms, h.Terms)
}

// TriviaGuardString returns the guard g as the Core IR dump writes it.
func TriviaGuardString(m *Module, g *TriviaGuard) string {
	var calls, terms []string
	for _, c := range g.Calls {
		calls = append(calls, fmt.Sprint(c))
	}
	for i := range g.Terms {
		terms = append(terms, FirstString(m, &g.Terms[i]))
	}
	site := ""
	if g.Site != 0 {
		site = fmt.Sprintf(" site=%d", g.Site)
	}
	return fmt.Sprintf("calls=%s scan=%s%s terms=%s", strings.Join(calls, ","), ClassString(g.Scan), site, strings.Join(terms, "|"))
}
