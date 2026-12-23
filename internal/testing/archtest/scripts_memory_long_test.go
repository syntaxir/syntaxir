//go:build sxir_long

package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The memory budget of the queue scripts (lib.sh, hack/memguard-lib.sh): every job reserves memory
// before it runs, and runs beside the others while the reservations fit.

// heavyEnv is scriptEnv with heavy jobs: a command without a history reserves the whole budget.
func heavyEnv(t *testing.T, state string) []string {
	return append(scriptEnv(t, state), "SXIR_MEM_CLASS=heavy")
}

// reserveDir is the reservation directory of the memory directory mem.
func reserveDir(mem string) string { return filepath.Join(mem, "reserve") }

// reservations returns the tags of the live reservations (reserve/holders), one per holder.
func reservations(t *testing.T, mem string) []string {
	t.Helper()
	var tags []string
	m, _ := filepath.Glob(filepath.Join(reserveDir(mem), "holders", "[0-9]*"))
	for _, f := range m {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if fields := strings.Fields(string(b)); len(fields) >= 4 {
			tags = append(tags, fields[3])
		}
	}
	return tags
}

// waitPath returns once path exists and fails after a timeout, killing the commands.
func waitPath(t *testing.T, what, path string, kill ...*exec.Cmd) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
	}
	for _, c := range kill {
		_ = c.Process.Kill()
	}
	t.Fatalf("%s never came (%s)", what, path)
}

// waitWorkEvent returns once the work commands' event log has the event, and fails after a timeout.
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

// startHolder starts a shared benchlock.sh job h that runs until hold exists.
func startHolder(t *testing.T, env []string, work, run, hold string) *exec.Cmd {
	t.Helper()
	h := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	waitWorkEvent(t, run, "start h", h)
	return h
}

// Light jobs reserve SXIR_MEM_LIGHT_GB each and run together while the reservations fit. A heavy job
// reserves the whole budget, so it runs only after both light jobs ended.
func TestQueueScriptsReservationsRunTogether(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1", "WORK_RENDEZVOUS=2")
	work, run := overlapWork(t)
	a := benchlockClass(t, env, "shared", "a", work, run, "a")
	b := benchlockClass(t, env, "shared", "b", work, run, "b")
	waitWorkEvent(t, run, "start a", a)
	waitWorkEvent(t, run, "start b", b)
	heavy := benchlockClass(t, append(slices.Clone(env), "SXIR_MEM_CLASS=heavy", "WORK_RENDEZVOUS="), "shared", "h", work, run, "h")
	waitConcurrency(t, "two light jobs and a heavy one", run, 3, 2, a, b, heavy)
	ev := events(t, run)
	for _, l := range []string{"end a", "end b"} {
		if !before(ev, l, "start h") {
			t.Errorf("the heavy job started before %s: %v", l, ev)
		}
	}
	if left := reservations(t, filepath.Join(state, "mem")); len(left) != 0 {
		t.Errorf("reservations are still held after the jobs ended: %v", left)
	}
}

// A heavy test slot job waits for memory with nothing held: it takes no slot while it waits, and once it is
// first in line it takes the barrier, so a light job that would fit beside the holder does not pass it when
// no passes are allowed (SXIR_MEM_BARRIER_BYPASS=0; the bounded passes are checked by
// TestReserveBoundsThePassesOfTheBarrier). queue-status.sh shows the holder's reservation and the barrier.
func TestHeavySlotJobWaitsForMemoryWithoutTheSlot(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1", "SXIR_MEM_BARRIER_BYPASS=0")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	h := startHolder(t, env, work, run, hold)
	heavyEnvs := append(slices.Clone(env), "SXIR_MEM_CLASS=heavy")
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = heavyEnvs
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	waitPath(t, "the barrier of the heavy job", filepath.Join(reserveDir(mem), "barrier"), heavy, h)
	// The barrier is written inside the reservation attempt, just before the job gives its slot back: allow
	// that moment, and fail only when the slot stays held.
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		held, _ := filepath.Glob(filepath.Join(state, "slots", "[0-9]*"))
		if len(held) == 0 {
			break
		}
		if time.Since(begin) > 3*time.Second {
			t.Errorf("the waiting heavy job holds a slot: %v", held)
			break
		}
	}
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if !strings.Contains(out, "barrier:") || !strings.Contains(out, "reserved h ") {
		t.Errorf("queue-status.sh does not show the reservation of the holder and the barrier:\n%s", out)
	}
	// A light job would fit beside the holder, but the heavy job is first in line: it waits behind the barrier.
	light := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "light", "0")
	light.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=light")
	if err := light.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if strings.Contains(strings.Join(events(t, run), " "), "start light") {
		t.Errorf("the light job passed the heavy job that is first in line: %v", events(t, run))
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{h, heavy, light} {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d: %v", code, events(t, run))
		}
	}
	ev := events(t, run)
	if !before(ev, "end h", "start heavy") || !before(ev, "start heavy", "start light") {
		t.Errorf("the order is not holder, heavy, light: %v", ev)
	}
	if _, err := os.Stat(filepath.Join(reserveDir(mem), "barrier")); err == nil {
		t.Errorf("the barrier stays after the heavy job ran")
	}
}

