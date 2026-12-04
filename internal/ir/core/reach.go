package core

import "slices"

// Entry is a way of entering a rule. A generator enters a rule through its slot, the rule table's
// entry that the runtime runs with its bookkeeping (Body), or through its wrapper, a function of its
// own that calls the rule directly; a rule that nothing enters in either way has nothing to print.
type Entry uint8

const (
	// EnterSlot enters the rule through its rule table entry.
	EnterSlot Entry = 1 << iota
	// EnterWrapper enters the rule through its own function, which does not run the table entry's body.
	EnterWrapper
)

// Root is a rule that something outside the rules enters, such as a start rule, in the way Entry.
type Root struct {
	Rule  int
	Entry Entry
}

// TextCalls says which rules the text captures (Capture.Text) that set a text slot call in the
// functions of a table, for Reach: the call graph (Calls) holds the call of the rule that each makes.
type TextCalls uint8

const (
	// TextRule is a table whose functions call the rule of each text capture.
	TextRule TextCalls = 1 << iota
	// TextTwin is a table whose functions call the value-free twin of that rule and keep the text.
	TextTwin
)

// Reach returns, for each rule by ID, the ways in which a parse can enter it (zero if it cannot). It
// follows the call graph (Calls) from the roots: a reached rule enters each rule it calls in the way
// enter(rule) names, which is how the generator prints a call of that rule. The text captures that set
// the slot slot of the rule rule call what text(rule, slot) names; a table some of whose functions
// call the rule and some the twin names both. A nil text calls the rule everywhere. The result covers
// value-free twins like any other rule.
func (m *Module) Reach(roots []Root, enter func(rule int) Entry, text func(rule, slot int) TextCalls) []Entry {
	reach := make([]Entry, len(m.Rules))
	var work []int
	add := func(rule int, e Entry) {
		if reach[rule]&e == e {
			return
		}
		if reach[rule] == 0 {
			work = append(work, rule)
		}
		reach[rule] |= e
	}
	for _, r := range roots {
		add(r.Rule, r.Entry)
	}
	for len(work) > 0 {
		k := work[len(work)-1]
		work = work[:len(work)-1]
		for _, to := range m.reachCalls(k, text) {
			add(to, enter(to))
		}
	}
	return reach
}

// reachCalls returns the rules that the rule k calls in a table whose text captures call the rules
// that text names (Reach): its calls (Calls) when it has no text slot that text names otherwise.
func (m *Module) reachCalls(k int, text func(rule, slot int) TextCalls) []int {
	r := m.Rules[k]
	if text == nil || r == nil || !slices.ContainsFunc(r.Scope, func(s Slot) bool { return s.Text }) {
		return m.Calls[k]
	}
	captured := map[*Call]bool{}
	var out []int
	Walk(m.Rules[k].Body, func(x Node) {
		switch x := x.(type) {
		case *Capture:
			if x.Text {
				t := text(k, x.Slot)
				if t&TextTwin != 0 {
					out = append(out, x.Twin)
				}
				if t&TextRule == 0 {
					captured[x.Body.(*Call)] = true
				}
			}
		case *Call:
			if !captured[x] {
				out = append(out, x.Rule)
			}
		case *Nest:
			out = append(out, x.Rule)
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}
