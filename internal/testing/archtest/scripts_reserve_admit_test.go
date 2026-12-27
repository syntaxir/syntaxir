package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// The admission of a reservation (hack/memguard-lib.sh mg_res_try) against the live holders: the threads are
// given out from the free ones, memory and threads are checked together, dead and reused holders are removed,
// and a barrier counts only while its job is alive and is the same one.

// liveJob starts a process that lives until the test ends and returns its pid and start time, as mg_lstart
// reads them.
func liveJob(t *testing.T) (string, string) {
	t.Helper()
	cmd := exec.Command("sleep", "600")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := strconv.Itoa(cmd.Process.Pid)
	out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	return pid, strings.TrimSpace(string(out))
}

// deadJob returns the pid of a process that has ended.
func deadJob(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(cmd.Process.Pid)
}

// admitParams are the planned values of a job for mg_res_try.
type admitParams struct {
	class                    string // mg_plan_class: heavy, light, alone or exclusive
	res                      string // bytes
	budget                   string // bytes
	max, total               string // threads: the class maximum and the CPU budget
	barrierPid, barrierStart string
	// ownBarrier records the job as the oldest memory waiter before it tries, with 3 passes of its barrier, as
	// for a job that waits first in line.
	ownBarrier bool
	env        []string // extra environment, KEY=VALUE
	// train names a landing train: the job runs in its worktree, of a scratch state directory, with SXIR_TRAIN set.
	train string
	// old makes the job one of an earlier copy of memguard-lib.sh (testdata/queue-scripts-14d494b13, the last one that
	// counts the passes of a barrier in reserve/barrier.state) that knows no train either: no arrival is a train's.
	old bool
	// earlier makes the job one of that earlier copy as it is, trains known.
	earlier bool
}

// admit runs mg_res_try for a job with the given plan in the ledger mem, from a fresh shell, and returns the
// output: "admitted cpu=N" or "refused: <reason>".
func admit(t *testing.T, mem string, p admitParams) string {
	t.Helper()
	needTools(t)
	out := admitOut(mem, p)
	if strings.HasPrefix(out, "error: ") {
		t.Fatal(out)
	}
	return out
}

