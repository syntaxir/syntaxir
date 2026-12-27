package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A heavy test slot job waits for memory without the slot, and once it is first in line it holds the room:
// a light job that would fit beside the holder arrives after it and waits behind it, and the heavy job runs
// first when the holder is gone. The holder is a fake: a live process with the reservation record that
// memguard-lib.sh reads (reserve/holders/<pid>), so that the test needs no long job. The test allows no
// passes of the barrier (SXIR_MEM_BARRIER_BYPASS=0), so that the order is strict; the bounded passes are
// checked by TestReserveBoundsThePassesOfTheBarrier.
func TestHeavySlotJobHoldsTheRoomAgainstALightJobWhileItWaitsForMemory(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_BARRIER_BYPASS=0")
	run := t.TempDir()
	work := filepath.Join(run, "work.sh")
	write(t, work, "#!/usr/bin/env bash\necho \"start $2\" >> \"$1/events\"\nsleep 0.2\necho \"end $2\" >> \"$1/events\"\n", 0o755)

	// The fake holder reserves 4 GiB and 2 threads: a heavy job (the whole budget) does not fit beside it,
	// a light one (4 GiB by default) does.
	holder := exec.Command("sleep", "300")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _, _ = holder.Process.Wait() })
	reserve := filepath.Join(state, "mem", "reserve")
	if err := os.MkdirAll(filepath.Join(reserve, "holders"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(reserve, "holders", fmt.Sprint(holder.Process.Pid)), fmt.Sprintf("%d 4294967296 2 fake shared\n", holder.Process.Pid), 0o644)

	start := func(tag string, extra ...string) *exec.Cmd {
		c := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, tag)
		c.Env = append(slices.Clone(env), extra...)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		return c
	}
	heavy := start("heavy", "SXIR_MEM_CLASS=heavy")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(reserve, "barrier")); err == nil {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the heavy job never took the barrier")
		}
	}
	light := start("light", "SXIR_MEM_CLASS=light")
	time.Sleep(1500 * time.Millisecond)
	if ev := jobEvents(t, run); slices.Contains(ev, "start light") || slices.Contains(ev, "start heavy") {
		t.Fatalf("a job ran while the holder reserved the room the heavy job waits for: %v", ev)
	}
	// The holder is gone: the heavy job runs first, then the light one.
	_ = holder.Process.Kill()
	_, _ = holder.Process.Wait()
	if code := jobWait(t, heavy); code != 0 {
		t.Fatalf("the heavy job exited %d", code)
	}
	if code := jobWait(t, light); code != 0 {
		t.Fatalf("the light job exited %d", code)
	}
	ev := jobEvents(t, run)
	if slices.Index(ev, "end heavy") < 0 || slices.Index(ev, "end heavy") > slices.Index(ev, "start light") {
		t.Errorf("the light job passed the heavy job that was first in line: %v", ev)
	}
	if left, _ := filepath.Glob(filepath.Join(reserve, "holders", "[0-9]*")); len(left) != 0 {
		t.Errorf("reservations stay after the jobs ended: %v", left)
	}
	if _, err := os.Stat(filepath.Join(reserve, "barrier")); err == nil {
		t.Errorf("the barrier stays after the heavy job ran")
	}
}

