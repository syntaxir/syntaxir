package elaborate

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// InPlaceRules evaluates in place of its call each rule that is called from one place and whose call
// does nothing but count its unit, take its nesting level and evaluate its body (core.Module.InPlaceShapes).
// The function that makes the call makes these events itself, in the same order, with the captures of the
// rule in variables of its own, so the outcome, the compute units and the points where a limit stops the
// parse are those of the call. The rule keeps its own function for the parses that enter it otherwise.
// Off, every such rule is called.
const InPlaceRules = "in-place-rules"

// DecideInPlace sets core.Policy.InPlace on the rules of m that a function can evaluate in place of
// their call (core.Module.InPlaceShapes) and whose site decide allows (InPlaceRules), and returns how many
// it set. The attributes of m must be current (core.Analyze).
func DecideInPlace(m *core.Module, decide Decide) int {
	set := 0
	for _, id := range slices.Sorted(maps.Keys(m.InPlaceShapes())) {
		r := m.Rules[id]
		if decide == nil || decide(InPlaceRules, RuleSite{r.ID, r.Name}) {
			r.Policy.InPlace = true
			set++
		}
	}
	return set
}