// A heavy test slot job keeps its place in the memory order: jobs that arrive after it do not pass it while
// it waits for the holder, however many there are when no passes are allowed (SXIR_MEM_BARRIER_BYPASS=0), and
// it runs first when the holder ends.
func TestHeavySlotJobKeepsItsPlaceInTheMemoryOrder(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=4", "TESTSLOT_N=1", "SXIR_MEM_BARRIER_BYPASS=0")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	h := startHolder(t, env, work, run, hold)
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=heavy")
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	waitPath(t, "the barrier of the heavy job", filepath.Join(reserveDir(mem), "barrier"), heavy, h)
	var stream []*exec.Cmd
	for _, tag := range []string{"w1", "w2", "w3"} {
		stream = append(stream, benchlockClass(t, env, "shared", tag, work, run, tag))
		waitQueued(t, state, tag)
	}
	time.Sleep(1500 * time.Millisecond)
	if j := strings.Join(events(t, run), " "); strings.Contains(j, "start w") {
		t.Errorf("a light job passed the heavy job that is first in line: %v", events(t, run))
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

// A heavy test slot job that finds the slot busy at its turn holds nothing: a shared job that fits beside
// the slot's job runs meanwhile, and the heavy job runs once the slot and the memory are free.
func TestHeavySlotJobYieldsTheTurnWhileTheSlotIsBusy(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	holdLight := filepath.Join(run, "holdlight")
	// A light job holds the only slot until holdLight exists.
	light := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "light", "0")
	light.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=light", "WORK_HOLD="+holdLight)
	if err := light.Start(); err != nil {
		t.Fatal(err)
	}
	waitWorkEvent(t, run, "start light", light)
	heavy := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "heavy", "0")
	heavy.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=heavy")
	if err := heavy.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	w := benchlockClass(t, env, "shared", "w1", work, run, "w1")
	// The heavy job finds the slot busy and yields; w1 fits beside the light job and runs.
	waitWorkEvent(t, run, "end w1", heavy, light, w)
	if strings.Contains(strings.Join(events(t, run), " "), "start heavy") {
		t.Errorf("the heavy job ran while the light job held the slot: %v", events(t, run))
	}
	write(t, holdLight, "", 0o644)
	for _, c := range []*exec.Cmd{light, w, heavy} {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d", code)
		}
	}
	if !before(events(t, run), "end w1", "start heavy") {
		t.Errorf("the heavy job did not run after w1: %v", events(t, run))
	}
}

// A job that waits for memory holds nothing: benchstop.sh stops it, and it leaves no reservation and no barrier.
func TestBenchstopStopsAMemoryWaiter(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(heavyEnv(t, state), "BENCHLOCK_SHARED=3")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	// The holder reserves the whole budget, so the second heavy job waits for memory.
	h := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	waitWorkEvent(t, run, "start h", h)
	w := benchlockClass(t, env, "shared", "w", work, run, "w")
	waitPath(t, "the barrier of the second job", filepath.Join(reserveDir(mem), "barrier"), w, h)
	mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "w")
	if code := waitExit(t, w); code != 143 {
		t.Errorf("the stopped waiter exited %d, want 143", code)
	}
	if _, err := os.Stat(filepath.Join(reserveDir(mem), "barrier")); err == nil {
		t.Errorf("the barrier of the stopped waiter stays")
	}
	write(t, hold, "", 0o644)
	if err := h.Wait(); err != nil {
		t.Fatalf("the holder: %v", err)
	}
	if left := reservations(t, mem); len(left) != 0 {
		t.Errorf("reservations stay after the jobs ended: %v", left)
	}
	if ev := events(t, run); strings.Contains(strings.Join(ev, " "), "start w") {
		t.Errorf("the stopped waiter ran: %v", ev)
	}
}