// A heavy test slot job that waits first in line lets at most SXIR_MEM_BARRIER_BYPASS light jobs that fit
// beside the holder pass it, end to end through testslot.sh: the first four run to their end while it waits,
// the fifth waits behind it, queue-status.sh shows the passes, and when the holder is gone the heavy job runs
// before the fifth. The holder is a fake, as in TestHeavySlotJobHoldsTheRoomAgainstALightJobWhileItWaitsForMemory.
// The fake has no deadline, so the heavy job has no shadow time, and the light jobs share its lane (the light lane
// is off): with one test slot, the slot rule would hold every light job back, since each would take the only slot
// that the heavy job needs (TestReserveBackfillKeepsTheHeadsSlotWithoutAShadowTime). Two slots leave it one, so that only the
// count of passes decides.
func TestLightJobsPassAWaitingHeavyJobAtMostTheBypassLimit(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=2", "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_BARRIER_BYPASS=4")
	run := t.TempDir()
	work := filepath.Join(run, "work.sh")
	// The work sleeps 0.2 s, or its third argument: the heavy job runs long enough for its watch to measure a
	// peak, which goes to its history.
	write(t, work, "#!/usr/bin/env bash\necho \"start $2\" >> \"$1/events\"\nsleep \"${3:-0.2}\"\necho \"end $2\" >> \"$1/events\"\n", 0o755)
	holder := exec.Command("sleep", "300")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _, _ = holder.Process.Wait() })
	reserve := filepath.Join(state, "mem", "reserve")
	if err := os.MkdirAll(filepath.Join(reserve, "holders"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(reserve, "holders", fmt.Sprint(holder.Process.Pid)), fmt.Sprintf("%d 4294967296 2 fake shared\n", holder.Process.Pid), 0o644)

	start := func(tag string, extra ...string) *exec.Cmd {
		args := []string{scriptPath(t, "testslot.sh"), work, run, tag}
		if tag == "heavy" {
			args = append(args, "2")
		}
		c := exec.Command("bash", args...)
		c.Env = append(slices.Clone(env), extra...)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		return c
	}
	heavy := start("heavy", "SXIR_MEM_CLASS=heavy")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(reserve, "barrier")); err == nil {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the heavy job never took the barrier")
		}
	}
	for i := 1; i <= 4; i++ {
		tag := fmt.Sprintf("light%d", i)
		if code := jobWait(t, start(tag, "SXIR_MEM_CLASS=light")); code != 0 {
			t.Fatalf("%s exited %d", tag, code)
		}
		if ev := jobEvents(t, run); !slices.Contains(ev, "end "+tag) {
			t.Fatalf("%s did not run past the waiting heavy job: %v", tag, ev)
		}
	}
	fifth := start("light5", "SXIR_MEM_CLASS=light")
	time.Sleep(1500 * time.Millisecond)
	if ev := jobEvents(t, run); slices.Contains(ev, "start light5") || slices.Contains(ev, "start heavy") {
		t.Fatalf("a job ran after four passed the waiting heavy job: %v", ev)
	}
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if !strings.Contains(out, "heavy, passed by 4 jobs of at most 4") {
		t.Errorf("queue-status.sh does not show the four passes of the barrier:\n%s", out)
	}
	_ = holder.Process.Kill()
	_, _ = holder.Process.Wait()
	if code := jobWait(t, heavy); code != 0 {
		t.Fatalf("the heavy job exited %d", code)
	}
	if code := jobWait(t, fifth); code != 0 {
		t.Fatalf("the fifth light job exited %d", code)
	}
	ev := jobEvents(t, run)
	if slices.Index(ev, "end heavy") < 0 || slices.Index(ev, "end heavy") > slices.Index(ev, "start light5") {
		t.Errorf("the fifth light job passed the heavy job: %v", ev)
	}
	for _, f := range []string{"barrier", "barrier.state"} {
		if _, err := os.Stat(filepath.Join(reserve, f)); err == nil {
			t.Errorf("reserve/%s stays after the heavy job ran", f)
		}
	}
	// The peaks went into the history with the class of their command: the heavy job's at least (the light
	// jobs may end before their watch measures).
	hist, _ := filepath.Glob(filepath.Join(reserve, "history", "*"))
	heavyClass := false
	for _, h := range hist {
		b, _ := os.ReadFile(h)
		l := strings.Split(string(b), "\n")
		if len(l) < 2 || (l[1] != "class light" && l[1] != "class heavy") {
			t.Errorf("the history %s has no class of its command: %q", filepath.Base(h), b)
		}
		if len(l) >= 2 && strings.HasSuffix(l[0], " heavy 2") && l[1] == "class heavy" {
			heavyClass = true
		}
	}
	if !heavyClass {
		t.Errorf("no history of the heavy job with its class: %v", hist)
	}
}

