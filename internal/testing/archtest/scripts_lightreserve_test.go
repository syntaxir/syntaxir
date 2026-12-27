package archtest

import (
	"fmt"
	"testing"
)

// TestMemguardPlanAdmitsSmallHistoryAsLight pins the class of the admission that hack/memguard.sh plan prints: the
// planned class, except that a heavy command whose recorded history shows it small (a peak under
// SXIR_MEM_SMALL_GB and runs that plan at most 2 threads, with no declared reservation and no rerun) is admitted as
// light. A command without that history is never light.
func TestMemguardPlanAdmitsSmallHistoryAsLight(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./internal/x"
	name := historyName(key)
	hist := func(peak int, cpu string) map[string]string {
		h := fmt.Sprintf("%d %s\nclass heavy\n", peak, key)
		if cpu != "" {
			h += "cpu " + cpu + "\n"
		}
		return map[string]string{name: h}
	}
	cases := []struct {
		name, class string
		history     map[string]string
		env         []string
		want        string
	}{
		{"heavy with a small history", "heavy", hist(gib, "100/4 120/4"), nil, "light"},
		{"heavy without history", "heavy", nil, nil, "heavy"},
		{"heavy with a small peak and no runs", "heavy", hist(gib, ""), nil, "heavy"},
		{"heavy with a peak of 2 GiB", "heavy", hist(2*gib, "100/4"), nil, "heavy"},
		{"heavy whose runs plan 3 threads", "heavy", hist(gib, "200/4"), nil, "heavy"},
		{"heavy whose runs kept 1.6 threads busy: they plan 2", "heavy", hist(gib, "160/4"), nil, "light"},
		{"heavy whose runs kept 1.7 threads busy: they plan 3", "heavy", hist(gib, "170/4"), nil, "heavy"},
		{"heavy with a declared reservation", "heavy", hist(gib, "100/4"), []string{"SXIR_MEM_RESERVE_GB=1"}, "heavy"},
		{"heavy rerun", "heavy", hist(gib, "100/4"), []string{fmt.Sprintf("SXIR_MEM_RERUN=%d", gib)}, "heavy"},
		{"heavy under a larger small threshold", "heavy", hist(2*gib, "100/4"), []string{"SXIR_MEM_SMALL_GB=3"}, "light"},
		{"light without history", "light", nil, nil, "light"},
		{"alone with a small history", "alone", hist(gib, "100/4"), nil, "alone"},
	}
	for _, c := range cases {
		got := reservePlanWith(t, key, c.class, c.history, c.env...)
		if got["class"] != c.want {
			t.Errorf("%s: class=%q, want %q", c.name, got["class"], c.want)
		}
	}
}

// TestMemguardPlanKeepsTheLightMemoryReserve pins the memory reserve of the light jobs in the plan (lrsv): by default
// SXIR_MEM_LIGHT_GB, SXIR_MEM_LIGHT_RESERVE_GB when set, and none when it is more than half the
// budget. A job admitted as heavy plans at most the budget less the reserve, a heavy command without history
// included, so that it still fits; a light job and an alone job are not capped.
func TestMemguardPlanKeepsTheLightMemoryReserve(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./internal/x"
	big := map[string]string{historyName(key): fmt.Sprintf("%d %s\nclass heavy\n", 30*gib, key)}
	cases := []struct {
		name, class string
		history     map[string]string
		env         []string
		res, lrsv   int
	}{
		{"heavy without history, the default reserve", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB="}, 28 * gib, 4 * gib},
		{"heavy without history, the default reserve of a larger light default", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=", "SXIR_MEM_LIGHT_GB=8"}, 24 * gib, 8 * gib},
		{"heavy without history, a set reserve", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=6"}, 26 * gib, 6 * gib},
		{"heavy with a history above the heavy most", "heavy", big, []string{"SXIR_MEM_LIGHT_RESERVE_GB=4"}, 28 * gib, 4 * gib},
		{"heavy with a declared reservation above it", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=4", "SXIR_MEM_RESERVE_GB=30"}, 28 * gib, 4 * gib},
		{"a reserve of more than half the budget", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=17"}, 32 * gib, 0},
		{"no reserve", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=0"}, 32 * gib, 0},
		{"light without history", "light", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=4"}, 4 * gib, 4 * gib},
		{"light with a history above the heavy most", "light", map[string]string{historyName(key): fmt.Sprintf("%d %s\nclass light\n", 30*gib, key)},
			[]string{"SXIR_MEM_LIGHT_RESERVE_GB=4"}, 32 * gib, 4 * gib},
		{"alone", "alone", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=4"}, 32 * gib, 4 * gib},
	}
	for _, c := range cases {
		got := reservePlanWith(t, key, c.class, c.history, c.env...)
		if got["res"] != fmt.Sprint(c.res) || got["lrsv"] != fmt.Sprint(c.lrsv) {
			t.Errorf("%s: res=%s lrsv=%s, want res=%d lrsv=%d", c.name, got["res"], got["lrsv"], c.res, c.lrsv)
		}
	}
	got := reservePlanWith(t, key, "heavy", nil, "SXIR_MEM_BUDGET_GB=", "SXIR_MEM_LIGHT_RESERVE_GB=")
	if want := fmt.Sprint(40 * gib); got["res"] != want {
		t.Errorf("the default budget and reserve: res=%s, want %s", got["res"], want)
	}
}

// TestMemguardPlanKeepsHeavyThreadsWithinTheHeavyShare checks that a job admitted as heavy plans at most the CPU
// budget less the CPU reserve of the light jobs (SXIR_CPU_LIGHT_RESERVE, default 2), so that light jobs find threads
// beside it. The reserve is kept only when it leaves a heavy job at least 2 threads; light and alone plans are not capped by it.
func TestMemguardPlanKeepsHeavyThreadsWithinTheHeavyShare(t *testing.T) {
	const key = "go test ./internal/x"
	for _, c := range []struct {
		name, class string
		env         []string
		want        string
	}{
		{"heavy, a budget of 14", "heavy", []string{"SXIR_CPU_BUDGET=14"}, "12"},
		{"heavy, a budget of 10", "heavy", []string{"SXIR_CPU_BUDGET=10"}, "8"},
		{"heavy, a reserve of 3", "heavy", []string{"SXIR_CPU_BUDGET=10", "SXIR_CPU_LIGHT_RESERVE=3"}, "7"},
		{"heavy, no reserve", "heavy", []string{"SXIR_CPU_BUDGET=10", "SXIR_CPU_LIGHT_RESERVE=0"}, "10"},
		{"heavy, a budget too small to keep the reserve", "heavy", []string{"SXIR_CPU_BUDGET=3"}, "3"},
		{"light", "light", []string{"SXIR_CPU_BUDGET=10"}, "4"},
		{"alone", "alone", []string{"SXIR_CPU_BUDGET=10"}, "10"},
	} {
		got := reservePlanWith(t, key, c.class, nil, c.env...)
		if got["cpumax"] != c.want {
			t.Errorf("%s: cpumax=%q, want %s", c.name, got["cpumax"], c.want)
		}
	}
}
