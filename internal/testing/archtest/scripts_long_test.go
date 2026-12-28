//go:build sxir_long

package archtest

import (
	"context"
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

// scriptsDeps are what the tests of the queue scripts depend on: the scripts and the test package (the harness
// helpers live in its other files). The gate skips them when none changed since its base (see mutanttest).
var scriptsDeps = []string{".agents/scripts", "hack/memguard-lib.sh", "hack/memguard.sh", "internal/testing/archtest"}

// The queue scripts' races and signal handling, run against temporary state directories. They
// take minutes, so they belong to the long tier.

// lingering lists the processes whose command line holds the marker: the command, and copies of
// the script, which may still be on their way to start it or only leaving.
func lingering(marker string) string {
	out, _ := exec.Command("pgrep", "-f", "sleep "+marker).Output()
	return strings.TrimSpace(string(out))
}

// commandPid is the pid that the command wrote to pidFile, if it started, and whether that
// process is still alive and still the command: its command line holds the marker, which a reused
// pid's does not.
func commandPid(pidFile, marker string) (pid string, alive bool) {
	b, _ := os.ReadFile(pidFile)
	pid = strings.TrimSpace(string(b))
	if pid == "" {
		return "", false
	}
	out, err := exec.Command("ps", "-o", "args=", "-p", pid).Output()
	return pid, err == nil && strings.Contains(string(out), marker)
}

// commandRunning reports whether a process runs exactly "sleep marker": the command itself, not a
// copy of the script whose command line holds it.
func commandRunning(marker string) bool {
	out, _ := exec.Command("ps", "-axo", "args=").Output()
	for _, l := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(l) == "sleep "+marker {
			return true
		}
	}
	return false
}

// startLatency is how long the script takes to start a command, so that the TERMs of the test are
// spread over the window in which it starts and not over a window that the script has passed or not
// reached: a script that takes 400 ms to start under load is not startled by a TERM after 200 ms.
func startLatency(t *testing.T, name string, args []string) time.Duration {
	t.Helper()
	var worst time.Duration
	for k := 0; k < 3; k++ {
		marker := fmt.Sprintf("%d.%03d", 30+k, len(name))
		cmd := exec.Command("bash", append(append([]string{}, args...), "sleep", marker)...)
		cmd.Env = scriptEnv(t, t.TempDir())
		begin := time.Now()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		for !commandRunning(marker) && time.Since(begin) < 30*time.Second {
			time.Sleep(2 * time.Millisecond)
		}
		worst = max(worst, time.Since(begin))
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
	}
	return worst
}

// A TERM that arrives while the command starts must not leave the command running. The command
// writes its own pid and then becomes a sleep of 40 seconds or more, so a command that was missed
// outlives the wait below. Only that pid counts: a copy of the script that is only leaving, or a
// subshell of it that a loaded machine delays, also holds the marker in its command line.
func TestQueueScriptsTermDuringStart(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		base := []string{scriptPath(t, name)}
		if name == "benchlock.sh" {
			base = append(base, "t")
		}
		latency := startLatency(t, name, base)
		for i := 0; i < 70; i++ {
			state := t.TempDir()
			env := scriptEnv(t, state)
			marker := fmt.Sprintf("%d.%03d", 40+len(name), i)
			pidFile := filepath.Join(state, "command.pid")
			args := append(append([]string{}, base...), "bash", "-c", `echo $$ > "$0"; exec sleep `+marker, pidFile)
			cmd := exec.Command("bash", args...)
			cmd.Env = env
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// From a fifth of the start latency to one and a half times it.
			delay := latency * time.Duration(20+i*130/69) / 100
			time.Sleep(delay)
			_ = cmd.Process.Signal(syscall.SIGTERM)
			// The script stops its command and exits promptly; a script that cannot signal the
			// command's group keeps waiting for it for the 40 seconds that it sleeps.
			exited := make(chan struct{})
			go func() { _ = cmd.Wait(); close(exited) }()
			select {
			case <-exited:
			case <-time.After(10 * time.Second):
				_ = exec.Command("pkill", "-f", "sleep "+marker).Run()
				_ = cmd.Process.Kill()
				<-exited
				t.Fatalf("%s: still running 10 s after a TERM sent after %v", name, delay)
			}
			// Wait until the command that started is gone, or until nothing that could still start
			// it is left; give up after 5 s.
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if pid, alive := commandPid(pidFile, marker); pid != "" && !alive || pid == "" && lingering(marker) == "" {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if pid, alive := commandPid(pidFile, marker); alive {
				ps, _ := exec.Command("ps", "-o", "pid,ppid,pgid,stat,args", "-p", pid).Output()
				_ = exec.Command("pkill", "-f", "sleep "+marker).Run()
				t.Fatalf("%s: the command survived a TERM sent after %v and 5 s of waiting:\n%s", name, delay, ps)
			}
		}
	}
}

// The command's standard input is /dev/null: job control does not redirect it, and a queued
// command must not read the pipe or the terminal of its caller.
func TestQueueScriptsCommandStdinIsNull(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		args := []string{scriptPath(t, name)}
		if name == "benchlock.sh" {
			args = append(args, "t")
		}
		cmd := exec.Command("bash", append(args, "cat")...)
		cmd.Env = scriptEnv(t, t.TempDir())
		cmd.Stdin = strings.NewReader("from the caller\n")
		out, err := cmd.Output()
		if err != nil || len(out) != 0 {
			t.Errorf("%s: cat printed %q (err %v), want nothing: its input must be /dev/null", name, out, err)
		}
	}
}