// The memory waiters of both queues are served in the order of their arrival: a benchlock.sh shared job that
// polls seldom and was refused before a later test slot job gets the barrier when the job ahead of it
// reserves, and runs before the later test slot job, which polls every second. Before one order across the
// queues, the test slot job, refused first after the barrier went, took it and starved the shared queue.
func TestASharedJobThatArrivedFirstRunsBeforeALaterTestSlotJob(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_BARRIER_BYPASS=0")
	run := t.TempDir()
	work := filepath.Join(run, "work.sh")
	write(t, work, "#!/usr/bin/env bash\necho \"start $2\" >> \"$1/events\"\nsleep 0.2\necho \"end $2\" >> \"$1/events\"\n", 0o755)
	holder := exec.Command("sleep", "300")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _, _ = holder.Process.Wait() })
	reserve := filepath.Join(state, "mem", "reserve")
	if err := os.MkdirAll(filepath.Join(reserve, "holders"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(reserve, "holders", fmt.Sprint(holder.Process.Pid)), fmt.Sprintf("%d 4294967296 2 fake shared\n", holder.Process.Pid), 0o644)
	started := func(c *exec.Cmd) *exec.Cmd {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		return c
	}
	slot := func(tag string) *exec.Cmd {
		c := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, tag)
		c.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=heavy")
		return started(c)
	}
	waiters := func(n int) {
		t.Helper()
		for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
			if m, _ := filepath.Glob(filepath.Join(reserve, "waiters", "[0-9]*")); len(m) >= n {
				return
			}
			if time.Since(begin) > 30*time.Second {
				t.Fatalf("fewer than %d memory waiters", n)
			}
		}
	}
	barrier := func() string {
		b, _ := os.ReadFile(filepath.Join(reserve, "barrier"))
		if f := strings.Fields(string(b)); len(f) > 0 {
			return f[0]
		}
		return ""
	}
	t1 := slot("t1")
	waiters(1)
	shared := exec.Command("bash", scriptPath(t, "benchlock.sh"), "b", work, run, "b")
	shared.Env = append(slices.Clone(env), "BENCHLOCK_CLASS=shared", "BENCHLOCK_POLL=4", "SXIR_MEM_CLASS=heavy")
	started(shared)
	waiters(2)
	if got := barrier(); got != fmt.Sprint(t1.Process.Pid) {
		t.Errorf("the barrier is %q, want the first test slot job %d", got, t1.Process.Pid)
	}
	t2 := slot("t2")
	time.Sleep(1500 * time.Millisecond)
	_ = holder.Process.Kill()
	_, _ = holder.Process.Wait()
	for _, c := range []*exec.Cmd{t1, shared, t2} {
		if code := jobWait(t, c); code != 0 {
			t.Fatalf("a job exited %d: %v", code, jobEvents(t, run))
		}
	}
	ev := jobEvents(t, run)
	if i, j, k := slices.Index(ev, "end t1"), slices.Index(ev, "end b"), slices.Index(ev, "start t2"); i < 0 || j < 0 || k < 0 || i > j || j > k {
		t.Errorf("the order is not t1, the shared job, t2: %v", ev)
	}
}

// jobWait waits up to a minute for a started command and returns its exit status.
func jobWait(t *testing.T, c *exec.Cmd) int {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return 0
	case <-time.After(time.Minute):
		_ = c.Process.Kill()
		t.Fatal("a job never ended")
		return -1
	}
}

// jobEvents reads the start and end events of the work command, in order.
func jobEvents(t *testing.T, run string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(run, "events"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Two shared parts of one gate wait in benchlock.sh: the part that is the barrier (the oldest memory waiter,
// which does not fit beside a holder) is queued after the other part (the integrator moved that part ahead
// with start=, as a stall admission or a rerun can order them too), which fits but may not pass the barrier
// (SXIR_MEM_BARRIER_BYPASS=0). The refused part must not hold its queue turn: with one shared slot, a
// refused part that still ranked would keep the barrier's part from ever trying its reservation, and the two
// would wait on each other with the holder gone and the budget free. The stall backstop is off, so that it
// cannot hide the cycle.
func TestARefusedSharedJobDoesNotHoldTheTurnOfTheBarrier(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_BARRIER_BYPASS=0",
		"BENCHLOCK_CLASS=shared", "BENCHLOCK_SHARED=1", "BENCHLOCK_POLL=1", "BENCHLOCK_STALL=100000", "SXIR_MEM_CLASS=heavy")
	run := t.TempDir()
	work := filepath.Join(run, "work.sh")
	write(t, work, "#!/usr/bin/env bash\necho \"start $2\" >> \"$1/events\"\nsleep 0.2\necho \"end $2\" >> \"$1/events\"\n", 0o755)
	holder := exec.Command("sleep", "300")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _, _ = holder.Process.Wait() })
	reserve := filepath.Join(state, "mem", "reserve")
	if err := os.MkdirAll(filepath.Join(reserve, "holders"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(reserve, "holders", fmt.Sprint(holder.Process.Pid)), fmt.Sprintf("%d 4294967296 2 fake shared\n", holder.Process.Pid), 0o644)
	part := func(tag, gb string) *exec.Cmd {
		c := exec.Command("bash", scriptPath(t, "benchlock.sh"), tag, work, run, tag)
		c.Env = append(slices.Clone(env), "SXIR_MEM_RESERVE_GB="+gb)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		return c
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for begin := time.Now(); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Since(begin) > 30*time.Second {
				t.Fatalf("%s never happened: %v", what, jobEvents(t, run))
			}
		}
	}
	waiter := func(c *exec.Cmd) func() bool {
		return func() bool {
			_, err := os.Stat(filepath.Join(reserve, "waiters", fmt.Sprint(c.Process.Pid)))
			return err == nil
		}
	}
	big := part("g.test-long-print", "30")
	waitFor("the big part's refusal", waiter(big))
	small := part("g.test-long", "1")
	rec := filepath.Join(state, "runs", fmt.Sprintf("g.test-long.%d", small.Process.Pid))
	waitFor("the small part's record", func() bool { _, err := os.Stat(rec); return err == nil })
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	moved := regexp.MustCompile(`start=\S+`).ReplaceAllString(string(b), "start=2000-01-01T00:00:00")
	write(t, rec, moved, 0o644)
	waitFor("the small part's refusal at the barrier", waiter(small))
	_ = holder.Process.Kill()
	_, _ = holder.Process.Wait()
	for _, c := range []*exec.Cmd{big, small} {
		if code := jobWait(t, c); code != 0 {
			t.Fatalf("a part exited %d: %v", code, jobEvents(t, run))
		}
	}
	ev := jobEvents(t, run)
	if i, j := slices.Index(ev, "end g.test-long-print"), slices.Index(ev, "start g.test-long"); i < 0 || j < 0 || i > j {
		t.Errorf("the barrier's part does not run before the part that it refused: %v", ev)
	}
}