// admitOut is admit without a test, for jobs that try at once: an error comes back as "error: <...>".
func admitOut(mem string, p admitParams) string {
	script := `set -u
source "$1"
if [ -n "${P_OWN:-}" ]; then
  mkdir -p "$SXIR_MEM_DIR/reserve/waiters"
  printf '%s %s %s %s\n' $$ "${P_ARRIVAL:-1001}" "$P_CLASS" "$(mg_lstart $$)" > "$SXIR_MEM_DIR/reserve/waiters/$$"
  printf '%s %s 999999\n' $$ "$P_CLASS" > "$SXIR_MEM_DIR/reserve/barrier.state"
  printf '%s %s\n' $$ "${P_PASSES:-3}" > "$SXIR_MEM_DIR/reserve/barrier.passes"
fi
if [ -n "${P_WAITER:-}" ]; then
  mkdir -p "$SXIR_MEM_DIR/reserve/waiters"
  printf '%s %s %s %s\n' $$ "$P_WAITER" "$P_CLASS" "$(mg_lstart $$)" > "$SXIR_MEM_DIR/reserve/waiters/$$"
fi
[ -z "${P_OLD:-}" ] || mg_train_last=0
mg_time_limit=${P_TLIM:-600} mg_tag=probe mg_plan_class=$P_CLASS mg_res_bytes=$P_RES mg_res_budget=$P_BUDGET mg_cpu_max=$P_MAX mg_cpu_total=$P_TOTAL mg_cpu_at_plan=${P_AT_PLAN:-} mg_res_lrsv=${P_LRSV:-} mg_slot_lane=${P_SLOT_LANE:-} mg_slot_n=${P_SLOT_N:-}
if mg_res_try; then echo "admitted cpu=$mg_cpu"; else echo "refused: $mg_res_why"; fi`
	env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM_BARRIER_BYPASS=") || strings.HasPrefix(kv, "SXIR_TRAIN=")
	})
	env = append(env, "SXIR_MEM_DIR="+mem, "P_CLASS="+p.class, "P_RES="+p.res, "P_BUDGET="+p.budget,
		"P_MAX="+p.max, "P_TOTAL="+p.total)
	if p.ownBarrier {
		env = append(env, "P_OWN=1")
	}
	if p.old {
		env = append(env, "P_OLD=1")
	}
	env = append(env, p.env...)
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if p.old || p.earlier {
		lib, err = filepath.Abs(earlierMemguardLib)
	}
	if err != nil {
		return "error: " + err.Error()
	}
	cmd := childexec.Command("bash", "-c", script, "bash", lib)
	if p.train != "" {
		cmd.Dir = filepath.Join(mem, "agent", "wt", "train-"+p.train)
		if err := os.MkdirAll(cmd.Dir, 0o755); err != nil {
			return "error: " + err.Error()
		}
		env = append(env, "SXIR_AGENT_STATE="+filepath.Join(mem, "agent"), "SXIR_TRAIN="+p.train)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("error: mg_res_try: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// earlierMemguardLib is the copy of hack/memguard-lib.sh before the shadow time of the barrier: it lets a fixed
// number of jobs (SXIR_MEM_BARRIER_BYPASS, default 4) pass the barrier, counted in reserve/barrier.state. Lanes on
// older commits run it beside the current copy, so the tests run it as one of them.
const earlierMemguardLib = "testdata/queue-scripts-14d494b13/memguard-lib.sh"

// hold writes a reservation of a live job with the given threads (reserve/holders/<pid>). The record is dated as
// written longer ago than the longest time limit of a plan, so that the holder, which records no deadline
// (reserve/times/<pid>), has none known: the deadline assumed for it (mg_res_assumed_end) has passed. A test of a
// deadline writes one (holdUntil) or dates the record anew (holdAdmitted).
func hold(t *testing.T, mem, pid, start, bytes, threads, class string) {
	t.Helper()
	holdAdmitted(t, mem, pid, start, bytes, threads, class, time.Now().Add(-9*time.Hour))
}

// holdAdmitted writes a reservation like hold, admitted at the time at: the time its record was written.
func holdAdmitted(t *testing.T, mem, pid, start, bytes, threads, class string, at time.Time) {
	t.Helper()
	d := filepath.Join(mem, "reserve", "holders")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(d, pid)
	write(t, f, pid+" "+bytes+" "+threads+" held "+class+" "+start+"\n", 0o644)
	if err := os.Chtimes(f, at, at); err != nil {
		t.Fatal(err)
	}
}

const gbytes = 1 << 30

// TestReserveGivesTheThreadsThatAreFree checks the CPU share: a job gets its class maximum when that many
// threads are free, the free threads when fewer are, and it is refused below 2 free threads. A heavy job takes no
// thread of the reserve of the light jobs (SXIR_CPU_LIGHT_RESERVE, 2 of 14): the heavy holders and it hold at most
// 12 together; a light job takes threads from the whole budget.
func TestReserveGivesTheThreadsThatAreFree(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	cases := []struct {
		name, held, want string
		max              string
	}{
		{"no holder: the class maximum", "", "admitted cpu=12", "12"},
		{"12 threads free of 14 after 2 held: 10 outside the reserve", "2", "admitted cpu=10", "12"},
		{"10 held: the 2 free threads outside the reserve", "10", "admitted cpu=2", "12"},
		{"12 held: the 2 free threads are the reserve, refused", "12", "refused: the reservations hold 12 of the 14 CPU threads, leaving 0 to heavy jobs besides the 2 kept for light jobs", "12"},
		{"13 held: one thread free is refused", "13", "refused:", "12"},
		{"light maximum of 4 with 10 held: 4 free is the maximum", "10", "admitted cpu=4", "4"},
		{"light maximum of 4 with 12 held: the 2 threads of the reserve", "12", "admitted cpu=2", "4"},
		{"light maximum of 4 with 13 held: one thread free is refused", "13", "refused:", "4"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if c.held != "" {
			hold(t, mem, pid, start, strconv.Itoa(1*gbytes), c.held, "heavy")
		}
		p := base
		p.max = c.max
		if strings.HasPrefix(c.name, "light") {
			p.class = "light"
		}
		got := admit(t, mem, p)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestReserveAdmitsAtPlanOnlyWithThePlannedThreads checks a job planned with SXIR_CPU_AT_PLAN=1 (mg_cpu_at_plan, each
// step of a gate under a step wrapper): it is admitted only with every thread of its plan, and waits, saying why,
// while fewer are free, where a job without it takes the free threads; and it waits as a memory or thread waiter
// does, so that it takes the barrier and gets its threads.
func TestReserveAdmitsAtPlanOnlyWithThePlannedThreads(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), total: "14", env: []string{"P_AT_PLAN=1"}}
	cases := []struct {
		name, held, max, want string
	}{
		{"no holder: the plan", "", "12", "admitted cpu=12"},
		{"2 held: 10 free outside the reserve of a plan of 12 waits", "2", "12", "refused: the reservations hold 2 of the 14 CPU threads, leaving 10 to heavy jobs besides the 2 kept for light jobs (SXIR_CPU_LIGHT_RESERVE), and this job needs at least 12, the threads of its plan (SXIR_CPU_AT_PLAN=1)"},
		{"2 held: the 10 free threads outside the reserve are a plan of 10", "2", "10", "admitted cpu=10"},
		{"3 held: 9 free of a plan of 12 waits", "3", "12", "refused: the reservations hold 3 of the 14 CPU threads, leaving 9 to heavy jobs besides the 2 kept for light jobs (SXIR_CPU_LIGHT_RESERVE), and this job needs at least 12, the threads of its plan (SXIR_CPU_AT_PLAN=1)"},
		{"10 held: 2 free outside the reserve of a plan of 4 waits", "10", "4", "refused:"},
		{"8 held: 4 free outside the reserve is a plan of 4", "8", "4", "admitted cpu=4"},
		{"10 held: 2 free outside the reserve is a plan of 2", "10", "2", "admitted cpu=2"},
		{"12 held: the 2 free threads of the reserve are no heavy plan of 2", "12", "2", "refused:"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if c.held != "" {
			hold(t, mem, pid, start, strconv.Itoa(1*gbytes), c.held, "heavy")
		}
		p := base
		p.max = c.max
		got := admit(t, mem, p)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if strings.HasPrefix(got, "refused:") {
			if _, err := os.Stat(filepath.Join(mem, "reserve", "waiters")); err != nil {
				t.Errorf("%s: the refused job is not recorded as a waiter, so it would not take the barrier: %v", c.name, err)
			}
		}
	}
	// Without SXIR_CPU_AT_PLAN the same job starts with the 9 free threads outside the reserve.
	mem := t.TempDir()
	hold(t, mem, pid, start, strconv.Itoa(1*gbytes), "3", "heavy")
	p := base
	p.max, p.env = "12", nil
	if got := admit(t, mem, p); got != "admitted cpu=9" {
		t.Errorf("a job without SXIR_CPU_AT_PLAN with 9 threads free outside the reserve of 12 planned: got %q, want admitted cpu=9", got)
	}
}

// TestReserveStartsTheBarrierJobWithTheFreeThreads checks the one exception to SXIR_CPU_AT_PLAN: the job first in
// line starts with the threads that are free, and says the share it was admitted with and the time limit that share
// gives it (the plan's over the share), once no job takes the threads that free up while it waits: no job may pass
// it (its passes are used up, or it is a train's), or other heavy jobs wait and none fits in the free threads. It
// takes at least half its plan; a job alone in line waits for its plan, since it holds nobody back. A long holder (another
// step of its gate, with 8 threads) would otherwise leave them idle for its whole run. While a waiter that fits may
// still pass it, it waits for its plan as before; a job that runs alone (a rerun, or a timed run) is never admitted
// below its plan.
func TestReserveStartsTheBarrierJobWithTheFreeThreads(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "6", total: "14", ownBarrier: true}
	waived := "memguard: probe is first in line and no job takes the threads that free up, so it starts with 4 of the 6 threads of its plan (SXIR_CPU_AT_PLAN=1), with a time limit of 900s for that share"
	waits := "refused: the reservations hold 8 of the 14 CPU threads, leaving 4 to heavy jobs besides the 2 kept for light jobs (SXIR_CPU_LIGHT_RESERVE), and this job needs at least 6, the threads of its plan (SXIR_CPU_AT_PLAN=1)"
	cases := []struct {
		name, class, max string
		// next is the threads that a heavy waiter behind the job needs, or "" for none.
		next      string
		env       []string
		want, say string
	}{
		{"passes used up: the 4 free threads", "heavy", "6", "2", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "admitted cpu=4", waived},
		{"passes left, a waiter that fits: waits for the plan", "heavy", "6", "2", []string{"P_AT_PLAN=1"}, waits, ""},
		{"passes left, alone in line: waits for the plan, holding nobody back", "heavy", "6", "", []string{"P_AT_PLAN=1"}, waits, ""},
		{"passes left, a waiter that needs more than is free: none will pass", "heavy", "6", "8", []string{"P_AT_PLAN=1"}, "admitted cpu=4", waived},
		{"a train's job, a waiter that fits: it goes first", "heavy", "6", "2", []string{"P_AT_PLAN=1", "P_ARRIVAL=5"}, "admitted cpu=4", waived},
		{"passes used up, 4 free of a plan of 12: below half the plan, waits", "heavy", "12", "2", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "refused: the reservations hold 8 of the 14 CPU threads, leaving 4 to heavy jobs besides the 2 kept for light jobs (SXIR_CPU_LIGHT_RESERVE), and this job needs at least 6, half the threads of its plan as the first job in line that no job takes threads from (SXIR_CPU_AT_PLAN=1)", ""},
		{"passes used up, 4 free of a plan of 8: half the plan", "heavy", "8", "2", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "admitted cpu=4",
			"memguard: probe is first in line and no job takes the threads that free up, so it starts with 4 of the 8 threads of its plan (SXIR_CPU_AT_PLAN=1), with a time limit of 1200s for that share"},
		{"passes used up, a plan the free threads cover: no word", "heavy", "4", "2", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "admitted cpu=4", ""},
		{"a job without SXIR_CPU_AT_PLAN: the free threads, no word", "heavy", "6", "2", []string{"SXIR_MEM_BARRIER_BYPASS=3"}, "admitted cpu=4", ""},
		{"a rerun that runs alone waits for its plan", "alone", "14", "", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "refused:", ""},
		{"a timed run waits for its plan", "exclusive", "14", "", []string{"P_AT_PLAN=1", "SXIR_MEM_BARRIER_BYPASS=3"}, "refused:", ""},
	}
	for _, c := range cases {
		mem := t.TempDir()
		hold(t, mem, pid, start, strconv.Itoa(1*gbytes), "8", "heavy")
		if c.next != "" {
			wpid, wstart := liveJob(t)
			d := filepath.Join(mem, "reserve")
			for _, sub := range []string{"waiters", "waitcpu", "waitbytes"} {
				if err := os.MkdirAll(filepath.Join(d, sub), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write(t, filepath.Join(d, "waiters", wpid), wpid+" 2000 heavy "+wstart+"\n", 0o644)
			write(t, filepath.Join(d, "waitcpu", wpid), c.next+"\n", 0o644)
			write(t, filepath.Join(d, "waitbytes", wpid), strconv.Itoa(1*gbytes)+"\n", 0o644)
		}
		p := base
		p.class, p.max, p.env = c.class, c.max, c.env
		got := admit(t, mem, p)
		lines := strings.Split(got, "\n")
		if last := lines[len(lines)-1]; !strings.HasPrefix(last, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		said := strings.Join(lines[:len(lines)-1], "\n")
		if said != c.say {
			t.Errorf("%s: said %q, want %q", c.name, said, c.say)
		}
	}
}

// TestReserveWaitsForMemoryAndTakesTheBarrier checks that a job that fits in threads but not in memory waits,
// and that a job that waits first in line takes the barrier, which another job then obeys: with no passes
// allowed (SXIR_MEM_BARRIER_BYPASS=0) even a job that fits waits, and a job that does not fit always waits.
func TestReserveWaitsForMemoryAndTakesTheBarrier(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
	p := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, p); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "GB budget") {
		t.Fatalf("a job over the memory budget: got %q", got)
	}
	b, err := os.ReadFile(filepath.Join(mem, "reserve", "barrier"))
	// The barrier is "<pid> <start>": the refused job's own pid, which is not the holder's.
	if err != nil || len(strings.Fields(string(b))) < 2 || strings.Fields(string(b))[0] == pid {
		t.Fatalf("the refused job takes the barrier: %q, %v", b, err)
	}
	if got, want := barrierCount(mem), strings.Fields(string(b))[0]+" heavy 0"; got != want {
		t.Errorf("the state of the barrier is %q, want %q", got, want)
	}
	// The barrier belongs to a live waiter (the refused job's shell has ended, so its barrier is stale); another
	// job with room for memory must wait behind that barrier.
	waiter, wstart := liveJob(t)
	write(t, filepath.Join(mem, "reserve", "barrier"), waiter+" "+wstart+"\n", 0o644)
	small := admitParams{class: "light", res: strconv.Itoa(gbytes / 2), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
		env: []string{"SXIR_MEM_BARRIER_BYPASS=0"}}
	if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "first in line") {
		t.Errorf("a job behind the barrier: got %q", got)
	}
	big := admitParams{class: "heavy", res: strconv.Itoa(2 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, big); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "does not fit") {
		t.Errorf("a job behind the barrier that does not fit: got %q", got)
	}
	// An exclusive job ignores the barrier but needs the whole budget, which is taken here.
	excl := admitParams{class: "exclusive", res: strconv.Itoa(32 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "14", total: "14"}
	if got := admit(t, mem, excl); !strings.HasPrefix(got, "refused:") {
		t.Errorf("an exclusive job over the held memory: got %q", got)
	}
}

// barrierOf records a live job of the given class as the memory waiter of arrival 1
// (reserve/waiters/<pid>), so that it holds the barrier, as mg_res_try records a job at its first refusal;
// an empty class writes reserve/barrier alone, as an older copy of memguard-lib.sh does.
func barrierOf(t *testing.T, mem, pid, start, class string) {
	t.Helper()
	waiterOf(t, mem, pid, start, class, 1001)
}

// waiterOf records a live job of the given class as a memory waiter of the given arrival; an empty class
// writes reserve/barrier alone, as an older copy of memguard-lib.sh does.
func waiterOf(t *testing.T, mem, pid, start, class string, arrival int) {
	t.Helper()
	if class == "" {
		write(t, filepath.Join(mem, "reserve", "barrier"), pid+" "+start+"\n", 0o644)
		return
	}
	write(t, filepath.Join(mem, "reserve", "waiters", pid), fmt.Sprintf("%s %d %s %s\n", pid, arrival, class, start), 0o644)
	if b, _ := os.ReadFile(filepath.Join(mem, "reserve", "arrival")); len(strings.TrimSpace(string(b))) == 0 || arrival > atoi(strings.TrimSpace(string(b))) {
		write(t, filepath.Join(mem, "reserve", "arrival"), fmt.Sprintf("%d\n", arrival), 0o644)
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// barrierPid reads the pid of reserve/barrier.
func barrierPid(mem string) string {
	b, _ := os.ReadFile(filepath.Join(mem, "reserve", "barrier"))
	if f := strings.Fields(string(b)); len(f) > 0 {
		return f[0]
	}
	return ""
}

// barrierState reads reserve/barrier.state.
func barrierState(mem string) string {
	b, _ := os.ReadFile(filepath.Join(mem, "reserve", "barrier.state"))
	return strings.TrimSpace(string(b))
}

// barrierCount reads the barrier as "<pid> <class> <passes>": its pid and class from reserve/barrier.state, which must
// hold the passes that older copies obey (mg_train_passes), and its passes from reserve/barrier.passes, which must name
// the same pid. Anything else comes back as it is, so that a test that compares it fails.
func barrierCount(mem string) string {
	st := barrierState(mem)
	b, _ := os.ReadFile(filepath.Join(mem, "reserve", "barrier.passes"))
	f, g := strings.Fields(st), strings.Fields(string(b))
	if len(f) != 3 || f[2] != "999999" || len(g) != 2 || g[0] != f[0] {
		return "state " + st + ", passes " + strings.TrimSpace(string(b))
	}
	return f[0] + " " + f[1] + " " + g[1]
}

// TestReserveBoundsThePassesOfTheBarrier checks the cap on the passes: while a live heavy job waits first in line
// for a holder without a deadline (so that its shadow time is not known and backfill passes any job that fits),
// jobs that fit beside the reservations pass it, and reserve/barrier.passes counts the passes for the barrier's
// pid; after SXIR_MEM_BARRIER_BYPASS passes, when it is set, a job that fits waits too. An exclusive job ignores the
// barrier and does not count, a barrier of an older copy (no state of its pid) lets no job pass, and the
// barrier's own job keeps its passes while it waits and passes the barrier on when it reserves.
func TestReserveBoundsThePassesOfTheBarrier(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(4*gbytes), "2", "heavy")
	waiter, wstart := liveJob(t)
	barrierOf(t, mem, waiter, wstart, "heavy")
	// A heavy job: a light one passes a heavy barrier in the reserve of the light jobs without counting
	// (TestReserveLetsLightJobsPassAHeavyBarrierInTheReserve).
	small := admitParams{class: "heavy", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
		env: []string{"SXIR_MEM_BARRIER_BYPASS=4"}}
	for i := 1; i <= 4; i++ {
		if got := admit(t, mem, small); !strings.HasPrefix(got, "admitted") {
			t.Fatalf("pass %d of a job that fits: got %q", i, got)
		}
		if got, want := barrierCount(mem), waiter+" heavy "+strconv.Itoa(i); got != want {
			t.Errorf("after pass %d the state is %q, want %q", i, got, want)
		}
	}
	if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "passed it already") {
		t.Errorf("a fifth job that fits: got %q", got)
	}
	// A job that does not fit waits and does not count.
	huge := admitParams{class: "heavy", res: strconv.Itoa(30 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, huge); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "does not fit") {
		t.Errorf("a job that does not fit: got %q", got)
	}
	if got, want := barrierCount(mem), waiter+" heavy 4"; got != want {
		t.Errorf("the state after refusals is %q, want %q", got, want)
	}
	// A larger limit lets the next job pass and count.
	more := small
	more.env = []string{"SXIR_MEM_BARRIER_BYPASS=5"}
	if got := admit(t, mem, more); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job under SXIR_MEM_BARRIER_BYPASS=5: got %q", got)
	}
	if got, want := barrierCount(mem), waiter+" heavy 5"; got != want {
		t.Errorf("the state after a fifth pass is %q, want %q", got, want)
	}
	// An exclusive job ignores the barrier and does not count.
	excl := admitParams{class: "exclusive", res: strconv.Itoa(16 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, excl); !strings.HasPrefix(got, "admitted") {
		t.Errorf("an exclusive job that fits: got %q", got)
	}
	if got, want := barrierCount(mem), waiter+" heavy 5"; got != want {
		t.Errorf("the state after an exclusive job is %q, want %q", got, want)
	}
	// A barrier that an older copy wrote (no state and no waiter record of its pid) holds even before the
	// oldest waiter, and lets no job pass.
	waiter2, wstart2 := liveJob(t)
	write(t, filepath.Join(mem, "reserve", "barrier"), waiter2+" "+wstart2+"\n", 0o644)
	if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "first in line") {
		t.Errorf("a job behind a barrier without its state: got %q", got)
	}

	// The barrier's own job keeps the barrier and its passes while it waits, and when it reserves, no waiter
	// is left and both go.
	own := t.TempDir()
	hold(t, own, pid, start, strconv.Itoa(30*gbytes), "2", "heavy")
	self := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14", ownBarrier: true}
	if got := admit(t, own, self); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "GB budget") {
		t.Errorf("the barrier's own job over the budget: got %q", got)
	}
	if got, bp := barrierCount(own), barrierPid(own); bp == "" || got != bp+" heavy 3" {
		t.Errorf("the barrier's own job changed the state: %q (barrier %q)", got, bp)
	}
	fits := self
	fits.res = strconv.Itoa(1 * gbytes)
	if got := admit(t, own, fits); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the barrier's own job that fits: got %q", got)
	}
	for _, f := range []string{"barrier", "barrier.state", "barrier.passes"} {
		if _, err := os.Stat(filepath.Join(own, "reserve", f)); !os.IsNotExist(err) {
			t.Errorf("reserve/%s stays after the barrier's job reserved: %v", f, err)
		}
	}
}

// TestReserveLetsNoJobPassABarrierThatRunsAlone checks that the barrier of a job that must run alone (a rerun
// alone, or a timed run) lets no job pass, however few passed it, and that a job that takes the barrier
// records its class with no passes.
func TestReserveLetsNoJobPassABarrierThatRunsAlone(t *testing.T) {
	pid, start := liveJob(t)
	small := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
	for _, class := range []string{"alone", "exclusive"} {
		mem := t.TempDir()
		hold(t, mem, pid, start, strconv.Itoa(4*gbytes), "2", "heavy")
		waiter, wstart := liveJob(t)
		barrierOf(t, mem, waiter, wstart, class)
		if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "must run alone") {
			t.Errorf("a job behind the barrier of a %s job: got %q", class, got)
		}
		if got, want := barrierCount(mem), waiter+" "+class+" 0"; got != want {
			t.Errorf("the state of a %s barrier after a refusal is %q, want %q", class, got, want)
		}
	}
	for _, class := range []string{"heavy", "light", "alone", "exclusive"} {
		mem := t.TempDir()
		hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
		p := admitParams{class: class, res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
		if got := admit(t, mem, p); !strings.HasPrefix(got, "refused:") {
			t.Fatalf("a %s job over the budget: got %q", class, got)
		}
		b, _ := os.ReadFile(filepath.Join(mem, "reserve", "barrier"))
		f := strings.Fields(string(b))
		if len(f) < 2 {
			t.Fatalf("a refused %s job takes no barrier: %q", class, b)
		}
		if got, want := barrierCount(mem), f[0]+" "+class+" 0"; got != want {
			t.Errorf("the state of the barrier of a %s job is %q, want %q", class, got, want)
		}
	}
}

// TestReserveCountsConcurrentPassesExactly checks that jobs that try at once pass a barrier no more often than
// SXIR_MEM_BARRIER_BYPASS allows when it is set: the reservation lock orders them, and the count is exact.
func TestReserveCountsConcurrentPassesExactly(t *testing.T) {
	mem := t.TempDir()
	// The barrier's job needs the memory of a holder without a deadline, so that no shadow time holds the jobs back.
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy")
	waiter, wstart := liveJob(t)
	barrierOf(t, mem, waiter, wstart, "heavy")
	p := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "2", total: "40",
		env: []string{"SXIR_MEM_BARRIER_BYPASS=4"}}
	const jobs = 10
	results := make(chan string, jobs)
	for range jobs {
		go func() { results <- admitOut(mem, p) }()
	}
	admitted := 0
	for range jobs {
		got := <-results
		switch {
		case strings.HasPrefix(got, "admitted"):
			admitted++
		case strings.HasPrefix(got, "refused:") && strings.Contains(got, "passed it already"):
		default:
			t.Errorf("a concurrent job: got %q", got)
		}
	}
	if admitted != 4 {
		t.Errorf("%d of %d concurrent jobs passed the barrier, want 4", admitted, jobs)
	}
	if got, want := barrierCount(mem), waiter+" heavy 4"; got != want {
		t.Errorf("the state after concurrent passes is %q, want %q", got, want)
	}
}

// TestReserveOrdersTheWaitersOfEveryQueueByArrival checks the one order of the memory waiters: the oldest
// live waiter holds the barrier, whichever queue it came from and however seldom it polls; a later job that
// is refused takes the next arrival and does not take the barrier; when the oldest waiter goes, the next one
// holds the barrier with no passes; and a job that reserves leaves the order.
func TestReserveOrdersTheWaitersOfEveryQueueByArrival(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
	first, fstart := liveJob(t) // a benchlock.sh job that polls seldom
	waiterOf(t, mem, first, fstart, "heavy", 1007)
	big := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, big); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "first in line") {
		t.Errorf("a later job: got %q", got)
	}
	if got := barrierPid(mem); got != first {
		t.Errorf("the barrier is %q after a later job was refused, want the first waiter %s", got, first)
	}
	if got, want := barrierCount(mem), first+" heavy 0"; got != want {
		t.Errorf("the state is %q, want %q", got, want)
	}
	// The refused job took the next arrival.
	w, _ := filepath.Glob(filepath.Join(mem, "reserve", "waiters", "*"))
	later := ""
	for _, f := range w {
		if b, _ := os.ReadFile(f); strings.Fields(string(b))[0] != first {
			later = strings.Fields(string(b))[0]
			if got := strings.Fields(string(b))[1]; got != "1008" {
				t.Errorf("the later job's arrival is %s, want 1008", got)
			}
		}
	}
	if later == "" {
		t.Fatalf("the refused job is not a waiter: %v", w)
	}
	// A live later waiter, and the first one leaves: the later one holds the barrier with no passes.
	second, sstart := liveJob(t)
	waiterOf(t, mem, second, sstart, "light", 1009)
	write(t, filepath.Join(mem, "reserve", "barrier.state"), first+" heavy 2\n", 0o644)
	if err := os.Remove(filepath.Join(mem, "reserve", "waiters", first)); err != nil {
		t.Fatal(err)
	}
	if got := admit(t, mem, big); !strings.HasPrefix(got, "refused:") {
		t.Errorf("a job after the first waiter left: got %q", got)
	}
	if got := barrierPid(mem); got != second {
		t.Errorf("the barrier is %q, want the next live waiter %s (the refused job of arrival 1008 has ended)", got, second)
	}
	if got, want := barrierCount(mem), second+" light 0"; got != want {
		t.Errorf("the state of the next barrier is %q, want %q", got, want)
	}
	// The holder goes; the next live waiter's own job reserves and leaves no barrier behind.
	own := t.TempDir()
	self := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14", ownBarrier: true}
	if got := admit(t, own, self); !strings.HasPrefix(got, "admitted") {
		t.Errorf("the barrier's job that fits: got %q", got)
	}
	for _, f := range []string{"barrier", "barrier.state"} {
		if _, err := os.Stat(filepath.Join(own, "reserve", f)); !os.IsNotExist(err) {
			t.Errorf("reserve/%s stays after the last waiter reserved: %v", f, err)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(own, "reserve", "waiters", "*")); len(m) != 0 {
		t.Errorf("the waiter that reserved stays in the order: %v", m)
	}
}

