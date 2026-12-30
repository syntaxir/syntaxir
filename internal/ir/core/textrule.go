package core

// TextRule reports whether the rule r is a text rule: its value is the text of its match, as the value
// of the scope of a body that is an #atomic expression (Text), below the labels of its failure, and it
// holds no captures. The value depends on the range of the match alone, so the body may match without a
// value and the end of the rule make it.
func TextRule(r *Rule) bool {
	if f := r.Finish; f.Kind != FinishScope || f.Shape.Tuple || f.Shape.Elems || len(r.Scope) > 0 || r.Policy.Leader {
		return false
	}
	n := r.Body
	for {
		switch x := n.(type) {
		case *Label:
			n = x.Body
		case *Text:
			return true
		default:
			return false
		}
	}
}
