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
func CrowdedPositionGrammar() string {
	var calls, rules strings.Builder
	for i := range 40 {
		fmt.Fprintf(&calls, " z%d", i)
		fmt.Fprintf(&rules, "rule z%d = \"\"\n", i)
	}
	return "@start\nrule main = e $$\nrule e = \"(\" e? (w \")\")? (\"\"" + calls.String() + ")\n" + rules.String() + "rule w = (\"  \")*\n"
}

// CrowdedPositionText returns the text of n levels for CrowdedPositionGrammar: its spaces are n iterations of
// w. The text does not match, and neither does any with another last character.
func CrowdedPositionText(n int) string {
	return strings.Repeat("(", n) + strings.Repeat("  ", n) + "x"
}
