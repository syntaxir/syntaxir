package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// TestReserveLetsLightJobsPassAHeavyBarrierInTheReserve checks the pass of a light job in the reserves of the light
// jobs: behind a heavy barrier whose passes are used up (SXIR_MEM_BARRIER_BYPASS=4, so that the backfill of the
// barrier admits no job either), a light job whose memory fits in the memory reserve
// (SXIR_MEM_LIGHT_RESERVE_GB, 4 GiB here) beside the light holders, and whose threads fit in the CPU reserve, is
// admitted with the reserve's free threads and counts no pass, whether the barrier's job waits for threads or for
// memory: the heavy job can never take reserved memory or a reserved thread. A light job is held back as before
// when the light holders fill either reserve, when there is no memory reserve, when the budget itself is full (a
// heavy holder of an older copy may hold part of the reserve), and behind a light barrier, whose job waits for the
// same reserves. The pass must not keep the barrier's job from ever starting. A barrier whose memory
// (reserve/waitbytes) is more than the budget less the reserve (an older copy plans a heavy job without history at
// the whole budget), or that recorded none, would wait for a machine without reservations, which a stream of light
// jobs never leaves; it is passed uncounted only while it waits for threads: while the heavy jobs' free threads
// (12 of 14 less the heavy holder's) are fewer than it needs (reserve/waitcpu), or, for a copy that records none,
// fewer than all of them. Otherwise it is passed only within the counted passes: refused once they are used up, a
// counted pass before.
func TestReserveLetsLightJobsPassAHeavyBarrierInTheReserve(t *testing.T) {
	cases := []struct {
		name, barrier, heavyGB, heavyThreads, lightGB, lightThreads, lrsv, waitGB, waitCPU, passes, want, state string
	}{
		{"heavy barrier that waits for threads", "heavy", "4", "10", "", "", "4", "8", "7", "4", "admitted cpu=2", "heavy 4"},
		{"heavy barrier that waits for memory", "heavy", "27", "10", "", "", "4", "8", "2", "4", "admitted cpu=2", "heavy 4"},
		{"barrier of the budget less the reserve", "heavy", "27", "10", "", "", "4", "28", "2", "4", "admitted cpu=2", "heavy 4"},
		{"barrier of the whole budget", "heavy", "27", "10", "", "", "4", "32", "2", "4", "refused:", "heavy 4"},
		{"barrier of the whole budget, a counted pass", "heavy", "27", "10", "", "", "4", "32", "2", "1", "admitted", "heavy 2"},
		{"barrier of the whole budget that waits for threads", "heavy", "27", "10", "", "", "4", "32", "3", "4", "admitted cpu=2", "heavy 4"},
		{"barrier of an older copy while a heavy holder holds threads", "heavy", "4", "1", "", "", "4", "", "", "4", "admitted cpu=2", "heavy 4"},
		{"barrier of an older copy while the heavy threads are free", "heavy", "4", "0", "", "", "4", "", "", "4", "refused:", "heavy 4"},
		{"memory reserve held by a light job", "heavy", "4", "10", "3.5", "0", "4", "8", "7", "4", "refused:", "heavy 4"},
		{"CPU reserve held by a light job", "heavy", "4", "10", "1", "2", "4", "8", "7", "4", "refused:", "heavy 4"},
		{"no memory reserve", "heavy", "4", "10", "", "", "0", "8", "7", "4", "refused:", "heavy 4"},
		{"budget full", "heavy", "31.5", "10", "", "", "4", "8", "7", "4", "refused:", "heavy 4"},
		{"light barrier", "light", "4", "10", "", "", "4", "8", "7", "4", "refused:", "light 4"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		pid, start := liveJob(t)
		hold(t, mem, pid, start, gibBytes(c.heavyGB), c.heavyThreads, "heavy")
		if c.lightGB != "" {
			lp, ls := liveJob(t)
			hold(t, mem, lp, ls, gibBytes(c.lightGB), c.lightThreads, "light")
		}
		waiter, wstart := liveJob(t)
		barrierOf(t, mem, waiter, wstart, c.barrier)
		if c.waitGB != "" {
			write(t, filepath.Join(mem, "reserve", "waitbytes", waiter), gibBytes(c.waitGB)+"\n", 0o644)
		}
		if c.waitCPU != "" {
			write(t, filepath.Join(mem, "reserve", "waitcpu", waiter), c.waitCPU+"\n", 0o644)
		}
		write(t, filepath.Join(mem, "reserve", "barrier.state"), waiter+" "+c.barrier+" 999999\n", 0o644)
		write(t, filepath.Join(mem, "reserve", "barrier.passes"), waiter+" "+c.passes+"\n", 0o644)
		light := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
			env: []string{"P_AT_PLAN=1", "P_LRSV=" + gibBytes(c.lrsv), "SXIR_MEM_BARRIER_BYPASS=4"}}
		got := admit(t, mem, light)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if got, want := barrierCount(mem), waiter+" "+c.state; got != want {
			t.Errorf("%s: the state is %q, want %q", c.name, got, want)
		}
	}
}