// Without perl, which the scripts need for their locks, they stop with a message instead of waiting
// for a lock that they can never take.
func TestQueueScriptsWithoutPerl(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	bin := t.TempDir()
	for _, tool := range []string{"bash", "dirname"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s is not installed", tool)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		args := []string{scriptPath(t, name)}
		if name == "benchlock.sh" {
			args = append(args, "t")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, filepath.Join(bin, "bash"), append(args, "true")...)
		cmd.Env = append(scriptEnv(t, t.TempDir()), "PATH="+bin)
		out, err := cmd.CombinedOutput()
		timedOut := ctx.Err() != nil
		cancel()
		if timedOut || err == nil || !strings.Contains(string(out), "perl is required") {
			t.Errorf("%s without perl: timed out %v, err %v, output %q, want a failure that says perl is required", name, timedOut, err, out)
		}
	}
}

// overlapWork is a command "work.sh RUN [NAME [SECONDS]]" that records how many copies of it run
// at once in RUN/counts, and its start and end under NAME in RUN/events. It runs 2 seconds. With
// WORK_RENDEZVOUS=N in its environment it first waits, for at most 60 seconds, until N copies run,
// and then runs its 2 seconds: on a loaded machine the copies that a queue admits together can start
// seconds apart, and a fixed run would end before the next one starts, so that copies the queue let
// run at once would look serialized. The rendezvous only waits: copies that the queue keeps apart
// still never run at once, and more copies than N that it lets in still show in the counts. With
// WORK_HOLD=FILE it then waits until FILE exists, so that a test decides when it ends.
func overlapWork(t *testing.T) (work, run string) {
	t.Helper()
	run = t.TempDir()
	work = filepath.Join(run, "work.sh")
	write(t, work, `#!/usr/bin/env bash
echo "start ${2:-}" >> "$1/events"
echo $$ > "$1/live.$$"
if [ -n "${WORK_RENDEZVOUS:-}" ]; then
	n=0
	while [ "$(ls "$1" | grep -c '^live\.')" -lt "$WORK_RENDEZVOUS" ] && [ "$n" -lt 600 ]; do n=$((n + 1)); sleep 0.1; done
fi
sleep "${3:-2}"
while [ -n "${WORK_HOLD:-}" ] && [ ! -e "$WORK_HOLD" ]; do sleep 0.05; done
ls "$1" | grep -c '^live\.' >> "$1/counts"
rm -f "$1/live.$$"
echo "end ${2:-}" >> "$1/events"
`, 0o755)
	return work, run
}

// startQueued starts a queue script on the work command and returns once the command runs.
func startQueued(t *testing.T, env []string, run string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("bash", args...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
			return cmd
		}
	}
	_ = cmd.Process.Kill()
	t.Fatalf("%v: the command did not start", args)
	return nil
}

// waitOverlap waits for the commands and fails when they did not all run or ran together.
func waitOverlap(t *testing.T, what, run string, want int, cmds ...*exec.Cmd) {
	t.Helper()
	waitConcurrency(t, what, run, want, 1, cmds...)
}

// waitConcurrency waits for the commands and fails when they did not all run, or when the most
// copies that ran at once is not most.
func waitConcurrency(t *testing.T, what, run string, want, most int, cmds ...*exec.Cmd) {
	t.Helper()
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	counts, _ := os.ReadFile(filepath.Join(run, "counts"))
	lines := strings.Fields(string(counts))
	if len(lines) != want {
		t.Fatalf("%s: %d of %d commands ran: %q", what, len(lines), want, lines)
	}
	seen := 0
	for _, l := range lines {
		c, _ := strconv.Atoi(l)
		seen = max(seen, c)
	}
	if seen != most {
		t.Errorf("%s: at most %d commands ran at once, want %d: %q", what, seen, most, lines)
	}
}

// benchlockClass runs the current benchlock.sh in a class on the work command.
func benchlockClass(t *testing.T, env []string, class, tag string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("bash", append([]string{scriptPath(t, "benchlock.sh"), tag}, args...)...)
	cmd.Env = append(append([]string{}, env...), "BENCHLOCK_CLASS="+class)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd
}

// waitQueued returns once a queued record of the tag exists.
func waitQueued(t *testing.T, state, tag string) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		m, _ := filepath.Glob(filepath.Join(state, "runs", tag+".*"))
		for _, f := range m {
			if b, _ := os.ReadFile(f); strings.HasPrefix(string(b), "state=queued") {
				return
			}
		}
	}
	t.Fatalf("no queued record of %s", tag)
}

// events reads the start and end events of the work commands, in order.
func events(t *testing.T, run string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(run, "events"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// before reports whether event a comes before event b.
func before(ev []string, a, b string) bool {
	ia, ib := -1, -1
	for i, e := range ev {
		if e == a && ia < 0 {
			ia = i
		}
		if e == b && ib < 0 {
			ib = i
		}
	}
	return ia >= 0 && ib >= 0 && ia < ib
}

// An exclusive job starts only without shared holders, and a shared job only without an exclusive holder, however often
// they are released.
func TestBenchlockExclusiveAndSharedExclude(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, first := range []string{"shared", "exclusive"} {
		state := t.TempDir()
		env := scriptEnv(t, state)
		work, run := overlapWork(t)
		second := map[string]string{"shared": "exclusive", "exclusive": "shared"}[first]
		h := benchlockClass(t, env, first, "h", work, run, "h")
		for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
			if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
				break
			}
			if time.Since(begin) > 20*time.Second {
				t.Fatalf("%s holder did not start", first)
			}
		}
		c := benchlockClass(t, env, second, "c", work, run, "c")
		waitOverlap(t, first+" holder, then "+second, run, 2, h, c)
	}
}

// The reservation of a shared holder that was killed without giving it back is dropped, and the next job runs.
func TestBenchlockReclaimsDeadSharedHolder(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	work, run := overlapWork(t)
	crashHolder(t, env, state, "shared", "dead")
	for _, class := range []string{"exclusive", "shared"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, "bash", scriptPath(t, "benchlock.sh"), "next", work, run, class, "0")
		cmd.Env = append(append([]string{}, env...), "BENCHLOCK_CLASS="+class)
		err := cmd.Run()
		cancel()
		if err != nil {
			t.Fatalf("%s job after a dead shared holder: %v", class, err)
		}
	}
}

