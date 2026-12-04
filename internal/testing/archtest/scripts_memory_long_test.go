//go:build sxir_long

package archtest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The memory budget of the queue scripts (lib.sh, hack/memguard.sh).

// heavyEnv is scriptEnv with heavy jobs, which take the memory lease.
func heavyEnv(t *testing.T, state string) []string {
	return append(scriptEnv(t, state), "SXIR_MEM_CLASS=heavy")
}

// Heavy jobs run one at a time whatever their class: two shared jobs, though K lets them run
// together, and a test slot job beside a shared job.
func TestQueueScriptsMemoryLease(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	a := benchlockClass(t, env, "shared", "a", work, run, "a")
	b := benchlockClass(t, env, "shared", "b", work, run, "b")
	waitConcurrency(t, "two heavy shared jobs", run, 2, 1, a, b)

	work, run = overlapWork(t)
	s := startQueued(t, env, run, scriptPath(t, "benchlock.sh"), "s", work, run, "s")
	slot := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "t")
	slot.Env = env
	if err := slot.Start(); err != nil {
		t.Fatal(err)
	}
	waitConcurrency(t, "a heavy test slot job beside a heavy shared job", run, 2, 1, s, slot)
	if left, _ := filepath.Glob(filepath.Join(state, "mem", "lease", "holder")); len(left) != 0 {
		t.Errorf("the lease is still held after the jobs ended")
	}
}

// A heavy test slot job waits for the memory lease with nothing held: a long job that holds the lease
// leaves the slot to a light job, and the heavy job runs after the lease is free. The heavy job is
// listed by queue-status.sh while it waits.
func TestHeavySlotJobWaitsForTheLeaseWithoutTheSlot(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	h := benchlockClass(t, append(env, "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			_ = h.Process.Kill()
			t.Fatal("the lease holder did not start")
		}
	}
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = env
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(state, "slots", "leasewait", "*")); len(m) == 1 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			_ = heavy.Process.Kill()
			_ = h.Process.Kill()
			t.Fatal("the heavy slot job never waited for the lease")
		}
	}
	if held, _ := filepath.Glob(filepath.Join(state, "slots", "[0-9]*")); len(held) != 0 {
		t.Errorf("the waiting heavy job holds a slot: %v", held)
	}
	if out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh")); !strings.Contains(out, "waiting for the memory lease to be idle") {
		t.Errorf("queue-status.sh does not list the waiting heavy job:\n%s", out)
	}
	// A light job takes the free slot while the lease is held.
	light := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "light", "0")
	light.Env = append(env, "SXIR_MEM_CLASS=light")
	if err := light.Run(); err != nil {
		t.Fatalf("the light job did not run beside the lease holder: %v", err)
	}
	ev := events(t, run)
	if j := strings.Join(ev, " "); !strings.Contains(j, "end light") || strings.Contains(j, "end h") {
		t.Errorf("the light job did not finish while the lease was held: %v", ev)
	}
	if strings.Contains(strings.Join(ev, " "), "start heavy") {
		t.Errorf("the heavy job ran while the lease was held: %v", ev)
	}
	write(t, hold, "", 0o644)
	if err := h.Wait(); err != nil {
		t.Fatalf("the lease holder: %v", err)
	}
	if err := heavy.Wait(); err != nil {
		t.Fatalf("the heavy job: %v", err)
	}
	if !before(events(t, run), "end h", "start heavy") {
		t.Errorf("the heavy job did not start after the lease holder ended: %v", events(t, run))
	}
	if left, _ := filepath.Glob(filepath.Join(state, "slots", "leasewait", "*")); len(left) != 0 {
		t.Errorf("the wait marker stays: %v", left)
	}
}

// waitEvent returns once the work commands' event log has the event, and fails after a timeout.
func waitWorkEvent(t *testing.T, run, event string, kill ...*exec.Cmd) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 40*time.Second; time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(run, "events"))
		if slices.Contains(strings.Split(string(b), "\n"), event) {
			return
		}
	}
	for _, c := range kill {
		_ = c.Process.Kill()
	}
	t.Fatalf("the event %q never came", event)
}

// waitMemwait returns once the benchlock.sh job of the tag waits for the memory lease.
func waitMemwait(t *testing.T, state, tag string) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		m, _ := filepath.Glob(filepath.Join(state, "runs", tag+".*"))
		for _, f := range m {
			if b, _ := os.ReadFile(f); strings.HasPrefix(string(b), "state=memwait") {
				return
			}
		}
	}
	t.Fatalf("%s never waited for the memory lease", tag)
}

// startHolder starts a shared benchlock.sh job h that holds the memory lease until hold exists.
func startHolder(t *testing.T, env []string, work, run, hold string) *exec.Cmd {
	t.Helper()
	h := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	waitWorkEvent(t, run, "start h", h)
	return h
}

// A heavy test slot job keeps its place in the lease's order: lease waiters that arrive after it do
// not pass it, however many there are, and it runs first when the lease is released.
func TestHeavySlotJobKeepsItsPlaceInTheLeaseOrder(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	// The holder and the three stream jobs all pass the class lock, so each of them can wait for the lease.
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=4", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	h := startHolder(t, env, work, run, hold)
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = env
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(state, "mem", "lease", "queue", "*")); len(m) == 1 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the heavy job took no ticket")
		}
	}
	// A stream of lease waiters behind it.
	var stream []*exec.Cmd
	for _, tag := range []string{"w1", "w2", "w3"} {
		stream = append(stream, benchlockClass(t, env, "shared", tag, work, run, tag))
		waitMemwait(t, state, tag)
	}
	write(t, hold, "", 0o644)
	for _, c := range append([]*exec.Cmd{h, heavy}, stream...) {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d", code)
		}
	}
	ev := events(t, run)
	for _, w := range []string{"start w1", "start w2", "start w3"} {
		if !before(ev, "start heavy", w) {
			t.Errorf("%s came before the heavy job that was queued ahead of it: %v", w, ev)
		}
	}
}

