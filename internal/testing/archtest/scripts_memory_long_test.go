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

// Light jobs reserve SXIR_MEM_LIGHT_GB each and run together while the reservations fit. A heavy job
// reserves the whole budget, so it runs only after both light jobs ended.
func TestQueueScriptsReservationsRunTogether(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "WORK_RENDEZVOUS=2")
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

// A job that waits for memory holds nothing: benchstop.sh stops it, and it leaves no reservation and no queue record.
func TestBenchstopStopsAMemoryWaiter(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := heavyEnv(t, state)
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	// The holder reserves the whole budget, so the second heavy job waits for memory.
	h := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "h", work, run, "h")
	waitWorkEvent(t, run, "start h", h)
	w := benchlockClass(t, env, "shared", "w", work, run, "w")
	waitRefusal(t, mem, "the reservations hold ")
	mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "w")
	if code := waitExit(t, w); code != 143 {
		t.Errorf("the stopped waiter exited %d, want 143", code)
	}
	noQueueRecord(t, mem, w.Process.Pid)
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

// noQueueRecord fails when a pending or running record of the queue under mem names the pid.
func noQueueRecord(t *testing.T, mem string, pid int) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(mem, "queue", "*", "[0-9]*"))
	for _, f := range files {
		if b, _ := os.ReadFile(f); slices.Contains(strings.Split(string(b), "\n"), fmt.Sprintf("pid=%d", pid)) {
			t.Errorf("a queue record of the stopped job %d stays: %s", pid, f)
		}
	}
}

// benchstop.sh stops a testslot.sh job by the name testslot.<pid>, waiting or running: the wrapper ends with
// 143, its queue record and the reservation are given back, and the command's group is stopped. A
// name whose pid is no testslot job is left alone, and so is a job of another worktree unless --any is given.
func TestBenchstopStopsATestslotJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(queueEnv(t, state), "BENCHSTOP_WAIT=20")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	a := startScript(t, append(slices.Clone(env), "WORK_HOLD="+hold), scriptPath(t, "testslot.sh"), work, run, "a", "0")
	releaseJob(mem, waitPending(t, mem, 1)[0])
	waitWorkEvent(t, run, "start a", a)
	b := startScript(t, env, scriptPath(t, "testslot.sh"), work, run, "b", "0")
	waitPending(t, mem, 1)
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
	noQueueRecord(t, mem, b.Process.Pid)

	out = mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", a.Process.Pid))
	if code := waitExit(t, a); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped job exited %d, want 143:\n%s", code, out)
	}
	if left := reservations(t, mem); len(left) != 0 {
		t.Errorf("the stopped job's reservation stays: %v", left)
	}
	noQueueRecord(t, mem, a.Process.Pid)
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

// A testslot.sh job inside a queued job runs under the reservation of that job and has no queue record of its own, so
// benchstop.sh does not know it by its pid; the stop of the outer job ends both.
func TestBenchstopStopsANestedTestslotJobWithTheOuterJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "BENCHSTOP_WAIT=20")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	slot := scriptPath(t, "testslot.sh")
	outer := startQueued(t, append(slices.Clone(env), "WORK_HOLD="+hold), run, slot, "bash", slot, work, run, "a", "0")
	guard := time.AfterFunc(60*time.Second, func() {
		t.Error("the outer testslot job was still running 60 s after the test started; killing it")
		_ = outer.Process.Kill()
	})
	defer guard.Stop()
	// The work runs as the child of the nested testslot.sh (nice execs it).
	live, _ := filepath.Glob(filepath.Join(run, "live.*"))
	if len(live) != 1 {
		t.Fatalf("%d work commands run, want 1", len(live))
	}
	command := strings.TrimPrefix(filepath.Ext(live[0]), ".")
	nested, err := strconv.Atoi(strings.TrimSpace(mustRun(t, ".", env, "ps", "-o", "ppid=", "-p", command)))
	if err != nil || nested == outer.Process.Pid {
		t.Fatalf("the parent of the work is %d (%v), want the nested testslot.sh, not the outer one", nested, err)
	}
	if held := reservations(t, mem); len(held) != 1 {
		t.Errorf("reservations %v, want the outer job's alone", held)
	}
	noQueueRecord(t, mem, nested)
	out := mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", nested))
	if !strings.Contains(out, "no live testslot job") {
		t.Errorf("benchstop.sh of the nested job:\n%s", out)
	}
	out = mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), fmt.Sprintf("testslot.%d", outer.Process.Pid))
	if code := waitExit(t, outer); code != 143 || !strings.Contains(out, "stopped testslot.") {
		t.Errorf("the stopped outer job exited %d, want 143:\n%s", code, out)
	}
	for begin := time.Now(); syscall.Kill(nested, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatalf("the nested testslot.sh %d outlives the stop of the outer job by 10 s", nested)
		}
	}
	if ev := strings.Join(events(t, run), " "); strings.Contains(ev, "end a") {
		t.Errorf("events %q: the work ended on its own", ev)
	}
	if held := reservations(t, mem); len(held) != 0 {
		t.Errorf("reservations stay after the stop: %v", held)
	}
}

