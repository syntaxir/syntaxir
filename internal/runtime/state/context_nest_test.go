package state_test

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestContextNestMemory checks, on the leaders of the one cycle of codegentest.ContextChain(31, 1, false),
// 33 of them (L1 to L31, L and G), that the first 31 have a bit in present sets, as on every backend, and
// that a context of all of them has the present set of a growth without a bit; and that each sequence of
// growths from the first one gets one identity in the table of the context, whose memory is charged once.
// The Go library's TestContextNestMemory checks the same charge for a cycle of as many leaders.
func TestContextNestMemory(t *testing.T) {
	t.Parallel()
	prog := enginetest.MustCompile(t, "@start\nrule main = "+codegentest.ContextChain(31, 1, false))
	var all, narrow []*program.Rule
	for _, r := range prog.RuleList {
		if !r.Leader {
			continue
		}
		if r.Cycle != prog.ByName["L"].Cycle {
			t.Fatalf("leader %s in cycle %d, L in cycle %d", r.Name, r.Cycle, prog.ByName["L"].Cycle)
		}
		all = append(all, r)
		if r.LeaderIndex < 31 {
			narrow = append(narrow, r)
		}
	}
	if len(all) != 33 || len(narrow) != 31 {
		t.Fatalf("%d leaders, %d of index below 31", len(all), len(narrow))
	}
	for _, c := range []struct {
		leaders []*program.Rule
		set     uint64
	}{{narrow, 1<<31 - 1}, {all, state.PresentWide}} {
		n := len(c.leaders)
		set, nests, mem := state.NameNests(c.leaders)
		if set != c.set {
			t.Errorf("%d leaders: present set %#x, want %#x", n, set, c.set)
		}
		want := make([]uint32, n)
		for i := range want {
			want[i] = uint32(i)
		}
		bytes := uint64(n-1) * state.NestBytes
		if !slices.Equal(nests[0], want) || !slices.Equal(nests[1], want) || mem != [2]uint64{bytes, bytes} {
			t.Errorf("%d leaders: sequences %v, memory %v; want %v both times, for %d bytes", n, nests, mem, want, bytes)
		}
	}
}