// A heavy test slot job that finds the slot busy at its turn yields: the lease waiter behind it runs
// meanwhile, the heavy job holds nothing while it waits, and it runs when the slot is free again.
func TestHeavySlotJobYieldsTheTurnWhileTheSlotIsBusy(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	hold, holdLight := filepath.Join(run, "hold"), filepath.Join(run, "holdlight")
	h := startHolder(t, env, work, run, hold)
	// A light job holds the only slot until holdLight exists.
	light := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "light", "0")
	light.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=light", "WORK_HOLD="+holdLight)
	if err := light.Start(); err != nil {
		t.Fatal(err)
	}
	waitWorkEvent(t, run, "start light", light, h)
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = env
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(state, "mem", "lease", "queue", "*")); len(m) == 1 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the heavy job took no ticket")
		}
	}
	w := benchlockClass(t, env, "shared", "w1", work, run, "w1")
	waitMemwait(t, state, "w1")
	write(t, hold, "", 0o644)
	// The heavy job has its turn, finds the slot busy and yields; w1 takes the lease.
	waitWorkEvent(t, run, "end w1", heavy, light, w)
	if b, _ := os.ReadFile(filepath.Join(run, "events")); strings.Contains(string(b), "start heavy") {
		t.Errorf("the heavy job ran while the light job held the slot:\n%s", b)
	}
	write(t, holdLight, "", 0o644)
	for _, c := range []*exec.Cmd{h, light, w, heavy} {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d", code)
		}
	}
	if !before(events(t, run), "end w1", "start heavy") {
		t.Errorf("the heavy job did not run after w1: %v", events(t, run))
	}
}

// A job that waits for the memory lease is in state memwait; benchstop.sh stops it, and it leaves
// no record in the lease queue.
func TestBenchstopStopsAMemoryWaiter(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=3")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	// Both jobs are shared, so that only the lease, not the class lock, holds the second back.
	h := benchlockClass(t, append(env, "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			_ = h.Process.Kill()
			t.Fatal("the holder did not start")
		}
	}
	w := benchlockClass(t, env, "shared", "w", work, run, "w")
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		m, _ := filepath.Glob(filepath.Join(state, "runs", "w.*"))
		if len(m) == 1 {
			if b, _ := os.ReadFile(m[0]); strings.HasPrefix(string(b), "state=memwait") {
				break
			}
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the second heavy job never waited for the memory lease")
		}
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "w")
	if code := waitExit(t, w); code != 143 {
		t.Errorf("the stopped waiter exited %d, want 143", code)
	}
	write(t, hold, "", 0o644)
	if err := h.Wait(); err != nil {
		t.Fatalf("the holder: %v", err)
	}
	if q, _ := filepath.Glob(filepath.Join(state, "mem", "lease", "queue", "*")); len(q) != 0 {
		t.Errorf("the lease queue keeps %v", q)
	}
	if ev := events(t, run); strings.Contains(strings.Join(ev, " "), "start w") {
		t.Errorf("the stopped waiter ran: %v", ev)
	}
}

// A job that passes the budget is stopped by the watch, and one whose test binary memguard stopped
// fails: both exit 76 with the reason as the last line of their output, and the stop is in
// events.log.
func TestQueueScriptsMemoryStop(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	hog := `perl -e '$x = "a" x 400_000_000; sleep 20'`
	for _, c := range []struct{ name, script, cmd, reason string }{
		{"watch", "benchlock.sh", hog, "stopped by the memory watch"},
		{"watch", "testslot.sh", hog, "stopped by the memory watch"},
		// The job runs the hog as go test -exec runs a test binary, through memguard's -exec link,
		// which GOFLAGS holds as "-exec=LINK -p=N", and fails as go test fails then.
		{"exec", "benchlock.sh", `link=${GOFLAGS##*-exec=}; link=${link%% *}; "$link" ` + hog + `; exit 1`, "memguard stopped a test binary"},
	} {
		state := t.TempDir()
		mem := t.TempDir()
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=0.125", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1")
		args := []string{scriptPath(t, c.script)}
		if c.script == "benchlock.sh" {
			args = append(args, "m")
		}
		if c.name == "exec" {
			// The watch samples at the start and then after the binary's guard has stopped it.
			env = append(env, "SXIR_MEM_WATCH_MS=5000")
		}
		args = append(args, "bash", "-c", c.cmd)
		out, err := runIn(t, ".", env, "bash", args...)
		if e := (*exec.ExitError)(nil); !errors.As(err, &e) || e.ExitCode() != 76 {
			t.Errorf("%s in %s: %v, want exit 76:\n%s", c.name, c.script, err, out)
			continue
		}
		lines := strings.Split(strings.TrimSpace(out), "\n")
		if last := lines[len(lines)-1]; !strings.Contains(last, c.reason) || !strings.Contains(out, "memory budget exceeded") {
			t.Errorf("%s in %s: the last line %q does not give the reason %q:\n%s", c.name, c.script, last, c.reason, out)
		}
		if ev, _ := os.ReadFile(filepath.Join(mem, "events.log")); !strings.Contains(string(ev), "memory budget exceeded") {
			t.Errorf("%s in %s: events.log %q", c.name, c.script, ev)
		}
	}
}