// benchstop.sh stops a testslot.sh job by the name testslot.<pid>, waiting or running: the wrapper ends with
// 143, the waiter's record, the slot and the reservation are given back, and the command's group is stopped. A
// name whose pid is no testslot job is left alone, and so is a job of another worktree unless --any is given.
func TestBenchstopStopsATestslotJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "BENCHSTOP_WAIT=20")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	a := startQueued(t, append(slices.Clone(env), "WORK_HOLD="+hold), run, scriptPath(t, "testslot.sh"), work, run, "a", "0")
	b := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "b", "0")
	b.Env = env
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	waitGlob(t, "the waiter's record", filepath.Join(state, "slots", "queue", "*."+strconv.Itoa(b.Process.Pid)), a, b)
	// A stop that does not end a wrapper fails the test rather than hang it.
	guard := time.AfterFunc(90*time.Second, func() {
		t.Error("a testslot job was still running 90 s after the test started; killing it")
		_ = a.Process.Kill()
		_ = b.Process.Kill()
	})
	defer guard.Stop()

	out := mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", os.Getpid()))
	if !strings.Contains(out, "no live testslot job") {
		t.Errorf("benchstop.sh of a pid that is no testslot job:\n%s", out)
	}
	// From outside the job's worktree, the stop is refused and the job keeps waiting.
	elsewhere := t.TempDir()
	if out, err := runIn(t, elsewhere, env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", b.Process.Pid)); exitCode(err) != 3 || !strings.Contains(out, "--any") {
		t.Errorf("benchstop.sh of another worktree's job: %v, want exit 3 naming --any:\n%s", err, out)
	}
	if syscall.Kill(b.Process.Pid, 0) != nil {
		t.Fatal("benchstop.sh from another worktree stopped the waiter")
	}
	out = mustRun(t, elsewhere, env, "bash", scriptPath(t, "benchstop.sh"), "--any", fmt.Sprintf("testslot.%d", b.Process.Pid))
	if code := waitExit(t, b); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped waiter exited %d, want 143:\n%s", code, out)
	}
	if m, _ := filepath.Glob(filepath.Join(state, "slots", "queue", "*."+strconv.Itoa(b.Process.Pid))); len(m) != 0 {
		t.Errorf("the stopped waiter's record stays: %v", m)
	}

	out = mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", a.Process.Pid))
	if code := waitExit(t, a); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped job exited %d, want 143:\n%s", code, out)
	}
	if left := reservations(t, mem); len(left) != 0 {
		t.Errorf("the stopped job's reservation stays: %v", left)
	}
	if held, _ := filepath.Glob(filepath.Join(state, "slots", "[0-9]*", "pid")); len(held) != 0 {
		t.Errorf("the stopped job's slot stays: %v", held)
	}
	m, _ := filepath.Glob(filepath.Join(run, "live.*"))
	for _, f := range m {
		pid, _ := strconv.Atoi(strings.TrimPrefix(filepath.Ext(f), "."))
		if pid > 0 && syscall.Kill(pid, 0) == nil {
			t.Errorf("the stopped job's command %d still runs", pid)
		}
	}
	ev := strings.Join(events(t, run), " ")
	if strings.Contains(ev, "end a") || strings.Contains(ev, "start b") {
		t.Errorf("events %q: the stopped job ended on its own, or the stopped waiter ran", ev)
	}
}

