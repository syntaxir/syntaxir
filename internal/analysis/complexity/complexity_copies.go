package complexity

import "syntaxir.dev/sxir/internal/ir/core"

// --- Copying actions in paths ---
//
// The action of a rule runs where its body ends, and an inline action is the action of a hidden
// rule. A path that looks into the body of a rule leaves its call behind, and with it the action, so
// an action whose copying operation is a scanning source stands in the path as a node of its own,
// after the body: in r = "a" r? (s "d" / ""), s = x:(w "c") => text($x) + "y", the alternative
// s "d" still copies the text of x after the calls and literals of s that it shares with its
// continuation are removed.

// actionMarksOn makes the paths that look into the body of a rule keep its copying action
// (bodyItems). It is on by default; the variable is a test hook, whose off setting is the classifier
// that dropped the action with the call.
var actionMarksOn = true

// actionMark returns the node that stands in a path for the copying operations of the action of
// rule, or of the actions of its Operators Rule. It examines no input and cannot fail, as an
// action cannot make a rule fail, and it is a scanning source.
func (k *classifier) actionMark(rule string) *core.Succeed {
	m := k.actionMarks[rule]
	if m == nil {
		m = &core.Succeed{}
		k.actionMarks[rule] = m
		k.markRules[m] = rule
		k.srcNodes[m] = true
		k.spell(m, k.spelling(k.ruleBody(rule)))
	}
	return m
}

// markedRule returns the rule for whose action n stands in a path, when n is an actionMark.
func (k *classifier) markedRule(n core.Node) (string, bool) {
	m, ok := n.(*core.Succeed)
	if !ok {
		return "", false
	}
	rule, ok := k.markRules[m]
	return rule, ok
}

// bodyItems returns the items with which a path that looks into rule goes on: the body of the rule,
// then the mark of its action when a copying operation in it is a scanning source.
func (k *classifier) bodyItems(rule string) []core.Node {
	items := []core.Node{k.ruleBody(rule)}
	if actionMarksOn && k.actionSource[rule] != nil {
		items = append(items, k.actionMark(rule))
	}
	return items
}