// TestReserveObeysABarrierOfAnOlderCopy checks a barrier that an older copy of memguard-lib.sh wrote: a live
// pid in reserve/barrier with no state and no waiter record of its own. A job that fits waits behind it and
// does not pass it, and the barrier stays as it is for its job to remove.
func TestReserveObeysABarrierOfAnOlderCopy(t *testing.T) {
	mem := t.TempDir()
	old, ostart := liveJob(t)
	barrierOf(t, mem, old, ostart, "")
	small := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
	for i := 0; i < 2; i++ {
		if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "first in line") {
			t.Errorf("try %d of a job that fits behind an older copy's barrier: got %q", i+1, got)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(mem, "reserve", "barrier")); strings.TrimSpace(string(b)) != old+" "+ostart {
		t.Errorf("the older copy's barrier changed: %q", b)
	}
	if got := barrierState(mem); got != "" {
		t.Errorf("a state was written beside the older copy's barrier: %q", got)
	}
}

// TestReserveNumbersArrivalsAfterTheLiveWaiters checks that a lost or damaged reserve/arrival does not let a
// new waiter jump ahead: its arrival comes after every live waiter's.
func TestReserveNumbersArrivalsAfterTheLiveWaiters(t *testing.T) {
	for _, arrival := range []string{"", "x\n", "2\n"} {
		mem := t.TempDir()
		pid, start := liveJob(t)
		hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
		w, wstart := liveJob(t)
		waiterOf(t, mem, w, wstart, "heavy", 1041)
		f := filepath.Join(mem, "reserve", "arrival")
		if arrival == "" {
			_ = os.Remove(f)
		} else {
			write(t, f, arrival, 0o644)
		}
		big := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
		if got := admit(t, mem, big); !strings.HasPrefix(got, "refused:") {
			t.Fatalf("arrival %q: a job over the budget: got %q", arrival, got)
		}
		if got := barrierPid(mem); got != w {
			t.Errorf("arrival %q: the barrier is %q, want the live waiter %s", arrival, got, w)
		}
		if b, _ := os.ReadFile(f); strings.TrimSpace(string(b)) != "1042" {
			t.Errorf("arrival %q: the counter is %q, want 1042", arrival, b)
		}
	}
}

