package program

import (
	"strings"
	"testing"
)

// TestNumberGrowths checks the numbering of growth identities: per cycle, the leaders in order, each
// with its growth at level 0 and then its growths at its level calls in order, and no identity
// shared by two growths of a cycle.
func TestNumberGrowths(t *testing.T) {
	t.Parallel()
	a := &Rule{Name: "a", Leader: true, Cycle: 1, LevelCalls: []int{2, 5}}
	m := &Rule{Name: "m", Member: true, Cycle: 1}
	b := &Rule{Name: "b", Leader: true, Cycle: 1}
	c := &Rule{Name: "c", Leader: true, Cycle: 2, LevelCalls: []int{1}}
	d := &Rule{Name: "d", Leader: true, Cycle: 1, LevelCalls: []int{3}}
	NumberGrowths([]*Rule{a, m, b, c, d})
	want := map[*Rule]map[int]int{
		a: {0: 0, 2: 1, 5: 2},
		b: {0: 3},
		d: {0: 4, 3: 5},
		c: {0: 0, 1: 1},
	}
	for r, levels := range want {
		for min, idx := range levels {
			if got := r.GrowIndex(min); got != idx {
				t.Errorf("%s at level %d: identity %d, want %d", r.Name, min, got, idx)
			}
		}
	}
	if m.GrowBase != 0 {
		t.Errorf("member m has the first identity %d", m.GrowBase)
	}
	if !panics(func() { a.GrowIndex(3) }, "no growth identity at binding level 3") {
		t.Error("a growth at a level that the grammar does not call has an identity")
	}
}

// TestNumberGrowthsRejectsMixedInsertion checks that NumberGrowths fails on a cycle whose rules differ
// in reaching #missing: present sets carry no insertion state, which is sound only because a parse
// with insertion answers no call of a rule of such a cycle from the memo.
func TestNumberGrowthsRejectsMixedInsertion(t *testing.T) {
	t.Parallel()
	rules := func() []*Rule {
		return []*Rule{
			{Name: "e", Leader: true, Cycle: 1, Missing: true},
			{Name: "x", Member: true, Cycle: 1, Missing: true},
			{Name: "f", Leader: true, Cycle: 2},
		}
	}
	NumberGrowths(rules())
	mixed := rules()
	mixed[1].Missing = false
	if !panics(func() { NumberGrowths(mixed) }, "rule x of cycle 1 differs") {
		t.Error("a cycle whose rules differ in reaching #missing is numbered")
	}
}

func panics(f func(), want string) (ok bool) {
	defer func() {
		r := recover()
		s, _ := r.(string)
		ok = r != nil && strings.Contains(s, want)
	}()
	f()
	return false
}