// benchstop.sh stops a testslot.sh job that runs inside a reserved job (SXIR_MEM_RESERVED from its outer wrapper)
// by its test slot alone: such a job holds no reservation of its own and has left the queue, so the slot's start
// record ("<pid> <start>") is the only record that gives its start time.
func TestBenchstopStopsANestedTestslotJobBySlot(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "BENCHSTOP_WAIT=20")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	nested := append(slices.Clone(env), "WORK_HOLD="+hold, fmt.Sprintf("SXIR_MEM_RESERVED=outer %d", os.Getpid()))
	a := startQueued(t, nested, run, scriptPath(t, "testslot.sh"), work, run, "a", "0")
	guard := time.AfterFunc(60*time.Second, func() {
		t.Error("the nested testslot job was still running 60 s after the test started; killing it")
		_ = a.Process.Kill()
	})
	defer guard.Stop()
	pid := strconv.Itoa(a.Process.Pid)
	slot := ""
	for begin := time.Now(); slot == "" && time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		m, _ := filepath.Glob(filepath.Join(state, "slots", "[0-9]*", "pid"))
		for _, f := range m {
			if b, _ := os.ReadFile(f); strings.TrimSpace(string(b)) == pid {
				slot = filepath.Dir(f)
			}
		}
	}
	if slot == "" {
		t.Fatal("the nested job holds no test slot")
	}
	if b, _ := os.ReadFile(slot + ".start"); !strings.HasPrefix(string(b), pid+" ") {
		t.Fatalf("the slot's start record %q does not name the job's pid first", b)
	}
	if left := reservations(t, mem); len(left) != 0 {
		t.Fatalf("the nested job holds a reservation of its own: %v", left)
	}
	if m, _ := filepath.Glob(filepath.Join(state, "slots", "queue", "*."+pid)); len(m) != 0 {
		t.Fatalf("the nested job still has a queue record: %v", m)
	}
	out := mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "testslot."+pid)
	if code := waitExit(t, a); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped nested job exited %d, want 143:\n%s", code, out)
	}
	if held, _ := filepath.Glob(filepath.Join(state, "slots", "[0-9]*", "pid")); len(held) != 0 {
		t.Errorf("the stopped job's slot stays: %v", held)
	}
}

// benchstop.sh stops a light testslot.sh job that waits in the light lane by its record in that lane's queue.
func TestBenchstopStopsALightLaneWaiter(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(lightLaneEnv(t, state), "TESTSLOT_N=1", "BENCHSTOP_WAIT=20", "SXIR_MEM_CLASS=light")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	a := startQueued(t, append(slices.Clone(env), "WORK_HOLD="+hold), run, scriptPath(t, "testslot.sh"), work, run, "a", "0")
	waitWorkEvent(t, run, "start a", a)
	c := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "c", "0")
	c.Env = env
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	waitGlob(t, "the light waiter's record", filepath.Join(state, "slots", "light", "queue", "*."+strconv.Itoa(c.Process.Pid)), a, c)
	guard := time.AfterFunc(90*time.Second, func() {
		t.Error("a testslot job was still running 90 s after the test started; killing it")
		_ = a.Process.Kill()
		_ = c.Process.Kill()
	})
	defer guard.Stop()
	out := mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", c.Process.Pid))
	if code := waitExit(t, c); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped light waiter exited %d, want 143:\n%s", code, out)
	}
	if m, _ := filepath.Glob(filepath.Join(state, "slots", "light", "queue", "*."+strconv.Itoa(c.Process.Pid))); len(m) != 0 {
		t.Errorf("the stopped light waiter's record stays: %v", m)
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", a.Process.Pid))
	if code := waitExit(t, a); code != 143 {
		t.Errorf("the stopped light job exited %d, want 143", code)
	}
	if strings.Contains(strings.Join(events(t, run), " "), "start c") {
		t.Error("the stopped light waiter ran")
	}
}

// waitGlob waits up to 20 s for a file that matches pattern, killing the commands and failing the test past that.
func waitGlob(t *testing.T, what, pattern string, kill ...*exec.Cmd) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(pattern); len(m) > 0 {
			return
		}
	}
	for _, c := range kill {
		_ = c.Process.Kill()
	}
	t.Fatalf("%s did not appear: %s", what, pattern)
}

// rerunSeedPeak is the peak that the history of the rerun tests says before their command runs. The command
// peaks at about 0.56 GiB (perl with a string of 300 MB); with this history it first reserves
// rerunSeedPeak * 21/16 + 256 MiB = 466 MiB (hack/memguard.sh), which it passes. Where the watch samples it after
// the stop depends on the load of the machine, anywhere from just past 466 MiB to the full peak, and the rerun
// reserves the larger of that sample and the 466 MiB it passed with the margin, and at least twice the 466 MiB:
// from 932 MiB (about 0.91 GiB) to about 0.98 GiB. The seed makes both bounds fall on the same side of each budget of rerunBudgets, so the
// way the command reruns does not depend on the sample: with a history of 1 MiB it first reserved 0.25 GiB,
// and a sample of 0.27 GiB taken under load gave a rerun of 0.58 GiB, shared where the test wanted it alone.
const rerunSeedPeak = 160 << 20