// TestReserveKeepsMemoryForLightJobs checks the memory reserve of the light jobs at admission without a barrier: the
// heavy jobs together reserve at most the budget less the reserve (4 GiB of 32 here), whatever the light holders
// hold, and a refused heavy job is told of the reserve; a light job reserves from the whole budget.
func TestReserveKeepsMemoryForLightJobs(t *testing.T) {
	cases := []struct {
		name, class, res, heavyGB, lightGB, lrsv, want string
	}{
		{"heavy job up to the heavy most", "heavy", "8", "20", "", "4", "admitted"},
		{"heavy job past the heavy most", "heavy", "9", "20", "", "4", "refused: the heavy reservations hold 20.00 GB"},
		{"heavy job beside light holders", "heavy", "8", "20", "3", "4", "admitted"},
		{"heavy job past the budget", "heavy", "8", "20", "5", "4", "refused: the reservations hold 25.00 GB"},
		{"heavy job without a reserve", "heavy", "12", "20", "", "0", "admitted"},
		{"light job past the heavy most", "light", "9", "20", "", "4", "admitted"},
		{"heavy job of the whole budget less the reserve", "heavy", "28", "", "", "4", "admitted"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		pid, start := liveJob(t)
		hold(t, mem, pid, start, gibBytes(c.heavyGB), "2", "heavy")
		if c.lightGB != "" {
			lp, ls := liveJob(t)
			hold(t, mem, lp, ls, gibBytes(c.lightGB), "1", "light")
		}
		if c.heavyGB == "" {
			_ = os.Remove(filepath.Join(mem, "reserve", "holders", pid))
		}
		got := admit(t, mem, admitParams{class: c.class, res: gibBytes(c.res), budget: strconv.Itoa(32 * gbytes), max: "2", total: "14",
			env: []string{"P_LRSV=" + gibBytes(c.lrsv)}})
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if strings.HasPrefix(c.want, "refused: the heavy") && !strings.Contains(got, "SXIR_MEM_LIGHT_RESERVE_GB") {
			t.Errorf("%s: the reason does not name the reserve: %q", c.name, got)
		}
	}
}

// TestMemguardPlanKeepsTheLightMemoryReserve pins the memory reserve of the light jobs in the plan (lrsv): by default
// SXIR_MEM_LIGHT_GB times SXIR_LIGHT_SLOTS, SXIR_MEM_LIGHT_RESERVE_GB when set, and none when it is more than half the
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
		{"heavy without history, two light slots", "heavy", nil, []string{"SXIR_MEM_LIGHT_RESERVE_GB=", "SXIR_LIGHT_SLOTS=2"}, 24 * gib, 8 * gib},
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

// gibBytes prints a number of GiB as bytes; "" is 0.
func gibBytes(gb string) string {
	if gb == "" {
		return "0"
	}
	f, err := strconv.ParseFloat(gb, 64)
	if err != nil {
		panic(err)
	}
	return strconv.FormatInt(int64(f*gbytes), 10)
}

// TestReserveRecordsTheThreadsOfAWaiter checks that a refused job records the threads it needs to be admitted
// (reserve/waitcpu/<pid>) beside its memory (reserve/waitbytes/<pid>), which the pass of a light job reads when the
// job becomes the barrier: all the threads of its plan when planned with SXIR_CPU_AT_PLAN=1, else the minimum of 2.
func TestReserveRecordsTheThreadsOfAWaiter(t *testing.T) {
	for _, c := range []struct{ atPlan, want string }{{"1", "7"}, {"", "2"}} {
		mem := t.TempDir()
		pid, start := liveJob(t)
		hold(t, mem, pid, start, gibBytes("4"), "12", "heavy")
		got := admit(t, mem, admitParams{class: "heavy", res: gibBytes("4"), budget: strconv.Itoa(32 * gbytes), max: "7", total: "14",
			env: []string{"P_AT_PLAN=" + c.atPlan, "P_LRSV=" + gibBytes("4")}})
		if !strings.HasPrefix(got, "refused:") {
			t.Fatalf("at plan %q: got %q, want a refusal", c.atPlan, got)
		}
		files, _ := filepath.Glob(filepath.Join(mem, "reserve", "waitcpu", "[0-9]*"))
		if len(files) != 1 {
			t.Fatalf("at plan %q: waitcpu records %v, want one", c.atPlan, files)
		}
		b, _ := os.ReadFile(files[0])
		if strings.TrimSpace(string(b)) != c.want {
			t.Errorf("at plan %q: the waiter records %q threads, want %s", c.atPlan, b, c.want)
		}
	}
}

// TestMemguardPlanKeepsHeavyThreadsWithinTheHeavyShare checks that a job admitted as heavy plans at most the CPU
// budget less the CPU reserve of the light jobs (SXIR_CPU_LIGHT_RESERVE, default 2), which is all that the heavy jobs
// together may hold: a job planned above it with SXIR_CPU_AT_PLAN=1 could never be admitted. The reserve is kept
// only when it leaves the heavy jobs at least 2 threads; light and alone plans are not capped by it.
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