// queue-status.sh names the class of each running and pending job.
func TestQueueStatusShowsClass(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	work, run := overlapWork(t)
	h := benchlockClass(t, env, "shared", "s", work, run, "s", "3")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("shared holder did not start")
		}
	}
	x := benchlockClass(t, env, "exclusive", "x", work, run, "x", "0")
	waitQueued(t, state, "x")
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	for _, want := range []string{`(?m)^running: 1$`, `(?m)^  \d{12} s pid \d+: light, `, `(?m)^pending: 1$`, `(?m)^  \d{12} x pid \d+: exclusive, `} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("queue-status.sh output does not match %q:\n%s", want, out)
		}
	}
	_ = h.Wait()
	_ = x.Wait()
}

// A stray file in benchlock/ keeps the lock from being removed: the script keeps its command's exit status, and the
// next timed job, which cannot take the lock, stays pending with a refusal that names the file.
func TestBenchlockReleaseKeepsStatusBesideStrayFile(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, class := range []string{"exclusive", "shared"} {
		state := t.TempDir()
		env := scriptEnv(t, state)
		cmd := exec.Command("bash", scriptPath(t, "benchlock.sh"), "stray", "bash", "-c", `mkdir -p "$1/benchlock"; : > "$1/benchlock/stray"; exit 3`, "_", state)
		cmd.Env = append(slices.Clone(env), "BENCHLOCK_CLASS="+class)
		out, err := cmd.CombinedOutput()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 3 {
			t.Errorf("%s: exit %v, want the command's 3; output %s", class, err, out)
		}
		next := startScript(t, env, scriptPath(t, "benchlock.sh"), "next", "true")
		waitRefusal(t, filepath.Join(state, "mem"), "benchlock/ is held (stray")
		// The refused job gave back the reservation that it was admitted with; the dispatcher releases it over and
		// over, so there are moments without one.
		for begin := time.Now(); len(reservations(t, filepath.Join(state, "mem"))) != 0; time.Sleep(5 * time.Millisecond) {
			if time.Since(begin) > 20*time.Second {
				t.Fatalf("%s: the job that waits for the lock keeps its reservation", class)
			}
		}
		if err := os.RemoveAll(filepath.Join(state, "benchlock")); err != nil {
			t.Fatal(err)
		}
		if code := waitExit(t, next); code != 0 {
			t.Errorf("%s: the timed job after the stray file was removed exited %d", class, code)
		}
	}
}

// waitRefusal returns once a job of the queue under mem has a refusal that contains why.
func waitRefusal(t *testing.T, mem, why string) {
	t.Helper()
	var last string
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		files, _ := filepath.Glob(filepath.Join(mem, "queue", "refused", "[0-9]*"))
		for _, f := range files {
			if b, err := os.ReadFile(f); err == nil {
				last = string(b)
				if strings.Contains(last, why) {
					return
				}
			}
		}
	}
	t.Fatalf("no refusal contains %q; the last one read is %q", why, last)
}

// crashHolder starts a holder of the class under tag and kills it as a crash would: the wrapper
// alone, with SIGKILL, so that it leaves its hold and its running record; then the group of its
// command, which this test started, as the running record names it.
func crashHolder(t *testing.T, env []string, state, class, tag string) {
	t.Helper()
	h := benchlockClass(t, env, class, tag, "sleep", "60")
	pgid := 0
	for begin := time.Now(); pgid == 0; time.Sleep(20 * time.Millisecond) {
		recs, _ := filepath.Glob(filepath.Join(state, "runs", tag+".*"))
		for _, r := range recs {
			b, _ := os.ReadFile(r)
			for _, f := range strings.Fields(string(b)) {
				if v, ok := strings.CutPrefix(f, "pgid="); ok {
					pgid, _ = strconv.Atoi(v)
				}
			}
		}
		if time.Since(begin) > 20*time.Second {
			_ = h.Process.Kill()
			t.Fatalf("%s holder did not start", class)
		}
	}
	if pgid <= 1 {
		t.Fatalf("bad group %d", pgid)
	}
	_ = h.Process.Kill()
	_ = h.Wait()
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// A shared holder killed with SIGKILL leaves its reservation and its queue record: queue-status.sh reports both as
// stale and exits 1. The next job is not held back by them, and the dispatcher's watch removes the record.
func TestQueueStatusReportsDeadSharedHolder(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := heavyEnv(t, state)
	crashHolder(t, env, state, "shared", "dead")
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if err == nil {
		t.Errorf("queue-status.sh exited 0 with a dead shared holder:\n%s", out)
	}
	for _, want := range []string{`STALE: running \d{12} \(dead\): its job is gone`, `STALE: reservation of pid \d+ \(dead\): its job is gone`, `(?m)^running: 0$`} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("queue-status.sh output does not match %q:\n%s", want, out)
		}
	}
	// The dead holder reserved the whole budget, and so does the next job.
	work, run := overlapWork(t)
	cur := exec.Command("bash", scriptPath(t, "benchlock.sh"), "cur", work, run, "cur", "0")
	cur.Env = append(slices.Clone(env), "BENCHLOCK_CLASS=shared")
	if out, err := cur.CombinedOutput(); err != nil {
		t.Fatalf("the next job: %v\n%s", err, out)
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "queue-watch.sh"), "0")
	out, err = runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if err != nil || strings.Contains(out, "STALE") {
		t.Errorf("queue-status.sh after the queue moved: %v\n%s", err, out)
	}
}