// TestReserveDropsAZombieWaiter checks that a waiter that ended and is not yet reaped (a zombie) leaves the
// order: it holds no barrier, and a job that fits reserves without passing it.
func TestReserveDropsAZombieWaiter(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	z := exec.Command("sleep", "0.3")
	if err := z.Start(); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(z.Process.Pid)
	out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	waiterOf(t, mem, pid, strings.TrimSpace(string(out)), "heavy", 1001)
	// The child ends and stays a zombie until Wait.
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		st, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		if strings.HasPrefix(strings.TrimSpace(string(st)), "Z") {
			break
		}
		if time.Since(begin) > 10*time.Second {
			t.Fatalf("the child never became a zombie: %q", st)
		}
	}
	t.Cleanup(func() { _ = z.Wait() })
	small := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
		env: []string{"SXIR_MEM_BARRIER_BYPASS=0"}}
	if got := admit(t, mem, small); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job behind a zombie waiter: got %q", got)
	}
	if _, err := os.Stat(filepath.Join(mem, "reserve", "waiters", pid)); !os.IsNotExist(err) {
		t.Errorf("the zombie stays a waiter: %v", err)
	}
	if got := barrierPid(mem); got != "" {
		t.Errorf("the barrier is %q after the zombie left", got)
	}
}