// rerunSeedPeak is the peak that the history of the rerun tests says before their command runs. The command
// peaks at about 0.56 GiB (perl with a string of 300 MB); with this history it first reserves
// rerunSeedPeak * 5/4 + 256 MiB = 456 MiB (hack/memguard.sh), which it passes. Where the watch samples it after
// the stop depends on the load of the machine, anywhere from just past 456 MiB to the full peak, and the rerun
// reserves the larger of that sample and the 456 MiB it passed, with the margin: from 826 MiB (about 0.81 GiB)
// to about 0.95 GiB. The seed makes both bounds fall on the same side of each budget of rerunBudgets, so the
// way the command reruns does not depend on the sample: with a history of 1 MiB it first reserved 0.25 GiB,
// and a sample of 0.27 GiB taken under load gave a rerun of 0.58 GiB, shared where the test wanted it alone.
const rerunSeedPeak = 160 << 20

// rerunFirstReserveGB is the reservation, in GiB, that the command first passes with the history of
// rerunSeedPeak.
const rerunFirstReserveGB = float64(rerunSeedPeak*5/4+256<<20) / (1 << 30)

// rerunBudgets are the budgets of the reruns after a reservation stop of the command of rerunSeedPeak: with
// 2 GiB, its rerun reservation (0.81 to 0.95 GiB) fits beside other jobs and it reruns shared; with 0.75 GiB,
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

// A command that passes its reservation is stopped by the watch (a lower bound of its peak, which the history does
// not note), and the job reruns: shared, reserving the reservation it passed with the margin of a known command, while that is less than the whole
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
			env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB="+rb.budget, "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared")
			dispatch(t, mem)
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
			// The rerun completed, and its peak replaced the history's.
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
// events.log. In the second case the binary's guard and the watch would both stop the hog, so the job
// waits for the watch's first sample, which its ledger entry shows, before it starts the binary, and the
// watch is given no second one.
func TestQueueScriptsMemoryStop(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	// The hog sleeps until it is stopped.
	hog := `perl -e '$x = "a" x 400_000_000; sleep 600'`
	for _, c := range []struct{ name, script, cmd, reason string }{
		{"watch", "benchlock.sh", hog, "stopped by the memory watch"},
		{"watch", "testslot.sh", hog, "stopped by the memory watch"},
		// The job runs the hog as go test -exec runs a test binary, through memguard's -exec link,
		// which GOFLAGS holds as "-exec=LINK -p=N", and fails as go test fails then. It starts the hog once the
		// watch has taken its only sample (its job entry in the ledger, bins/<pid>), so that the binary's guard,
		// which samples every SXIR_MEM_POLL_MS, stops the hog: the watch counts the binary in the job's whole
		// footprint too, and a sample that came after the hog had grown would stop the job itself.
		{"exec", "benchlock.sh", `for i in $(seq 200); do grep -qs '^kind=job ' "$SXIR_MEM_DIR"/bins/[0-9]* && break; sleep 0.05; done
grep -qs '^kind=job ' "$SXIR_MEM_DIR"/bins/[0-9]* || { echo "the watch wrote no job entry"; exit 3; }
link=${GOFLAGS##*-exec=}; link=${link%% *}; "$link" ` + hog + `; exit 1`, "memguard stopped a test binary"},
	} {
		state := t.TempDir()
		mem := t.TempDir()
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=0.125", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared")
		dispatch(t, mem)
		args := []string{scriptPath(t, c.script)}
		if c.script == "benchlock.sh" {
			args = append(args, "m")
		}
		if c.name == "exec" {
			// Longer than the test's deadline: the watch samples once, at its start, before the hog.
			env = append(env, "SXIR_MEM_WATCH_MS=86400000")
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
	env := scriptEnv(t, state)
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

// A test slot job waits while a measurement window is open, and starts after it.
func TestReservedJobWaitsForAnOpenWindow(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "SXIR_MEM_CLASS=light")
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
		dispatch(t, mem)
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
