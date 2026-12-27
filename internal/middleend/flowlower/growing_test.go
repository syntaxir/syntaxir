package flowlower_test

import (
	"regexp"
	"slices"
	"testing"
)

// TestLowerGrowing checks which calls the lowering marks as left calls that read a growing result
// (prim.RuleCall.Growing): the first call of each inline step alternative and of each step rule, and
// no later call of the leader, no call of another rule and no left call of a leader outside the shape
// of core.GrowthShape.
func TestLowerGrowing(t *testing.T) {
	t.Parallel()
	call := regexp.MustCompile(`flow\.callRule\(\[rule \d+ level 0( growing)?\]`)
	for _, tc := range []struct {
		name, src string
		// want holds, by function, whether each of its calls is marked, in order.
		want map[string][]bool
	}{
		{"inline", "@start\nrule main = v:a $$\nrule a = l:a \"+\" r:a / l:a \"-\" / x:b\nrule b = \"y\"",
			map[string][]bool{"a framed": {true, false, true, false}, "main framed": {false}}},
		{"step rule", "@start\nrule main = v:a $$\nrule a = x:s / \"y\"\nrule s = l:a \"+\" r:a",
			map[string][]bool{"a framed": {false}, "s framed": {true, false}, "main framed": {false}}},
		{"two leaders on one cycle", "@start\nrule main = v:a $$\nrule a = x:b \"1\" / y:a \"2\" / \"y\"\nrule b = x:a \"3\" / y:b \"4\" / \"z\"",
			map[string][]bool{"a framed": {false, false}, "b framed": {false, false}}},
	} {
		got := lowerCommits(t, tc.src, false)
		for name, want := range tc.want {
			var marks []bool
			for _, m := range call.FindAllStringSubmatch(got[name], -1) {
				marks = append(marks, m[1] != "")
			}
			if !slices.Equal(marks, want) {
				t.Errorf("%s: the calls of %s are marked %v, want %v:\n%s", tc.name, name, marks, want, got[name])
			}
		}
	}
}