// TestReserveSkipsAStoppedWaiter checks that a stopped waiter (SIGSTOP) is out of the order while it stays
// stopped: it holds no barrier, and a job that fits reserves without passing it, though no pass is left;
// its record stays, and once it runs again it holds the barrier from its old place.
func TestReserveSkipsAStoppedWaiter(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	w := exec.Command("sleep", "60")
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Process.Kill(); _ = w.Wait() })
	pid := strconv.Itoa(w.Process.Pid)
	out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	waiterOf(t, mem, pid, strings.TrimSpace(string(out)), "heavy", 1001)
	stat := func() string {
		st, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		return strings.TrimSpace(string(st))
	}
	if err := w.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); !strings.HasPrefix(stat(), "T"); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatalf("the waiter never stopped: %q", stat())
		}
	}
	small := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14",
		env: []string{"SXIR_MEM_BARRIER_BYPASS=0"}}
	if got := admit(t, mem, small); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a job behind a stopped waiter: got %q", got)
	}
	if _, err := os.Stat(filepath.Join(mem, "reserve", "waiters", pid)); err != nil {
		t.Errorf("the stopped waiter lost its record: %v", err)
	}
	if got := barrierPid(mem); got != "" {
		t.Errorf("the barrier is %q while its waiter is stopped", got)
	}
	// Running again, the waiter holds the barrier, and no job passes it without a pass left.
	if err := w.Process.Signal(syscall.SIGCONT); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); strings.HasPrefix(stat(), "T"); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatalf("the waiter never continued: %q", stat())
		}
	}
	if got := admit(t, mem, small); strings.HasPrefix(got, "admitted") {
		t.Errorf("a job passed the barrier of a waiter that runs again, with no pass left: got %q", got)
	}
	if got := barrierPid(mem); got != pid {
		t.Errorf("the barrier is %q, want the waiter %s that runs again", got, pid)
	}
}