// rerunFirstReserveGB is the reservation, in GiB, that the command first passes with the history of
// rerunSeedPeak.
const rerunFirstReserveGB = float64(rerunSeedPeak*21/16+256<<20) / (1 << 30)

// rerunBudgets are the budgets of the reruns after a reservation stop of the command of rerunSeedPeak: with
// 2 GiB, its rerun reservation (0.91 to 0.98 GiB) fits beside other jobs and it reruns shared; with 0.75 GiB,
// that reservation reaches the whole budget and it reruns alone, where the command fits.
var rerunBudgets = []struct{ name, budget, how string }{
	{"shared", "2", "shared"},
	{"alone", "0.75", "alone"},
}

// rerunReported checks the output of a job that a reservation stop reran: the stop is reported, and the job
// reran as want says (shared, with a reservation larger than the rerunFirstReserveGB it passed, or at last alone).
func rerunReported(t *testing.T, what, want, out string) {
	t.Helper()
	if !strings.Contains(out, "memory reservation exceeded") {
		t.Errorf("%s: the stop for the reservation is not reported:\n%s", what, out)
	}
	alone := strings.Contains(out, "reruns alone")
	if want == "alone" && !alone || want == "shared" && alone {
		t.Errorf("%s: want a rerun %s:\n%s", what, want, out)
	}
	if want == "shared" {
		m := regexp.MustCompile(`reruns shared, reserving (\S+) GB`).FindStringSubmatch(out)
		gb, err := 0.0, error(nil)
		if len(m) == 2 {
			gb, err = strconv.ParseFloat(m[1], 64)
		}
		if len(m) != 2 || err != nil || gb <= rerunFirstReserveGB {
			t.Errorf("%s: the shared rerun does not reserve more than it passed (%q):\n%s", what, m, out)
		}
	}
}

// historyPeak reads the peak of a history file ("<peak bytes> <key>" first) as an integer.
func historyPeak(b []byte) (int, bool) {
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0, false
	}
	peak, err := strconv.Atoi(fields[0])
	return peak, err == nil
}

// A command that passes its reservation is stopped by the watch; its peak goes to the history, and the job
// reruns: shared, reserving that peak with the margin of a known command, or twice the reservation it passed when
// that is more, while that is less than the whole
// budget, and alone with the whole budget when it is not, where the same command fits. A shared rerun plans
// its CPU share again from the history; a rerun alone has the machine's CPU budget. Either has a guard of its
// own, not the stopped run's share, and only the rerun's threads go to the history.
func TestQueueScriptsReservationStopReruns(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const cmd = `echo "run share=$SXIR_CPU_BUDGET gomaxprocs=$GOMAXPROCS"; perl -e '$x = "a" x 300_000_000; sleep 3'`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	for _, rb := range rerunBudgets {
		for _, script := range []string{"benchlock.sh", "testslot.sh"} {
			what := script + " " + rb.name
			state := t.TempDir()
			mem := t.TempDir()
			// The history says the command peaked at rerunSeedPeak. Its one run kept one thread busy, so
			// it plans 2 of the 14 threads (scriptEnv).
			if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
				t.Fatal(err)
			}
			hist := filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40])
			write(t, hist, fmt.Sprintf("%d %s\ncpu 100/14\n", rerunSeedPeak, key), 0o644)
			env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB="+rb.budget, "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1")
			args := []string{scriptPath(t, script)}
			if script == "benchlock.sh" {
				args = append(args, "m")
			}
			args = append(args, "bash", "-c", cmd)
			out, err := runIn(t, ".", env, "bash", args...)
			if err != nil {
				t.Fatalf("%s: the rerun failed: %v\n%s", what, err, out)
			}
			rerunReported(t, what, rb.how, out)
			b, _ := os.ReadFile(hist)
			if peak, ok := historyPeak(b); !ok || float64(peak) <= rerunFirstReserveGB*(1<<30) {
				t.Errorf("%s: the history did not take the peak of the command: %q", what, b)
			}
			if left := reservations(t, mem); len(left) != 0 {
				t.Errorf("%s: reservations stay after the job: %v", what, left)
			}
			// The stopped run had its planned share of 2 threads. A shared rerun plans 2 again from the history;
			// a rerun alone has the whole budget of 14. Its GOMAXPROCS is planned within its share, not kept from
			// the stopped run.
			last := "run share=2 gomaxprocs=2"
			if rb.how == "alone" {
				last = "run share=14 gomaxprocs=14"
			}
			if runs := regexp.MustCompile(`run share=\S* gomaxprocs=\S*`).FindAllString(out, -1); len(runs) < 2 ||
				runs[0] != "run share=2 gomaxprocs=2" || runs[len(runs)-1] != last {
				t.Errorf("%s: the runs had %q, want the planned share of 2 and then %q:\n%s", what, runs, last, out)
			}
			// The stopped runs note no threads; the rerun notes its own with its share.
			var cpu []string
			for _, l := range strings.Split(string(b), "\n") {
				if f := strings.Fields(l); len(f) > 0 && f[0] == "cpu" {
					cpu = f[1:]
				}
			}
			share := strings.TrimPrefix(strings.Fields(last)[1], "share=")
			if len(cpu) != 2 || cpu[0] != "100/14" || !strings.HasSuffix(cpu[1], "/"+share) {
				t.Errorf("%s: the history's runs are %q, want the earlier run and the rerun's with the share %s", what, cpu, share)
			}
		}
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

