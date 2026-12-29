package libgo

import (
	"slices"
	"testing"
)

// TestContextNestMemory checks on a cycle of 33 leaders, as many as the cycle of the engine's
// TestContextNestMemory, that the first 31 have a bit in present sets, as on every backend, and that a
// context of all of them has the present set of a growth without a bit; and that each sequence of growths
// from the first one gets one identity in the table of the context, whose memory is charged once.
func TestContextNestMemory(t *testing.T) {
	rules := make([]*Rule, 33)
	for i := range rules {
		rules[i] = &Rule{Id: i, Cycle: 1, Leader: true}
	}
	numberLeaders(rules)
	if maxGrowthBits != 31 {
		t.Fatalf("%d growths with a bit", maxGrowthBits)
	}
	for _, c := range []struct {
		n   int
		set presentSet
	}{{31, 1<<31 - 1}, {33, presentWide}} {
		p := &Parser{}
		want := make([]nestID, c.n)
		for i := range want {
			want[i] = nestID(i)
		}
		bytes := ctxTableBytes + uint64(c.n-1)*nestBytes
		for range 2 {
			p.gamma = p.gamma[:0]
			var nests []nestID
			for i, r := range rules[:c.n] {
				p.gamma = append(p.gamma, growRec{rule: int32(r.Id), cycle: r.Cycle, num: growthNumber(r, 0)})
				if i > 0 {
					p.nestIn(0, 0)
				}
				nests = append(nests, p.nest())
			}
			if set := p.present(0); set != c.set {
				t.Errorf("%d leaders: present set %#x, want %#x", c.n, set, c.set)
			}
			if got := p.table(0, 0, true).bytes; !slices.Equal(nests, want) || got != bytes {
				t.Errorf("%d leaders: sequences %v, table of %d bytes; want %v, %d bytes", c.n, nests, got, want, bytes)
			}
		}
	}
}