// queue-status.sh prints the command of a pending job on one line, however many lines it spans (a gate step's bash -c
// script), cuts the lines of the stops, and names the memory and the CPU threads held out of the budget.
func TestQueueStatusIsOneLinePerRecord(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(queueEnv(t, state), "SXIR_CPU_BUDGET=6")
	startScript(t, env, scriptPath(t, "testslot.sh"), "bash", "-c", "args=x\nSCRIPTLINE-two\nSCRIPTLINE-three\n: "+strings.Repeat("c", 1000))
	waitPending(t, mem, 1)
	write(t, filepath.Join(mem, "events.log"), "2000-01-01T00:00:00 stop: "+strings.Repeat("q", 1000)+"\n", 0o644)
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(gbytes), "3", "heavy")
	light, lstart := liveJob(t)
	hold(t, mem, light, lstart, "0", "2", "light")
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if regexp.MustCompile(`(?m)^SCRIPTLINE`).MatchString(out) || !strings.Contains(out, "args=x SCRIPTLINE-two SCRIPTLINE-three") {
		t.Errorf("queue-status.sh does not print the job's command on one line:\n%s", out)
	}
	for _, want := range []string{"budget: 1.0 of 44 GB and 5 of 6 CPU threads held; free 43.0 GB, 1 threads", "running: 2", "pending: 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("queue-status.sh output lacks %q:\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if len(l) > 310 {
			t.Errorf("queue-status.sh prints a line of %d bytes: %.80s...", len(l), l)
		}
	}
}

// queue-status.sh lists the pending jobs in the order of their arrival, with no dispatcher named as the reason that
// they wait.
func TestQueueStatusListsPendingJobs(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	work, run := overlapWork(t)
	var cmds []*exec.Cmd
	var pids []int
	for i, name := range []string{"h", "w"} {
		c := startScript(t, env, scriptPath(t, "testslot.sh"), work, run, name, "0.1")
		waitPending(t, mem, i+1)
		cmds, pids = append(cmds, c), append(pids, c.Process.Pid)
	}
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	want := fmt.Sprintf(`(?s)running: 0\npending: 2\n  000000000001 testslot\.%d pid .*\n  000000000002 testslot\.%d pid .*DISPATCHER ABSENT: `, pids[0], pids[1])
	if err == nil || !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("queue-status.sh: %v, want a failure that matches %q:\n%s", err, want, out)
	}
	dispatch(t, mem)
	for _, c := range cmds {
		if code := waitExit(t, c); code != 0 {
			t.Errorf("a released job exited %d", code)
		}
	}
}

// writeWindow writes a measurement window record into the state directory, ending at until.
func writeWindow(t *testing.T, state string, until time.Time) {
	t.Helper()
	write(t, filepath.Join(state, "window"),
		fmt.Sprintf("id=w-test owner=test start=%d until=%d reason=a test window until=99999999999\n",
			time.Now().Unix(), until.Unix()), 0o644)
}

// noneStarted fails when a work command starts within the time.
func noneStarted(t *testing.T, what, run string, d time.Duration) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < d; time.Sleep(50 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(run, "live.*")); len(m) > 0 {
			t.Fatalf("%s: the command started", what)
		}
	}
}

// An open measurement window holds back a released testslot.sh job, which starts once the window closes; a
// shared benchlock.sh job waits for it alike. The until= inside the reason is free text and not read.
func TestQueueScriptsWaitForAnOpenWindow(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared")
		writeWindow(t, state, time.Now().Add(time.Hour))
		work, run := overlapWork(t)
		args := []string{scriptPath(t, name)}
		if name == "benchlock.sh" {
			args = append(args, "shared-job")
		}
		cmd := exec.Command("bash", append(args, work, run, "job", "0")...)
		cmd.Env = env
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		noneStarted(t, name+" under an open window", run, 4*time.Second)
		if err := os.Remove(filepath.Join(state, "window")); err != nil {
			t.Fatal(err)
		}
		waitConcurrency(t, name+" after the window closed", run, 1, 1, cmd)
	}
}

// A window past its until= does not hold a job back: the first script that sees it moves it aside and logs that.
func TestTestslotIgnoresAnExpiredWindow(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	writeWindow(t, state, time.Now().Add(-time.Minute))
	work, run := overlapWork(t)
	h := startQueued(t, env, run, scriptPath(t, "testslot.sh"), work, run, "job", "1")
	waitConcurrency(t, "testslot.sh beside an expired window", run, 1, 1, h)
	if _, err := os.Stat(filepath.Join(state, "window")); !os.IsNotExist(err) {
		t.Errorf("the expired window is still in place: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "window.log")); !strings.Contains(string(b), "expired") {
		t.Errorf("window.log does not log the expiry: %q", b)
	}
}

// An exclusive benchlock.sh job starts only after the running testslot.sh jobs have finished, and it
// runs its command with SXIR_BENCHLOCK naming the lock's owner.
func TestBenchlockExclusiveWaitsForTestSlots(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	work, run := overlapWork(t)
	slot := startQueued(t, env, run, scriptPath(t, "testslot.sh"), work, run, "slot", "4")
	owner := filepath.Join(run, "owner")
	x := exec.Command("bash", scriptPath(t, "benchlock.sh"), "timed", "bash", "-c",
		`echo "$SXIR_BENCHLOCK" > "$1"; cat "$2/benchlock/owner" >> "$1"; exec "$3" "$4" timed 0`, "_", owner, state, work, run)
	x.Env = env
	if err := x.Start(); err != nil {
		t.Fatal(err)
	}
	waitOverlap(t, "an exclusive job beside a test slot", run, 2, slot, x)
	if ev := events(t, run); !before(ev, "end slot", "start timed") {
		t.Errorf("the exclusive job started before the test slot ended: %q", ev)
	}
	b, err := os.ReadFile(owner)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "timed ") || lines[0] != lines[1] {
		t.Errorf("SXIR_BENCHLOCK and benchlock/owner: %q, want the same \"timed <pid>\"", lines)
	}
}