// TestQueueStatusTellsATrainsBarrierByItsArrival checks how queue-status.sh names the barrier that a current copy of
// memguard-lib.sh writes: reserve/barrier.state holds mg_train_passes passes for every barrier, for the older copies,
// so a barrier is a landing train's only when its job's arrival is a train's (up to mg_train_last), and the passes of
// any other barrier are those of reserve/barrier.passes; with no such file it was written by an earlier copy.
func TestQueueStatusTellsATrainsBarrierByItsArrival(t *testing.T) {
	needTools(t)
	lib := scriptPath(t, "lib.sh")
	for _, c := range []struct {
		name    string
		arrival int
		passes  string // reserve/barrier.passes, none when empty
		want    string
		train   bool // the waiter's line names a train
	}{
		{name: "lane", arrival: 7973, passes: "1", want: "heavy, passed by 1 jobs that could not delay it past its shadow time"},
		{name: "lane without passes", arrival: 7973, want: "heavy, written by an earlier copy of the scripts: no job passes it until a current one looks"},
		{name: "train", arrival: 3, passes: "0", want: "heavy, a landing train: no job passes it", train: true},
		{name: "last train arrival", arrival: 999, passes: "0", want: "heavy, a landing train: no job passes it", train: true},
		{name: "first lane arrival", arrival: 1000, passes: "0", want: "heavy, passed by 0 jobs"},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			env := scriptEnv(t, state)
			reserve := filepath.Join(state, "mem", "reserve")
			if err := os.MkdirAll(filepath.Join(reserve, "waiters"), 0o755); err != nil {
				t.Fatal(err)
			}
			job := exec.Command("sleep", "300")
			if err := job.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = job.Process.Kill(); _ = job.Wait() })
			pid := fmt.Sprint(job.Process.Pid)
			start := strings.TrimSpace(mustRun(t, ".", env, "bash", "-c", `source "$1"; sxir_lstart "$2"`, "_", lib, pid))
			write(t, filepath.Join(reserve, "waiters", pid), fmt.Sprintf("%s %d heavy %s\n", pid, c.arrival, start), 0o644)
			write(t, filepath.Join(reserve, "barrier"), pid+" "+start+"\n", 0o644)
			write(t, filepath.Join(reserve, "barrier.state"), pid+" heavy 999999\n", 0o644)
			if c.passes != "" {
				write(t, filepath.Join(reserve, "barrier.passes"), pid+" "+c.passes+"\n", 0o644)
			}
			out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
			if !strings.Contains(out, "  barrier: pid "+pid+", the first job in line for room (live), "+c.want) {
				t.Errorf("queue-status.sh does not name the barrier %q:\n%s", c.want, out)
			}
			waiter := fmt.Sprintf("  memory waiter: arrival %d, pid %s ", c.arrival, pid)
			if c.train {
				waiter = fmt.Sprintf("  memory waiter: arrival %d (a landing train), pid %s ", c.arrival, pid)
			}
			if !strings.Contains(out, waiter) {
				t.Errorf("queue-status.sh does not show the waiter as %q:\n%s", waiter, out)
			}
		})
	}
}