// A timed (exclusive) run holds the machine alone: a reserved test slot job and a shared job wait while it
// runs, and start when it ends.
func TestExclusiveRunHoldsReservedJobsBack(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	e := exec.Command("bash", scriptPath(t, "benchlock.sh"), "e", work, run, "e", "0")
	e.Env = append(slices.Clone(env), "WORK_HOLD="+hold)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	waitWorkEvent(t, run, "start e", e)
	slot := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "t", "0")
	slot.Env = append(slices.Clone(env), "SXIR_MEM_CLASS=light")
	if err := slot.Start(); err != nil {
		t.Fatal(err)
	}
	shared := benchlockClass(t, env, "shared", "s", work, run, "s", "0")
	time.Sleep(1500 * time.Millisecond)
	if j := strings.Join(events(t, run), " "); strings.Contains(j, "start t") || strings.Contains(j, "start s") {
		t.Fatalf("a reserved job started while the exclusive run held the machine: %v", events(t, run))
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{e, slot, shared} {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d: %v", code, events(t, run))
		}
	}
	ev := events(t, run)
	if !before(ev, "end e", "start t") || !before(ev, "end e", "start s") {
		t.Errorf("a reserved job started before the exclusive run ended: %v", ev)
	}
}

// An exclusive run waits for the running reservations to drain, and no shared job is admitted meanwhile:
// a shared job queued behind the exclusive run waits for it too.
func TestExclusiveRunDrainsReservationsWithoutNewAdmissions(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	// No passes: the drain alone holds the shared job back (the pass budget is TestSharedJobsPassAQueuedExclusiveJobWithinTheBudget).
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1", "SXIR_BENCHLOCK_PASSES=0")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	s1 := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "s1", work, run, "s1", "0")
	waitWorkEvent(t, run, "start s1", s1)
	e := exec.Command("bash", scriptPath(t, "benchlock.sh"), "e", work, run, "e", "0")
	e.Env = slices.Clone(env)
	if err := e.Start(); err != nil {
		t.Fatal(err)
	}
	waitQueued(t, state, "e")
	s2 := benchlockClass(t, env, "shared", "s2", work, run, "s2", "0")
	waitQueued(t, state, "s2")
	time.Sleep(1500 * time.Millisecond)
	if j := strings.Join(events(t, run), " "); strings.Contains(j, "start e") || strings.Contains(j, "start s2") {
		t.Fatalf("a job was admitted while a reservation still ran: %v", events(t, run))
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{s1, e, s2} {
		if code := waitExit(t, c); code != 0 {
			t.Fatalf("a job exited %d: %v", code, events(t, run))
		}
	}
	ev := events(t, run)
	if !before(ev, "end s1", "start e") || !before(ev, "end e", "start s2") {
		t.Errorf("the order is not s1, exclusive, s2: %v", ev)
	}
}

// A test slot job waits while a measurement window is open, and starts after it.
func TestReservedJobWaitsForAnOpenWindow(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "SXIR_MEM_CLASS=light")
	work, run := overlapWork(t)
	writeWindow(t, state, time.Now().Add(4*time.Second))
	slot := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, "t", "0")
	slot.Env = env
	if err := slot.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	// No events file yet means the job has not started: the window holds it back.
	if b, _ := os.ReadFile(filepath.Join(run, "events")); strings.Contains(string(b), "start t") {
		t.Fatalf("a test slot job started while the window was open: %s", b)
	}
	if code := waitExit(t, slot); code != 0 {
		t.Fatalf("the test slot job exited %d", code)
	}
}