// startScript starts a queue script with its own environment and returns it without waiting.
func startScript(t *testing.T, env []string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("bash", args...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	return cmd
}

// waitEvent returns once the work commands have logged the event.
func waitEvent(t *testing.T, run, event string) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 30*time.Second; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(run, "events"))
		if slices.Contains(strings.Split(strings.TrimSpace(string(b)), "\n"), event) {
			return
		}
	}
	t.Fatalf("no event %q", event)
}

// A testslot.sh job starts only after the exclusive job that holds the machine, and behind a pending exclusive job the
// dispatcher alone decides which comes first: a job that would fit beside the running ones does not start on its own.
func TestTestslotWaitsForAnExclusiveJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	t.Run("holding", func(t *testing.T) {
		state := t.TempDir()
		env := scriptEnv(t, state)
		work, run := overlapWork(t)
		x := startScript(t, env, scriptPath(t, "benchlock.sh"), "timed", work, run, "x", "3")
		waitEvent(t, run, "start x")
		w := startScript(t, env, scriptPath(t, "testslot.sh"), work, run, "w", "0")
		waitOverlap(t, "a claim beside an exclusive holder", run, 2, x, w)
		if ev := events(t, run); !before(ev, "end x", "start w") {
			t.Errorf("the claim started while the exclusive job held the lock: %q", ev)
		}
	})
	t.Run("first", func(t *testing.T) {
		state := t.TempDir()
		mem := filepath.Join(state, "mem")
		env := queueEnv(t, state)
		work, run := overlapWork(t)
		// start queues a job and returns it with its number.
		start := func(args ...string) (*exec.Cmd, string) {
			t.Helper()
			had := pendingJobs(mem)
			c := startScript(t, env, args...)
			return c, waitPending(t, mem, len(had)+1)[len(had)]
		}
		// release releases a job, again after each refusal, until its command starts.
		release := func(seq, event string) {
			t.Helper()
			for begin := time.Now(); time.Since(begin) < 30*time.Second; time.Sleep(20 * time.Millisecond) {
				b, _ := os.ReadFile(filepath.Join(run, "events"))
				if slices.Contains(strings.Split(string(b), "\n"), event) {
					return
				}
				if slices.Contains(pendingJobs(mem), seq) {
					releaseJob(mem, seq)
				}
			}
			t.Fatalf("the released job %s never logged %q", seq, event)
		}
		s, seq := start(scriptPath(t, "testslot.sh"), work, run, "s", "3")
		release(seq, "start s")
		x, xseq := start(scriptPath(t, "benchlock.sh"), "timed", work, run, "x", "1")
		w, wseq := start(scriptPath(t, "testslot.sh"), work, run, "w", "0")
		release(xseq, "start x")
		release(wseq, "start w")
		waitOverlap(t, "a job behind a first exclusive job", run, 3, s, x, w)
		if ev := events(t, run); !before(ev, "end s", "start x") || !before(ev, "end x", "start w") {
			t.Errorf("the jobs did not start in the order of their releases, the exclusive one alone: %q", ev)
		}
	})
}

// powerProbe makes the power probe of benchlock.sh (SXIR_POWER_CMD) read a file in the format of
// pmset -g batt, and returns the environment and a function that sets what the file reports; an
// empty source removes the file, so that the probe fails. The file is replaced by a rename, so
// that the probe never reads it half written.
func powerProbe(t *testing.T, env []string) ([]string, func(source string, charge int)) {
	t.Helper()
	env, set, _ := countedPowerProbe(t, env)
	return env, set
}

// countedPowerProbe is powerProbe that also returns the number of times the probe was read, so that
// a test can wait for a check of benchlock.sh to have happened before it changes the power.
func countedPowerProbe(t *testing.T, env []string) ([]string, func(source string, charge int), func() int) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "batt")
	set := func(source string, charge int) {
		t.Helper()
		if source == "" {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			return
		}
		tmp := filepath.Join(dir, "batt.tmp")
		write(t, tmp, fmt.Sprintf("Now drawing from '%s'\n -InternalBattery-0 (id=1)\t%d%%; charging; 1:00 remaining present: true\n", source, charge), 0o644)
		if err := os.Rename(tmp, file); err != nil {
			t.Fatal(err)
		}
	}
	set("AC Power", 100)
	reads := func() int {
		b, _ := os.ReadFile(file + ".n")
		return len(b)
	}
	// The probe counts a read after it has read the file: a test that waits for the count to change the
	// power would otherwise change it between the count and the read, and the check it waited for would
	// see the new power. Its exit status is that of the read.
	return append(env, "SXIR_POWER_CMD=cat '"+file+"'; s=$?; printf x >> '"+file+".n'; exit $s"), set, reads
}

// runBenchlock runs benchlock.sh to its end and returns its exit status and its standard error.
func runBenchlock(t *testing.T, env []string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{scriptPath(t, "benchlock.sh")}, args...)...)
	cmd.Env = env
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, stderr.String()
}

