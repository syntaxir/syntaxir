package codegentest

import (
	"fmt"
	"strings"
)

// CrowdedPositionGrammar returns a grammar without variables whose Document parse of CrowdedPositionText
// holds the entries of more rules at one position than a lookup walks before it uses an index, none of
// which a parse from scratch memoizes. Every level of e ends at the position after the last "(" and calls
// w there, then the 40 rules z0 to z39, whose entries stand in front of that of w. A lookup that did not
// find w there would evaluate it again at every level, and each evaluation would resume the run of the
// spaces that the parse before recorded.
func CrowdedPositionGrammar() string { return crowdedPosition(`"  "`) }

// CrowdedThresholdGrammar is CrowdedPositionGrammar with a w that is a threshold rule: its attribute keeps
// it from being a scan-only rule, and an evaluation over 16 position units or more is long. A parse that
// is not a Document parse keeps an entry for it, and a Document memoizes it at every call.
func CrowdedThresholdGrammar() string { return crowdedPosition(`"  " @error("two spaces")`) }

// crowdedPosition returns the grammar of CrowdedPositionGrammar whose w repeats element.
func crowdedPosition(element string) string {
	var calls, rules strings.Builder
	for i := range 40 {
		fmt.Fprintf(&calls, " z%d", i)
		fmt.Fprintf(&rules, "rule z%d = \"\"\n", i)
	}
	return "@start\nrule main = e $$\nrule e = \"(\" e? (w \")\")? (\"\"" + calls.String() + ")\n" + rules.String() + "rule w = (" + element + ")*\n"
}

// CrowdedPositionText returns the text of n levels for CrowdedPositionGrammar: its spaces are n iterations of
// w. The text does not match, and neither does any with another last character.
func CrowdedPositionText(n int) string {
	return strings.Repeat("(", n) + strings.Repeat("  ", n) + "x"
}