// A direct gate run (hack/memguard-lib.sh mg_run, as hack/gate.sh runs without a queue) that passes its
// reservation is stopped, its peak goes to the history, and it reruns as the queue scripts do: shared with the
// reservation of its peak, or alone with the whole budget when that reservation reaches it.
func TestDirectGateRunReservationStopReruns(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const cmd = `perl -e '$x = "a" x 300_000_000; sleep 3'`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	for _, rb := range rerunBudgets {
		state := t.TempDir()
		mem := t.TempDir()
		if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
			t.Fatal(err)
		}
		hist := filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40])
		write(t, hist, fmt.Sprintf("%d %s\n", rerunSeedPeak, key), 0o644)
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB="+rb.budget, "SXIR_MEM_DIR="+mem)
		lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
		out, err := runIn(t, ".", env, "bash", "-c", `source "$1"; shift; mg_run gate "$@"`, "bash", lib, "bash", "-c", cmd)
		if err != nil {
			t.Fatalf("%s: the direct run did not rerun: %v\n%s", rb.name, err, out)
		}
		rerunReported(t, "direct "+rb.name, rb.how, out)
		b, _ := os.ReadFile(hist)
		if peak, ok := historyPeak(b); !ok || float64(peak) <= rerunFirstReserveGB*(1<<30) {
			t.Errorf("%s: the history did not take the peak of the command: %q", rb.name, b)
		}
		if left := reservations(t, mem); len(left) != 0 {
			t.Errorf("%s: reservations stay after the run: %v", rb.name, left)
		}
	}
}

// TestQueueScriptsRerunKeepsTheVersionItStartedWith checks that a job whose queue scripts matched the shared copy
// when it started reruns after a reservation stop through the same scripts, after the link was switched to a
// version whose queue scripts differ: the rerun execs its own script again, which accepts the root the job was
// accepted from (lib.sh sxir_require_shared_copy) instead of refusing it with status 2 (machine-load.md, rollout).
func TestQueueScriptsRerunKeepsTheVersionItStartedWith(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	root, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(filepath.Dir(scriptPath(t, "lib.sh")))))
	if err != nil {
		t.Fatal(err)
	}
	// The first run switches the link, then passes its reservation; the rerun finds the link switched.
	const cmd = `[ -e "$FLAG" ] || { ` + switchLink + ` "$NEWER" "$LINK" && touch "$FLAG"; } || exit 1; perl -e '$x = "a" x 300_000_000; sleep 3'`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	for _, script := range []string{"benchlock.sh", "testslot.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		link := filepath.Join(state, "wt", "slot-tools")
		newer := queueCopy(t, filepath.Join(state, "wt", "slot-tools-new"), true)
		if err := os.Symlink(root, link); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
			t.Fatal(err)
		}
		hist := filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40])
		write(t, hist, fmt.Sprintf("%d %s\ncpu 100/14\n", rerunSeedPeak, key), 0o644)
		flag := filepath.Join(state, "switched")
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=2", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1",
			"FLAG="+flag, "NEWER="+newer, "LINK="+link)
		args := []string{scriptPath(t, script)}
		if script == "benchlock.sh" {
			args = append(args, "m")
		}
		args = append(args, "bash", "-c", cmd)
		out, err := runIn(t, ".", env, "bash", args...)
		if err != nil {
			t.Errorf("%s: the rerun after a switch of the shared copy failed: %v\n%s", script, err, out)
			continue
		}
		if _, err := os.Stat(flag); err != nil {
			t.Errorf("%s: the first run did not switch the link: %v\n%s", script, err, out)
		}
		rerunReported(t, script, "shared", out)
	}
}
