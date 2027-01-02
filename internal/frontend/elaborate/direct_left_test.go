package elaborate_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDecideSteps checks which rules of the grammars of the differential corpus of design record 083
// get the shape of Mechanism C (elaborate.DecideSteps): the steps of the calculator's leaders, and
// none where a condition fails. The left call of each step is marked, and no other call is.
func TestDecideSteps(t *testing.T) {
	want := map[string][]string{
		"calculator, left recursion":        {"add", "mul"},
		"calculator, Operators Rule":        nil,
		"memoized trivia chain":             nil,
		"trivia chain through captures":     nil,
		"ignorecase trivia terminal":        nil,
		"long trivia chain":                 nil,
		"trivia at a hot scan site":         nil,
		"multi-byte input":                  nil,
		"trivia beside lookaheads":          nil,
		"trivia beside negative lookaheads": nil,
		"trivia in the alternative":         nil,
		"trivia rule with a value":          nil,
		"failing action of a trivia rule":   nil,
		"trivia rules with actions":         nil,
		"shared leading call":               nil,
		// Scan sites with a minimum, and no left recursion.
		"walks of a scan site below its minimum":          nil,
		"a walk past the record of one below the minimum": nil,
		// A nullable leader: expr can succeed on an empty term.
		"nullable leader": nil,
		// add is declared first, so it is the leader, and its body is no choice.
		"leader by declaration order": nil,
		// main calls add too, so add is called from two places.
		"intermediary called elsewhere": nil,
		"nested growths of one cycle":   {"add", "sub"},
		// A and C are on one cycle; A's body is a choice whose first alternative calls C, a leader's
		// cycle rule that is called from several places.
		"growth in a context": nil,
		// A threshold rule calls no rule, so it is on no cycle.
		"threshold rule, repetition":                            nil,
		"threshold rule, empty iteration":                       nil,
		"threshold rule, text":                                  nil,
		"threshold rule, lookahead and failure":                 nil,
		"threshold rule, recovery":                              nil,
		"threshold rule, recovery with a nullable skip":         nil,
		"threshold rule, Operators Rule":                        nil,
		"threshold rule, trivia with an action":                 nil,
		"threshold rule, below the minimum of a scan site":      nil,
		"threshold rule, past a walk below the minimum":         nil,
		"threshold rule, stream start with a repetition inside": nil,
		"threshold rule, variable":                              nil,
		"threshold rule, stream start":                          nil,
		"threshold rule, stream elements":                       nil,
		"stream of scan elements":                               nil,
		"takes, nested sites":                                   nil,
		"takes, fixed key":                                      nil,
		"takes, bound key":                                      nil,
		"takes, skip run":                                       nil,
		"takes, empty last iteration":                           nil,
		"takes, empty last iteration and key":                   nil,
		"takes, hot span":                                       nil,
		"takes, hot span and key":                               nil,
	}
	for _, c := range codegentest.EqualUnitsCases() {
		w, ok := want[c.Name]
		if !ok {
			t.Fatalf("no expectation for %s", c.Name)
		}
		m, err := elaborate.CoreFrom(coreProgram(t, c.Src), false)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		core.Analyze(m)
		var marked int
		if n := elaborate.DecideSteps(m, nil); n != len(w) {
			t.Errorf("%s: %d steps, want %d", c.Name, n, len(w))
		}
		var got []string
		for _, r := range m.Rules {
			if r == nil {
				continue
			}
			if r.Policy.Step {
				got = append(got, r.Name)
			}
			core.Walk(r.Body, func(n core.Node) {
				if x, ok := n.(*core.Call); ok && x.Left {
					marked++
					if !r.Policy.Step || !m.Rules[x.Rule].Policy.Leader {
						t.Errorf("%s: the call of %s in %s is marked left", c.Name, m.Rules[x.Rule].Name, r.Name)
					}
				}
			})
		}
		if !slices.Equal(got, w) || marked != len(w) {
			t.Errorf("%s: steps %v with %d left calls, want %v", c.Name, got, marked, w)
		}
	}
}
