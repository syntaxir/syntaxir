package libgo

import "testing"

// TestObsOutcomeByValue checks that the outcome of a lookahead is whether it matched: the two outcomes
// differ from each other and from the values of an observation that are not outcomes.
func TestObsOutcomeByValue(t *testing.T) {
	yes, no := obsOutcome(true), obsOutcome(false)
	for _, v := range []uint64{yes, no} {
		if v == obsNone || v == obsIgnored {
			t.Errorf("outcome %#x is not an outcome", v)
		}
	}
	if yes == no {
		t.Errorf("both outcomes are %#x", yes)
	}
}
