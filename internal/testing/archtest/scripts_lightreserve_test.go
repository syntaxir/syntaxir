package archtest

import (
	"fmt"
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

// TestReserveLetsLightJobsPassAHeavyBarrierInTheReserve checks the pass of a light job in the reserve of the light
// jobs: behind a heavy barrier whose passes are used up and whose memory (reserve/waitbytes/<pid>) fits beside the
// reservations and the light job, a light job that fits in the reserve beside the light holders is admitted with
// the reserve's free threads and counts no pass, since the heavy job waits for threads alone and can never take a
// reserved thread. A light job is held back as before when light holders fill the reserve, behind a heavy barrier
// that waits for memory or whose memory is not recorded (an older copy), and behind a light barrier, whose job
// waits for the same threads.
func TestReserveLetsLightJobsPassAHeavyBarrierInTheReserve(t *testing.T) {
	pid, start := liveJob(t)
	light := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14", env: []string{"P_AT_PLAN=1"}}
	cases := []struct {
		name, barrier, barrierGB, lightHeld, want, state string
	}{
		{"heavy barrier, reserve free", "heavy", "8", "", "admitted cpu=2", "heavy 4"},
		{"heavy barrier, reserve held by a light job", "heavy", "8", "2", "refused:", "heavy 4"},
		{"heavy barrier that waits for memory", "heavy", "28", "", "refused:", "heavy 4"},
		{"heavy barrier without its memory", "heavy", "", "", "refused:", "heavy 4"},
		{"light barrier", "light", "1", "", "refused:", "light 4"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		hold(t, mem, pid, start, strconv.Itoa(4*gbytes), "10", "heavy")
		if c.lightHeld != "" {
			lp, ls := liveJob(t)
			hold(t, mem, lp, ls, strconv.Itoa(gbytes), c.lightHeld, "light")
		}
		waiter, wstart := liveJob(t)
		barrierOf(t, mem, waiter, wstart, c.barrier)
		write(t, filepath.Join(mem, "reserve", "barrier.state"), waiter+" "+c.barrier+" 4\n", 0o644)
		if c.barrierGB != "" {
			write(t, filepath.Join(mem, "reserve", "waitbytes", waiter), fmt.Sprint(atoi(c.barrierGB)*gbytes)+"\n", 0o644)
		}
		got := admit(t, mem, light)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if got, want := barrierState(mem), waiter+" "+c.state; got != want {
			t.Errorf("%s: the state is %q, want %q", c.name, got, want)
		}
	}
}