// TestReserveRemovesDeadAndReusedHolders checks that a holder whose process ended, or whose pid now belongs to
// a process that started at another time, does not hold memory or threads.
func TestReserveRemovesDeadAndReusedHolders(t *testing.T) {
	pid, _ := liveJob(t)
	cases := []struct {
		name, holderPid, holderStart string
	}{
		{"dead holder", deadJob(t), "Mon Jan  1 00:00:00 2001"},
		{"pid reused by a process that started at another time", pid, "Mon Jan  1 00:00:00 2001"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		hold(t, mem, c.holderPid, c.holderStart, strconv.Itoa(32*gbytes), "14", "heavy")
		p := admitParams{class: "heavy", res: strconv.Itoa(32 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
		if got := admit(t, mem, p); !strings.HasPrefix(got, "admitted cpu=12") {
			t.Errorf("%s: the job after it: got %q, want the whole budget and 12 threads", c.name, got)
		}
		if _, err := os.Stat(filepath.Join(mem, "reserve", "holders", c.holderPid)); !os.IsNotExist(err) {
			t.Errorf("%s: its holder file stays: %v", c.name, err)
		}
	}
}

// TestReserveRemovesStaleBarriers checks that a barrier of a dead job, or of a process that started at another
// time, is removed rather than making the queue wait for a job that is gone.
func TestReserveRemovesStaleBarriers(t *testing.T) {
	pid, _ := liveJob(t)
	cases := []struct {
		name, barrierPid, barrierStart string
	}{
		{"barrier of a dead job", deadJob(t), "x"},
		{"barrier of a reused pid", pid, "Mon Jan  1 00:00:00 2001"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if err := os.MkdirAll(filepath.Join(mem, "reserve"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(mem, "reserve", "barrier"), c.barrierPid+" "+c.barrierStart+"\n", 0o644)
		p := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
		if got := admit(t, mem, p); !strings.HasPrefix(got, "admitted cpu=4") {
			t.Errorf("%s: got %q, want admitted", c.name, got)
		}
		if _, err := os.Stat(filepath.Join(mem, "reserve", "barrier")); !os.IsNotExist(err) {
			t.Errorf("%s: the barrier stays: %v", c.name, err)
		}
	}
}

// TestRefuseDecidesFromTheWordsBeforeQueuing checks mg_refuse_env_words: a go command that names GOMAXPROCS
// or -p is refused, whatever the load; a go command with -parallel, and any other program, such as mkdir -p,
// passes unread.
func TestRefuseDecidesFromTheWordsBeforeQueuing(t *testing.T) {
	needTools(t)
	cases := []struct {
		name string
		argv []string
		pass bool
	}{
		{"mkdir -p passes", []string{"mkdir", "-p", "/x"}, true},
		{"go test -parallel passes", []string{"go", "test", "-parallel", "8", "./x"}, true},
		{"go test -p is refused", []string{"go", "test", "-p", "2", "./x"}, false},
		{"go test -p=2 is refused", []string{"go", "test", "-p=2", "./x"}, false},
		{"env GOMAXPROCS before go is refused", []string{"env", "GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"nice and env before go, GOMAXPROCS refused", []string{"nice", "-n", "15", "env", "GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"GOMAXPROCS assignment before go is refused", []string{"GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"a shell string is not inspected", []string{"zsh", "-f", "-c", "go test -p 2 ./x"}, true},
		{"-p after -args belongs to the test binary", []string{"go", "test", "./x", "-args", "-p", "3"}, true},
		{"GOFLAGS word before go is refused", []string{"GOFLAGS=-x", "go", "test", "./x"}, false},
		{"env GOFLAGS before go is refused", []string{"env", "GOFLAGS=-x", "go", "test", "./x"}, false},
	}
	for _, c := range cases {
		script := `source "$1"; shift; mg_refuse_env_words "$@" && echo passed`
		args := append([]string{"-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")}, c.argv...)
		out, err := runIn(t, ".", inheritedEnv(), "bash", args...)
		passed := err == nil && strings.Contains(out, "passed")
		if passed != c.pass {
			t.Errorf("%s: passed=%v (err %v): %s", c.name, passed, err, out)
		}
		if !c.pass && (err == nil || err.(*exec.ExitError).ExitCode() != 2) {
			t.Errorf("%s: want exit 2, got %v", c.name, err)
		}
	}
}

// TestQueueScriptsRefuseBeforeQueuing checks that the queue scripts refuse a go command that names GOMAXPROCS
// or -p with exit 2 and a reason, and that they run a command with other words, such as mkdir -p.
func TestQueueScriptsRefuseBeforeQueuing(t *testing.T) {
	needTools(t)
	cases := []struct {
		name   string
		script string
		args   []string
		want   string
	}{
		{"testslot GOMAXPROCS word", "testslot.sh", []string{"env", "GOMAXPROCS=4", "go", "test"}, "GOMAXPROCS"},
		{"benchlock GOMAXPROCS word", "benchlock.sh", []string{"m", "env", "GOMAXPROCS=4", "go", "test"}, "GOMAXPROCS"},
		{"testslot go -p", "testslot.sh", []string{"go", "test", "-p", "2"}, "-p"},
		{"benchlock go -p", "benchlock.sh", []string{"m", "go", "test", "-p", "2"}, "-p"},
		{"benchlock empty owner tag", "benchlock.sh", []string{"", "bash", "-c", "true"}, "tag is empty"},
	}
	for _, c := range cases {
		state := t.TempDir()
		env := append(scriptEnv(t, state), "TESTSLOT_N=1", "BENCHLOCK_CLASS=shared")
		args := append([]string{scriptPath(t, c.script)}, c.args...)
		out, err := runIn(t, ".", env, "bash", args...)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s: want a refusal naming %q, got err=%v: %s", c.name, c.want, err, out)
		}
		if err != nil && err.(*exec.ExitError).ExitCode() != 2 {
			t.Errorf("%s: want exit 2, got %v", c.name, err)
		}
	}
	// mkdir -p is not a go command: the queue runs it.
	state := t.TempDir()
	dir := filepath.Join(t.TempDir(), "made", "deep")
	env := append(scriptEnv(t, state), "TESTSLOT_N=1")
	if out, err := runIn(t, ".", env, "bash", scriptPath(t, "testslot.sh"), "mkdir", "-p", dir); err != nil {
		t.Fatalf("testslot.sh mkdir -p: %v: %s", err, out)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("testslot.sh did not run mkdir -p: %v", err)
	}
}

// TestRerunAfterAReservationStop checks how a job that its reservation stopped reruns (hack/memguard-lib.sh
// mg_rerun_how): shared, reserving the peak with the margin of a known command, while that is less than the
// whole budget, from the larger of the history's peak and the bytes it passed; and alone when the reservation
// of that peak reaches the whole budget.
func TestRerunAfterAReservationStop(t *testing.T) {
	needTools(t)
	const gib = 1 << 30
	const key = "go test ./internal/x"
	known := planMargin
	cases := []struct {
		name          string
		history       int // the peak in the history after the stop, 0 for none
		passed        int // the reservation the job passed
		class         string
		wantClass     string
		wantBytes     int
		wantSaysAlone bool
	}{
		{"a peak well below the budget", 6 * gib, 4 * gib, "heavy", "shared", known(6 * gib), false},
		{"the bytes passed above the history", 1 * gib, 4 * gib, "heavy", "shared", known(4 * gib), false},
		{"a light job", 2 * gib, 1 * gib, "light", "shared", known(2 * gib), false},
		{"just below the budget", 24 * gib, 20 * gib, "heavy", "shared", known(24 * gib), false},
		{"a peak whose margin reaches the budget", 25 * gib, 20 * gib, "heavy", "alone", 32 * gib, true},
		{"a peak above the budget", 40 * gib, 20 * gib, "heavy", "alone", 32 * gib, true},
		// With a memory reserve of the light jobs of 4 GiB, a heavy job reserves at most 28 GiB shared: a peak whose
		// margin reaches that reruns alone; a light job may still reserve up to the whole budget shared.
		{"reserve: a peak below the heavy most", 20 * gib, 16 * gib, "heavy", "shared", known(20 * gib), false},
		{"reserve: a peak whose margin reaches the heavy most", 24 * gib, 20 * gib, "heavy", "alone", 28 * gib, true},
		{"reserve: a light job above the heavy most", 22 * gib, 20 * gib, "light", "shared", known(22 * gib), false},
	}
	script := `set -u
source "$1"
mg_job=probe mg_key=$P_KEY mg_plan_class=$P_CLASS mg_res_bytes=$P_PASSED mg_res_budget=$P_BUDGET mg_cpu_total=14 mg_cap_gb=x
mg_rerun_how
echo "class=$mg_rerun_class bytes=$mg_rerun_bytes"`
	for _, c := range cases {
		mem := t.TempDir()
		if c.history != 0 {
			write(t, filepath.Join(mem, "reserve", "history", historyName(key)), fmt.Sprintf("%d %s\n", c.history, key), 0o644)
		}
		env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv)
		})
		reserve := "0"
		if strings.HasPrefix(c.name, "reserve: ") {
			reserve = "4"
		}
		env = append(env, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
			"SXIR_MEM_LIGHT_RESERVE_GB="+reserve,
			"P_KEY="+key, "P_CLASS="+c.class, fmt.Sprintf("P_PASSED=%d", c.passed), fmt.Sprintf("P_BUDGET=%d", 32*gib))
		out, err := runIn(t, ".", env, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
		if err != nil {
			t.Fatalf("%s: mg_rerun_how: %v: %s", c.name, err, out)
		}
		want := fmt.Sprintf("class=%s bytes=%d", c.wantClass, c.wantBytes)
		if !strings.Contains(out, want) {
			t.Errorf("%s: got %q, want %q", c.name, out, want)
		}
		if says := strings.Contains(out, "reruns alone"); says != c.wantSaysAlone || !c.wantSaysAlone && !strings.Contains(out, "reruns shared") {
			t.Errorf("%s: the message does not say how the job reruns: %s", c.name, out)
		}
	}
}

// TestReserveServesALandingTrainFirst checks the order of a train's jobs (SXIR_TRAIN): a train's job that does not
// fit takes the barrier from a job that waited before it, the next train's job comes after the first, and a job of no
// train comes after every waiter, also when reserve/arrival starts anew.
func TestReserveServesALandingTrainFirst(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
	lane, lstart := liveJob(t)
	waiterOf(t, mem, lane, lstart, "heavy", 1007)
	big := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	train := big
	train.train = "t"
	// refused runs one job that does not fit, and returns its pid (the job has ended) and its arrival.
	refused := func(mem string, p admitParams) (string, string) {
		t.Helper()
		if got := admit(t, mem, p); !strings.HasPrefix(got, "refused:") {
			t.Fatalf("a job over the budget: got %q", got)
		}
		files, _ := filepath.Glob(filepath.Join(mem, "reserve", "waiters", "*"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			w := strings.Fields(string(b))
			if !processLives(w[0]) {
				return w[0], w[1]
			}
		}
		t.Fatalf("the refused job left no waiter record: %v", files)
		return "", ""
	}
	p, arrival := refused(mem, train)
	if arrival != "1" {
		t.Errorf("the train's arrival is %s, want 1", arrival)
	}
	if got := barrierPid(mem); got != p {
		t.Errorf("the barrier is %q, want the train's job %s before the lane's %s", got, p, lane)
	}
	first, fstart := liveJob(t)
	waiterOf(t, mem, first, fstart, "light", 1)
	if _, arrival := refused(mem, train); arrival != "2" {
		t.Errorf("the second train's arrival is %s, want 2", arrival)
	}
	if got := barrierPid(mem); got != first {
		t.Errorf("the barrier is %q, want the first train's job %s", got, first)
	}
	if _, arrival := refused(mem, big); arrival != "1008" {
		t.Errorf("the arrival of a job of no train is %s, want 1008", arrival)
	}
	// SXIR_TRAIN outside the train's worktree changes nothing.
	lanes := big
	lanes.env = []string{"SXIR_TRAIN=t", "SXIR_AGENT_STATE=" + filepath.Join(mem, "agent")}
	if _, arrival := refused(mem, lanes); arrival != "1009" {
		t.Errorf("the arrival of a lane's job with SXIR_TRAIN is %s, want 1009", arrival)
	}
	fresh := t.TempDir()
	hold(t, fresh, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
	if _, arrival := refused(fresh, big); arrival != "1000" {
		t.Errorf("the first arrival of a fresh ledger is %s, want 1000", arrival)
	}
}

// TestReserveLetsNoLanePassATrain checks that no job passes the barrier of a landing train's job while it waits for a
// holder without a deadline (no shadow time is known, so no pass is known not to delay it), whether the job that
// looks knows trains or is one of an older copy (admitParams.old), and that a copy that knows them restores the passes
// that an older one reset; a train's job that fits passes a lane's barrier, however often it was passed. With a
// shadow time, jobs pass a train's job by the backfill rule (TestReserveBackfillsPastATrain).
func TestReserveLetsNoLanePassATrain(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(20*gbytes), "2", "heavy")
	train, tstart := liveJob(t)
	waiterOf(t, mem, train, tstart, "heavy", 1)
	small := admitParams{class: "heavy", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
	old := small
	old.old = true
	// The first look of a job that knows trains gives the train's barrier its passes.
	for _, p := range []admitParams{small, old, small, old} {
		if got := admit(t, mem, p); !strings.HasPrefix(got, "refused:") {
			t.Errorf("a job that fits (older copy %v) passed the train's job: %q", p.old, got)
		}
		if got, want := barrierState(mem), train+" heavy 999999"; got != want {
			t.Errorf("the state is %q, want %q", got, want)
		}
	}
	// An older copy hands the barrier to the train with no pass counted; the next look restores it.
	write(t, filepath.Join(mem, "reserve", "barrier.state"), train+" heavy 0\n", 0o644)
	if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "landing train") {
		t.Errorf("a job that fits after the reset: %q", got)
	}
	if got := admit(t, mem, old); !strings.HasPrefix(got, "refused:") {
		t.Errorf("an older copy's job that fits after the passes were restored: %q", got)
	}

	lanes := t.TempDir()
	lane, lstart := liveJob(t)
	waiterOf(t, lanes, lane, lstart, "heavy", 1007)
	write(t, filepath.Join(lanes, "reserve", "barrier.state"), lane+" heavy 999999\n", 0o644)
	write(t, filepath.Join(lanes, "reserve", "barrier.passes"), lane+" 4\n", 0o644)
	capped := small
	capped.env = []string{"SXIR_MEM_BARRIER_BYPASS=4"}
	if got := admit(t, lanes, capped); !strings.HasPrefix(got, "refused:") {
		t.Errorf("a lane's job past the passes of the barrier: %q", got)
	}
	fits := small
	fits.train = "t"
	if got := admit(t, lanes, fits); !strings.HasPrefix(got, "admitted") {
		t.Errorf("a train's job that fits beside a lane's barrier: %q", got)
	}
	if got, want := barrierCount(lanes), lane+" heavy 4"; got != want {
		t.Errorf("the state of the lane's barrier is %q, want %q", got, want)
	}
}

// TestTrainWaiterRestoresItsBarrier checks mg_barrier_wait: a train's waiting job restores the passes of its barrier
// within its second of waiting, when an older copy reset them.
func TestTrainWaiterRestoresItsBarrier(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	wt := filepath.Join(mem, "agent", "wt", "train-t")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	const script = `set -u
source "$1"
d=$SXIR_MEM_DIR/reserve
mkdir -p "$d/waiters"
printf '%s 1 heavy %s\n' $$ "$(mg_lstart $$)" > "$d/waiters/$$"
printf '%s heavy 0\n' $$ > "$d/barrier.state"
mg_barrier_wait
read -r _ _ n < "$d/barrier.state"; echo "passes=$n"`
	env := append(scriptEnv(t, filepath.Join(mem, "agent")), "SXIR_MEM_DIR="+mem, "SXIR_TRAIN=t")
	if out, err := runIn(t, wt, env, "bash", "-c", script, "bash", lib); err != nil || !strings.Contains(out, "passes=999999") {
		t.Errorf("the train's job did not restore its passes: %v\n%s", err, out)
	}
}

// processLives reports whether the process pid still runs.
func processLives(pid string) bool {
	n, err := strconv.Atoi(pid)
	return err == nil && syscall.Kill(n, 0) == nil
}
