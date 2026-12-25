//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"slices"
	"testing"
)

// TestChargeDivergencesRule pins what chargeDivergences counts as a divergence, on backends made up
// for it whose reference counts 10 units: another total, another decision at a limit below the total,
// and a report whose Used is not past the limit and within the total or whose Requested is not 0 are
// divergences, while a report that only places its Used elsewhere in (limit, total] is not.
func TestChargeDivergencesRule(t *testing.T) {
	t.Parallel()
	const total = 10
	// stops returns the run of a backend that counts total units and reports Used as used(limit) at
	// the limits below them, and at the limit at, if at is not 0, the report there.
	stops := func(total uint64, used func(l uint64) uint64, at uint64, there string) chargeRun {
		return func(_ string, l uint64) string {
			switch {
			case at != 0 && l == at:
				return there
			case l >= total:
				return "ok"
			}
			return fmt.Sprintf("%d/0", used(l))
		}
	}
	atTotal := func(uint64) uint64 { return total }
	next := func(l uint64) uint64 { return l + 1 }
	ref := chargeBackend{"reference", stops(total, atTotal, 0, "")}
	for _, c := range []struct {
		name    string
		run     chargeRun
		diverge bool
	}{
		{"same reports", stops(total, atTotal, 0, ""), false},
		{"Used elsewhere within the overshoot", stops(total, next, 0, ""), false},
		{"another total", stops(total+1, atTotal, 0, ""), true},
		{"completes below the total", stops(total, atTotal, 3, "ok"), true},
		{"Used at the limit", stops(total, atTotal, 5, "5/0"), true},
		{"Used past the total", stops(total, atTotal, 5, "11/0"), true},
		{"Requested not 0", stops(total, atTotal, 5, "10/1"), true},
	} {
		got := chargeDivergences([]chargeBackend{ref, {c.name, c.run}}, []string{""})
		if (len(got) != 0) != c.diverge {
			t.Errorf("%s: divergences %v, want divergence %v", c.name, got, c.diverge)
		}
	}
	// A reference whose own report at a limit breaks the rule diverges too.
	bad := chargeBackend{"bad reference", stops(total, atTotal, 5, "5/0")}
	got := chargeDivergences([]chargeBackend{bad, ref}, []string{""})
	if !slices.ContainsFunc(got, func(d chargeDivergence) bool { return d.backend == bad.name }) {
		t.Errorf("bad reference: divergences %v, want one of the reference", got)
	}
}