// waitExit waits for a started command and returns its exit status. It fails the test when the command does not end,
// since a job that nobody releases waits for ever.
func waitExit(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	late := time.AfterFunc(3*time.Minute, func() { _ = cmd.Process.Kill() })
	err := cmd.Wait()
	if !late.Stop() {
		t.Fatalf("%v did not end within 3 minutes", cmd.Args)
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return 0
}

// powerLog returns benchlock-power.log of a state directory.
func powerLog(state string) string {
	b, _ := os.ReadFile(filepath.Join(state, "benchlock-power.log"))
	return string(b)
}

// queueEmpty fails when a benchlock.sh job left its record or the lock behind.
func queueEmpty(t *testing.T, what, state string) {
	t.Helper()
	if m, _ := filepath.Glob(filepath.Join(state, "runs", "*")); len(m) > 0 {
		t.Errorf("%s: records left in runs/: %v", what, m)
	}
	if _, err := os.Stat(filepath.Join(state, "benchlock")); !os.IsNotExist(err) {
		t.Errorf("%s: the lock is still held (%v)", what, err)
	}
}

// The power guard of a timed (exclusive) benchlock.sh job: it refuses to start on battery or under the
// charge floor, on AC too, both when it queues and once admitted; it holds the lock for a lead time in
// which the power must hold, and refuses the job at a bad reading there; it reads the power while the
// command runs and stops the command at the first bad reading, failing the run with exit 75, and
// fails the run as well when only the reading after the command was bad; a failed probe or a reading
// that names neither AC nor battery is refused like battery, at the start and during the run; a
// machine with no probe runs, without a lead and with a trace in the log; the test probe counts only
// with SXIR_POWER_TEST=1; the sampler dies with a killed wrapper; and shared jobs are not checked.
func TestBenchlockPowerGuard(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	refused := func(t *testing.T, source string, charge int, why string) {
		state := t.TempDir()
		env, set := powerProbe(t, scriptEnv(t, state))
		set(source, charge)
		work, run := overlapWork(t)
		code, stderr := runBenchlock(t, env, "timed", work, run, "x", "0")
		if code != 75 || !strings.Contains(stderr, why) {
			t.Errorf("exit %d, stderr %q: want 75 and %q", code, stderr, why)
		}
		if b, _ := os.ReadFile(filepath.Join(run, "events")); len(b) > 0 {
			t.Errorf("the command ran: %q", b)
		}
		if log := powerLog(state); !strings.Contains(log, "refused (queued): timed.") || !strings.Contains(log, why) {
			t.Errorf("benchlock-power.log: %q", log)
		}
		queueEmpty(t, "a refused job", state)
	}
	t.Run("battery", func(t *testing.T) { refused(t, "Battery Power", 80, "on battery (80%)") })
	t.Run("under the floor on AC", func(t *testing.T) { refused(t, "AC Power", 30, "at 30% charge, under the floor of 50%") })
	t.Run("unrecognised source", func(t *testing.T) {
		refused(t, "UPS Power", 80, "on unknown power: the probe named neither AC nor battery")
	})
	t.Run("probe failure", func(t *testing.T) { refused(t, "", 0, "on unknown power: the power probe failed") })
	t.Run("AC above the floor", func(t *testing.T) {
		state := t.TempDir()
		env, set := powerProbe(t, scriptEnv(t, state))
		set("AC Power", 50)
		out := filepath.Join(t.TempDir(), "env")
		code, stderr := runBenchlock(t, env, "timed", "bash", "-c", `printf '%s\n%s\n' "$SXIR_POWER_LOG" "$SXIR_POWER_START" > "$1"; cat "$SXIR_POWER_LOG" >> "$1"; exit 3`, "_", out)
		if code != 3 {
			t.Errorf("exit %d (stderr %q), want the command's 3", code, stderr)
		}
		b, _ := os.ReadFile(out)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(lines) != 3 || !strings.HasPrefix(lines[0], filepath.Join(state, "power", "timed.")) ||
			lines[1] != "source=ac charge=50 probe=test" || !strings.HasSuffix(lines[2], " "+lines[1]) {
			t.Errorf("SXIR_POWER_LOG, SXIR_POWER_START and the log: %q", lines)
		}
		if _, err := os.Stat(lines[0]); !os.IsNotExist(err) {
			t.Errorf("the readings of a valid run are kept: %v", err)
		}
		if log := powerLog(state); log != "" {
			t.Errorf("benchlock-power.log after a valid run: %q", log)
		}
		queueEmpty(t, "a valid run", state)
	})
	t.Run("admitted", func(t *testing.T) {
		state := t.TempDir()
		env, set := powerProbe(t, scriptEnv(t, state))
		work, run := overlapWork(t)
		hold := filepath.Join(run, "release")
		x := startScript(t, append(env, "WORK_HOLD="+hold), scriptPath(t, "benchlock.sh"), "first", work, run, "x", "0")
		waitEvent(t, run, "start x")
		y := startScript(t, env, scriptPath(t, "benchlock.sh"), "second", work, run, "y", "0")
		waitQueued(t, state, "second")
		set("Battery Power", 70)
		write(t, hold, "", 0o644)
		if code := waitExit(t, y); code != 75 {
			t.Errorf("the job admitted on battery exited %d, want 75", code)
		}
		if code := waitExit(t, x); code != 75 {
			t.Errorf("the job that ended on battery exited %d, want 75", code)
		}
		if ev := events(t, run); slices.Contains(ev, "start y") {
			t.Errorf("the job admitted on battery ran: %q", ev)
		}
		if log := powerLog(state); !strings.Contains(log, "refused (admitted): second.") {
			t.Errorf("benchlock-power.log: %q", log)
		}
		queueEmpty(t, "a job refused once admitted", state)
	})
	// midRun makes the probe report source/charge while a timed job runs: the sampler records the
	// reading and the guard stops the command, which never ends on its own (it waits for a file that
	// the test does not write), and fails the run.
	midRun := func(t *testing.T, source string, charge int, seen, why string) {
		state := t.TempDir()
		env, set := powerProbe(t, append(scriptEnv(t, state), "BENCHLOCK_POWER_POLL=1"))
		work, run := overlapWork(t)
		hold := filepath.Join(run, "release")
		t.Cleanup(func() { write(t, hold, "", 0o644) })
		var stderr strings.Builder
		x := exec.Command("bash", scriptPath(t, "benchlock.sh"), "timed", work, run, "x", "0")
		x.Env = append(env, "WORK_HOLD="+hold)
		x.Stderr = &stderr
		if err := x.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = x.Process.Kill() })
		waitEvent(t, run, "start x")
		logs, _ := filepath.Glob(filepath.Join(state, "power", "timed.*.log"))
		if len(logs) != 1 {
			t.Fatalf("power logs: %v", logs)
		}
		set(source, charge)
		if code := waitExit(t, x); code != 75 || !strings.Contains(stderr.String(), "its timings are invalid; the command was stopped and exited") {
			t.Errorf("exit %d, stderr %q", code, stderr.String())
		}
		if ev := events(t, run); slices.Contains(ev, "end x") {
			t.Errorf("the command ran to its end: %q", ev)
		}
		if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), seen) {
			t.Errorf("the readings have no %q: %q", seen, b)
		}
		if log := powerLog(state); !strings.Contains(log, "invalid: timed.") || !strings.Contains(log, why) ||
			!strings.Contains(log, "the command was stopped and exited") {
			t.Errorf("benchlock-power.log: %q", log)
		}
		if m, _ := filepath.Glob(logs[0] + ".stopped"); len(m) > 0 {
			t.Errorf("the mark of the stop is left: %v", m)
		}
		queueEmpty(t, "a stopped run", state)
	}
	t.Run("battery during the run", func(t *testing.T) {
		midRun(t, "Battery Power", 70, "source=battery", "on battery (70%)")
	})
	t.Run("probe failure during the run", func(t *testing.T) {
		midRun(t, "", 0, "probe=failed", "on unknown power: the power probe failed")
	})
	// lead starts a timed job with a lead longer than the test and returns it, its standard error and
	// the probe, once the job holds the lock in its lead.
	lead := func(t *testing.T, state string, extra ...string) (*exec.Cmd, *strings.Builder, func(string, int), string) {
		env, set, reads := countedPowerProbe(t, append(scriptEnv(t, state), extra...))
		work, run := overlapWork(t)
		var stderr strings.Builder
		x := exec.Command("bash", scriptPath(t, "benchlock.sh"), "timed", work, run, "x", "0")
		x.Env = env
		x.Stderr = &stderr
		if err := x.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = x.Process.Kill() })
		for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
			// The lock is taken, and the power checked when the job queued and once it was admitted:
			// the lead has begun, so a change of the power from now on reaches the lead.
			if _, err := os.Stat(filepath.Join(state, "benchlock", "owner")); err == nil && reads() >= 2 {
				break
			}
			if time.Since(begin) > 20*time.Second {
				t.Fatal("the job never took the lock")
			}
		}
		return x, &stderr, set, run
	}
	t.Run("battery during the lead", func(t *testing.T) {
		// The probe reads AC for the checks when the job queues and when it is admitted, and battery
		// from the first reading of the lead on.
		state := t.TempDir()
		dir := t.TempDir()
		probe := filepath.Join(dir, "probe.sh")
		write(t, probe, `#!/usr/bin/env bash
n=$(cat "$0.n" 2>/dev/null || echo 0); n=$((n + 1)); echo "$n" > "$0.n"
if [ "$n" -le 2 ]; then src='AC Power'; else src='Battery Power'; fi
printf "Now drawing from '%s'\n -InternalBattery-0 (id=1)\t70%%; charging; 1:00 remaining present: true\n" "$src"
`, 0o755)
		env := append(scriptEnv(t, state), "SXIR_POWER_CMD="+probe, "BENCHLOCK_POWER_LEAD=60", "BENCHLOCK_POWER_POLL=1")
		work, run := overlapWork(t)
		code, stderr := runBenchlock(t, env, "timed", work, run, "x", "0")
		if code != 75 || !strings.Contains(stderr, "not started") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
		if b, _ := os.ReadFile(filepath.Join(run, "events")); len(b) > 0 {
			t.Errorf("the command ran: %q", b)
		}
		if log := powerLog(state); !strings.Contains(log, "refused (lead): timed.") || !strings.Contains(log, "on battery (70%)") {
			t.Errorf("benchlock-power.log: %q", log)
		}
		queueEmpty(t, "a job refused in its lead", state)
	})
	t.Run("queue-status during the lead", func(t *testing.T) {
		// queue-status.sh flags a timed job that waits on such power; a signal ends the lead and
		// gives the lock back.
		state := t.TempDir()
		x, _, set, run := lead(t, state, "BENCHLOCK_POWER_LEAD=60", "BENCHLOCK_POWER_POLL=60")
		set("Battery Power", 70)
		env := x.Env
		if out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh")); err == nil ||
			!strings.Contains(out, "POWER: 1 timed job(s) queued or running while the machine is on battery (70%)") {
			t.Errorf("queue-status.sh during the lead: %v\n%s", err, out)
		}
		if err := x.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		_ = waitExit(t, x)
		if b, _ := os.ReadFile(filepath.Join(run, "events")); len(b) > 0 {
			t.Errorf("the command ran: %q", b)
		}
		queueEmpty(t, "a job signalled in its lead", state)
	})
	t.Run("the lead holds", func(t *testing.T) {
		state := t.TempDir()
		env, _ := powerProbe(t, append(scriptEnv(t, state), "BENCHLOCK_POWER_LEAD=2", "BENCHLOCK_POWER_POLL=1"))
		work, run := overlapWork(t)
		begin := time.Now()
		if code, stderr := runBenchlock(t, env, "timed", work, run, "x", "0"); code != 0 {
			t.Errorf("exit %d (stderr %q) on power that held", code, stderr)
		}
		if d := time.Since(begin); d < 2*time.Second {
			t.Errorf("the job ended after %v, before its lead of 2s", d)
		}
		if ev := events(t, run); !slices.Contains(ev, "end x") {
			t.Errorf("the command did not run: %q", ev)
		}
		queueEmpty(t, "a job after its lead", state)
	})
	t.Run("the naps count the lead", func(t *testing.T) {
		// The lead is counted in naps, not by the clock: a sleep that records its nap in the events
		// and returns at once shows the naps that make up a lead of 2 s polled every 1 s. A lead timed
		// by bash's whole-second SECONDS would nap again and again until the clock moved on. Each nap
		// records the process that took it: the lead naps in benchlock.sh itself and comes first, while
		// the power sampler of the run naps in a subshell, so its naps are told apart from the lead's.
		state := t.TempDir()
		env, _ := powerProbe(t, append(scriptEnv(t, state), "BENCHLOCK_POWER_LEAD=2", "BENCHLOCK_POWER_POLL=1"))
		work, run := overlapWork(t)
		bin := t.TempDir()
		write(t, filepath.Join(bin, "sleep"), "#!/bin/sh\necho \"nap $1 $PPID\" >> "+strconv.Quote(filepath.Join(run, "events"))+"\nexec /bin/sleep 0.01\n", 0o755)
		stubbed := false
		for i, e := range env {
			if p, ok := strings.CutPrefix(e, "PATH="); ok {
				env[i], stubbed = "PATH="+bin+string(os.PathListSeparator)+p, true
			}
		}
		if !stubbed {
			t.Fatal("no PATH in the environment of the scripts")
		}
		if code, stderr := runBenchlock(t, env, "timed", work, run, "x", "0"); code != 0 {
			t.Errorf("exit %d (stderr %q) on power that held", code, stderr)
		}
		ev := events(t, run)
		if !slices.Contains(ev, "start x") {
			t.Fatalf("the command did not run: %q", ev)
		}
		var lead []string
		leader := ""
		for _, e := range ev {
			rest, ok := strings.CutPrefix(e, "nap ")
			if !ok {
				continue
			}
			length, pid, _ := strings.Cut(rest, " ")
			if length == "0.1" {
				continue // a poll of the queue (SXIR_QUEUE_POLL), which benchlock.sh takes before the lead
			}
			if leader == "" {
				leader = pid
			}
			if pid == leader {
				lead = append(lead, length)
			}
		}
		if !slices.Equal(lead, []string{"1", "1"}) {
			t.Errorf("the lead took naps of %q (events %q), want two naps of 1 s", lead, ev)
		}
		queueEmpty(t, "a job after its lead", state)
	})
	t.Run("unknown", func(t *testing.T) {
		state := t.TempDir()
		env := append(scriptEnv(t, state), "SXIR_POWER_CMD=none")
		work, run := overlapWork(t)
		if code, stderr := runBenchlock(t, env, "timed", work, run, "x", "0"); code != 0 {
			t.Errorf("exit %d (stderr %q) with no power probe", code, stderr)
		}
		log := powerLog(state)
		if !strings.Contains(log, "unknown (queued): timed.") || !strings.Contains(log, "runs without a power check") ||
			!strings.Contains(log, "unchecked: timed.") {
			t.Errorf("benchlock-power.log: %q", log)
		}
		logs, _ := filepath.Glob(filepath.Join(state, "power", "timed.*.log"))
		if len(logs) != 1 {
			t.Fatalf("the readings of an unchecked run are not kept: %v", logs)
		}
		if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), "source=unknown charge=- probe=none") {
			t.Errorf("the readings of an unchecked run: %q", b)
		}
	})
	t.Run("test probe needs SXIR_POWER_TEST", func(t *testing.T) {
		state := t.TempDir()
		lib := scriptPath(t, "lib.sh")
		probe := func(env []string) string {
			t.Helper()
			out, err := runIn(t, ".", env, "bash", "-c", `. "$1"; sxir_power`, "_", lib)
			if err != nil {
				t.Fatalf("sxir_power: %v\n%s", err, out)
			}
			return strings.TrimSpace(out)
		}
		env := scriptEnv(t, state)
		if out := probe(env); out != "source=ac charge=100 probe=test" {
			t.Errorf("sxir_power with the test probe: %q", out)
		}
		var without []string
		for _, kv := range env {
			if !strings.HasPrefix(kv, "SXIR_POWER_TEST=") {
				without = append(without, kv)
			}
		}
		if out := probe(without); strings.Contains(out, "probe=test") {
			t.Errorf("sxir_power used SXIR_POWER_CMD without SXIR_POWER_TEST: %q", out)
		}
	})
	t.Run("sampler dies with a killed wrapper", func(t *testing.T) {
		state := t.TempDir()
		env, _ := powerProbe(t, append(scriptEnv(t, state), "BENCHLOCK_POWER_POLL=1"))
		work, run := overlapWork(t)
		hold := filepath.Join(run, "release")
		t.Cleanup(func() { write(t, hold, "", 0o644) })
		x := startScript(t, append(env, "WORK_HOLD="+hold), scriptPath(t, "benchlock.sh"), "timed", work, run, "x", "0")
		waitEvent(t, run, "start x")
		logs, _ := filepath.Glob(filepath.Join(state, "power", "timed.*.log"))
		if len(logs) != 1 {
			t.Fatalf("power logs: %v", logs)
		}
		if err := x.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = x.Wait()
		// A sampler already asleep may write one more reading; after that the log must stay still.
		time.Sleep(2500 * time.Millisecond)
		before, _ := os.ReadFile(logs[0])
		time.Sleep(2500 * time.Millisecond)
		if after, _ := os.ReadFile(logs[0]); len(after) != len(before) {
			t.Errorf("the sampler outlived the killed wrapper: %q, then %q", before, after)
		}
	})
	t.Run("shared", func(t *testing.T) {
		state := t.TempDir()
		env, set := powerProbe(t, append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared"))
		set("Battery Power", 10)
		work, run := overlapWork(t)
		if code, stderr := runBenchlock(t, env, "gate", work, run, "s", "0"); code != 0 {
			t.Errorf("a shared job on battery exited %d (stderr %q)", code, stderr)
		}
		if log := powerLog(state); log != "" {
			t.Errorf("benchlock-power.log of a shared job: %q", log)
		}
		if _, err := os.Stat(filepath.Join(state, "power")); !os.IsNotExist(err) {
			t.Errorf("a shared job wrote power readings: %v", err)
		}
	})
}
