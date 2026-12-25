//go:build unix

package archtest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// liveStub stands in for hack/gate.sh in the tests of the live record. It names GATE_STEP_WRAP, so run-gate.sh
// treats it as a gate whose steps are jobs of their own. With GATE_SLEEP set it runs one step that sleeps that
// long, through the step wrapper when there is one (testslot.sh for code), and the step writes its pid to
// GATE_STEP_PID first. With GATE_IGNORE_TERM=1 the gate and its step ignore TERM.
const liveStub = `#!/usr/bin/env bash
[ -z "${GATE_IGNORE_TERM:-}" ] || trap '' TERM
sum=
while [ $# -gt 0 ]; do case $1 in --summary) sum=$2; shift 2 ;; --base) shift 2 ;; *) shift ;; esac; done
if [ -n "${GATE_SLEEP:-}" ]; then
  step="echo \$\$ > '$GATE_STEP_PID'; exec sleep $GATE_SLEEP"
  if [ -n "${GATE_STEP_WRAP:-}" ]; then "$GATE_STEP_WRAP" bash -c "$step"; else bash -c "$step"; fi
fi
[ -z "$sum" ] || printf 'stub\texit 0\t0s\n' > "$sum"
exit 0
`

// liveRepo is a golden repository whose gate is liveStub, committed, on the branch fix/live, with the path of
// its worktree's live record (lib.sh sxir_gate_live_record).
type liveRepo struct {
	*goldenRepo
	live string
}

func newLiveRepo(t *testing.T) *liveRepo {
	t.Helper()
	r := &liveRepo{goldenRepo: newGoldenRepo(t)}
	r.branch("fix/live")
	write(t, filepath.Join(r.work, "hack", "gate.sh"), liveStub, 0o755)
	r.commit("Use the stub gate of the live record")
	top := strings.TrimSpace(mustRun(t, r.work, r.env, "git", "rev-parse", "--show-toplevel"))
	r.live = strings.TrimSpace(mustRun(t, r.work, r.env, "bash", "-c", `. "$0" && sxir_gate_live_record "$1"`,
		filepath.Join(r.work, ".agents", "scripts", "lib.sh"), top))
	if want := filepath.Join(r.state, "gates", "live", strings.ReplaceAll(top, "/", "%2F")); r.live != want {
		t.Fatalf("sxir_gate_live_record %s = %s, want %s", top, r.live, want)
	}
	return r
}

func (r *liveRepo) liveRecord() string { return r.live }

// liveField reads one field (pid, start, pgid, gstart, tag, tip, log) of the live record; empty when there is none.
func (r *liveRepo) liveField(name string) string {
	b, err := os.ReadFile(r.live)
	if err != nil {
		return ""
	}
	for _, f := range strings.Fields(string(b)) {
		if v, ok := strings.CutPrefix(f, name+"="); ok {
			return v
		}
	}
	return ""
}

// lockedWriter writes to a buffer under a mutex, so that a test reads a gate's output while the gate writes it.
type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

// backgroundGate starts run-gate.sh code in the background; wait returns its output and exit status.
type backgroundGate struct {
	cmd  *exec.Cmd
	mu   sync.Mutex
	out  bytes.Buffer
	done chan struct{}
	err  error
}

func (r *liveRepo) startGate(env []string, args ...string) *backgroundGate {
	r.t.Helper()
	all := append([]string{filepath.Join(r.work, ".agents", "scripts", "run-gate.sh"), "-w", r.work}, args...)
	g := &backgroundGate{done: make(chan struct{})}
	// A plain exec.Cmd: the gate runs for most of the test, and a childexec slot held that long would leave none
	// for the commands that the test runs beside it.
	g.cmd = exec.Command("bash", all...)
	// A session of its own: a signal that a faulty run-gate.sh sent to its own group (pid 0) would reach only it, and
	// without a controlling terminal, its job control (set -m) is never stopped for the terminal.
	g.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	g.cmd.Dir = r.work
	g.cmd.Env = append(append([]string{}, r.env...), env...)
	w := lockedWriter{&g.mu, &g.out}
	g.cmd.Stdout = w
	g.cmd.Stderr = w
	if err := g.cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	go func() { g.err = g.cmd.Wait(); close(g.done) }()
	r.t.Cleanup(func() {
		select {
		case <-g.done:
		default:
			// TERM, and then KILL to its group, so that a failed test does not hang on a gate that ignores TERM; the
			// reaper (reapProcesses) then names and kills what the gate left.
			g.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-g.done:
			case <-time.After(30 * time.Second):
				syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL)
				<-g.done
			}
		}
	})
	return g
}

// output is what the gate printed so far.
func (g *backgroundGate) output() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.out.String()
}

// wait waits up to d for the gate to end and returns its output and exit code.
func (g *backgroundGate) wait(t *testing.T, d time.Duration) (string, int) {
	t.Helper()
	select {
	case <-g.done:
	case <-time.After(d):
		t.Fatalf("run-gate.sh did not end within %v:\n%s", d, g.output())
	}
	var ee *exec.ExitError
	switch {
	case g.err == nil:
		return g.output(), 0
	case errors.As(g.err, &ee):
		return g.output(), ee.ExitCode()
	default:
		t.Fatalf("run-gate.sh: %v", g.err)
		return "", -1
	}
}

// waitFor polls cond every 100 ms for up to d.
func waitFor(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	for begin := time.Now(); !cond(); time.Sleep(100 * time.Millisecond) {
		if time.Since(begin) > d {
			t.Fatalf("timed out after %v waiting for %s", d, what)
		}
	}
}

// alive reports whether pid names a running process.
func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// stepRunning starts a gate whose one step sleeps through testslot.sh, and waits until the step runs and the live
// record names the gate's group. It returns the gate and the pid of the step.
func (r *liveRepo) stepRunning(tag string, env ...string) (*backgroundGate, int) {
	r.t.Helper()
	return r.stepRunningAt(tag, "code", env...)
}

// stepRunningAt is stepRunning at a gate level: code runs the step through testslot.sh, docs directly.
func (r *liveRepo) stepRunningAt(tag, level string, env ...string) (*backgroundGate, int) {
	r.t.Helper()
	pidFile := filepath.Join(r.state, tag+".step")
	g := r.startGate(append([]string{"GATE_SLEEP=300", "GATE_STEP_PID=" + pidFile}, env...), "-t", tag, level)
	var pid int
	for begin := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		if b, err := os.ReadFile(pidFile); err == nil {
			if pid, err = strconv.Atoi(strings.TrimSpace(string(b))); err == nil && r.liveField("pgid") != "" {
				return g, pid
			}
		}
		if time.Since(begin) > 60*time.Second {
			log, _ := os.ReadFile(filepath.Join(r.state, "gates", tag+".log"))
			r.t.Fatalf("the step of gate %s did not start within 60s\nrun-gate.sh:\n%s\ngate log:\n%s", tag, g.output(), log)
		}
	}
}

// queueLeft reports the testslot records left in the state: waiter records of the heavy and the light lanes, and
// slots, whose directory testslot.sh removes on release (a slot left by a holder that is gone counts too).
func queueLeft(t *testing.T, state string) []string {
	t.Helper()
	var left []string
	for _, q := range []string{"queue", filepath.Join("light", "queue")} {
		if es, err := os.ReadDir(filepath.Join(state, "slots", q)); err == nil {
			for _, e := range es {
				left = append(left, filepath.Join("slots", q, e.Name()))
			}
		}
	}
	if ms, err := filepath.Glob(filepath.Join(state, "slots", "[0-9]*")); err == nil {
		for _, m := range ms {
			if fi, err := os.Stat(m); err == nil && fi.IsDir() {
				left = append(left, "slot "+m)
			}
		}
	}
	return left
}

// noLive fails the test when the worktree still has a live record.
func (r *liveRepo) noLive(what string) {
	r.t.Helper()
	if b, err := os.ReadFile(r.live); err == nil {
		r.t.Errorf("%s left its live record: %s", what, b)
	}
}

// TestRunGateRefusesASecondGateOfTheSameTip checks that run-gate.sh refuses a gate in a worktree that already has a
// live gate of the same tip, with exit 2 and the running gate's tag, and leaves that gate and its record alone.
func TestRunGateRefusesASecondGateOfTheSameTip(t *testing.T) {
	r := newLiveRepo(t)
	first, step := r.stepRunning("live-a")
	tip := r.rev("HEAD")
	out, err := r.runGate(nil, "-t", "live-b", "code")
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 2 {
		t.Fatalf("a second gate of the same tip: %v, want exit 2\n%s", err, out)
	}
	if !strings.Contains(out, "a gate of this tip ("+tip+") already runs") || !strings.Contains(out, "tag live-a") {
		t.Errorf("the refusal does not name the running gate:\n%s", out)
	}
	if got := r.liveField("tag"); got != "live-a" {
		t.Errorf("the live record names tag %q after the refusal, want live-a", got)
	}
	if !alive(step) {
		t.Errorf("the refused gate stopped the running one")
	}
	first.cmd.Process.Signal(syscall.SIGTERM)
	if out, code := first.wait(t, 60*time.Second); code == 0 {
		t.Errorf("the stopped gate exited 0:\n%s", out)
	}
	waitFor(t, 10*time.Second, "the stopped step to end", func() bool { return !alive(step) })
	if _, err := os.Stat(r.liveRecord()); err == nil {
		t.Errorf("the stopped gate left its live record")
	}
}

// TestRunGateSupersedesAnOlderTip checks that a gate of a newer tip stops the live gate of an older tip in the same
// worktree and runs: the old gate's step ends and its testslot.sh records go, the old run says it was superseded,
// gates/superseded.log names both tips, and the new gate passes and leaves no live record.
func TestRunGateSupersedesAnOlderTip(t *testing.T) {
	r := newLiveRepo(t)
	old := r.rev("HEAD")
	// The HEAD watch of the old gate looks only after the new gate has superseded it.
	first, step := r.stepRunning("live-old", "SXIR_GATE_HEAD_POLL=600")
	r.writeFile("note.txt", "a newer tip\n")
	r.commit("Move the tip")
	tip := r.rev("HEAD")
	out, err := r.runGate(nil, "-t", "live-new", "code")
	if err != nil {
		t.Fatalf("the gate of the newer tip: %v\n%s", err, out)
	}
	if !strings.Contains(out, "superseding the gate of tip "+old) {
		t.Errorf("the new gate does not say what it superseded:\n%s", out)
	}
	oldOut, code := first.wait(t, 60*time.Second)
	if code == 0 || !strings.Contains(oldOut, "superseded by tip "+tip) {
		t.Errorf("the superseded gate exited %d, want non-zero with the superseding tip:\n%s", code, oldOut)
	}
	if alive(step) {
		t.Errorf("the superseded gate's step %d still runs", step)
	}
	if left := queueLeft(t, r.state); len(left) > 0 {
		t.Errorf("the superseded gate left testslot records: %v", left)
	}
	log, err := os.ReadFile(filepath.Join(r.state, "gates", "superseded.log"))
	if err != nil || !strings.Contains(string(log), "tip "+old+" (tag live-old") || !strings.Contains(string(log), "superseded by tip "+tip+" (tag live-new") {
		t.Errorf("gates/superseded.log does not name both gates (%v):\n%s", err, log)
	}
	if _, err := os.Stat(r.liveRecord()); err == nil {
		t.Errorf("the new gate left its live record")
	}
	r.mustExist(r.recordPath("fix/live"))
}

// TestRunGateReplacesAStaleLiveRecord checks that a live record whose gate is gone does not hold the worktree: a
// record naming a pid that has ended, and one naming a live pid that another process took (its start time differs),
// are both replaced, and the gate runs.
func TestRunGateReplacesAStaleLiveRecord(t *testing.T) {
	r := newLiveRepo(t)
	tip := r.rev("HEAD")
	gone := childexec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	me := strconv.Itoa(os.Getpid())
	// Each record names another tip, so that a record taken for live would be superseded: its pid and group signalled.
	cases := []struct{ name, record string }{
		{"ended pid", "pid=" + strconv.Itoa(gone.Process.Pid) + " start=Thu_Jan_1_00:00:00_2026 tag=stale tip=0000"},
		{"reused pid", "pid=" + me + " start=Thu_Jan_1_00:00:00_2026 pgid=" + me + " gstart=Thu_Jan_1_00:00:00_2026 tag=stale tip=0000"},
		{"live pid of another command", "pid=" + me + " start=" + lstartUTC(t, os.Getpid()) + " tag=stale tip=0000"},
		{"pid 0 and group 1", "pid=0 start=x pgid=1 gstart=x tag=stale tip=0000"},
		{"pid 1", "pid=1 start=" + lstartUTC(t, 1) + " tag=stale tip=0000"},
		{"no start", "pid=" + me + " pgid=0 tag=stale tip=0000"},
		{"not a number", "pid=abc start=x pgid=-1 gstart=x tag=stale tip=0000"},
		{"garbage", "\x00\x01 not a record"},
		{"empty", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			write(t, r.live, c.record+"\n", 0o644)
			out, code := r.startGate(nil, "-t", "live-fresh", "code").wait(t, 60*time.Second)
			if code != 0 || strings.Contains(out, "superseding") {
				t.Fatalf("a gate beside a stale live record (%s) exited %d, want 0 without superseding:\n%s", c.name, code, out)
			}
			r.noLive("the gate")
			r.mustExist(r.recordPath(tip))
		})
	}
}

// lstartUTC is the start time of pid as lib.sh sxir_lstart_utc prints it.
func lstartUTC(t *testing.T, pid int) string {
	t.Helper()
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = append(os.Environ(), "TZ=UTC", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("ps -p %d: %v", pid, err)
	}
	return strings.Join(strings.Fields(string(out)), "_")
}

// TestRunGateCountsALiveGroupAsLive checks a live record whose run-gate.sh is gone while its gate's group is not (the
// script was killed): a gate of the same tip is refused while the group runs this worktree's hack/gate.sh with the
// recorded start, and a record whose group start differs is stale.
func TestRunGateCountsALiveGroupAsLive(t *testing.T) {
	r := newLiveRepo(t)
	tip := r.rev("HEAD")
	gone := childexec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	wt := strings.TrimSpace(mustRun(t, r.work, r.env, "git", "rev-parse", "--show-toplevel"))
	group := exec.Command("bash", "-c", "sleep 300; :", "x", filepath.Join(wt, "hack", "gate.sh"))
	group.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := group.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-group.Process.Pid, syscall.SIGKILL); group.Wait() })
	pg := strconv.Itoa(group.Process.Pid)
	dead := strconv.Itoa(gone.Process.Pid)
	write(t, r.live, "pid="+dead+" start=Thu_Jan_1_00:00:00_2026 pgid="+pg+" gstart="+lstartUTC(t, group.Process.Pid)+" tag=killed tip="+tip+" log=/dev/null\n", 0o644)
	out, code := r.startGate(nil, "-t", "live-b", "code").wait(t, 60*time.Second)
	if code != 2 || !strings.Contains(out, "tag killed") {
		t.Fatalf("a gate beside the live group of a killed run-gate.sh exited %d, want 2 naming it:\n%s", code, out)
	}
	write(t, r.live, "pid="+dead+" start=Thu_Jan_1_00:00:00_2026 pgid="+pg+" gstart=Thu_Jan_1_00:00:00_2026 tag=killed tip="+tip+" log=/dev/null\n", 0o644)
	if out, code := r.startGate(nil, "-t", "live-c", "code").wait(t, 60*time.Second); code != 0 {
		t.Fatalf("a gate beside a group whose start differs exited %d, want 0:\n%s", code, out)
	}
	if !alive(group.Process.Pid) {
		t.Errorf("a gate signalled a group that its record does not name")
	}
}

// TestRunGateKilledStopsItsGate checks that a gate whose run-gate.sh is killed (SIGKILL, no trap) does not run on:
// its watch stops the gate's group, whose step releases its testslot records, and removes the live record.
func TestRunGateKilledStopsItsGate(t *testing.T) {
	r := newLiveRepo(t)
	g, step := r.stepRunning("live-killed")
	if err := g.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	g.wait(t, 10*time.Second)
	waitFor(t, 30*time.Second, "the step of the killed gate to end", func() bool { return !alive(step) })
	waitFor(t, 30*time.Second, "the watch to remove the live record", func() bool {
		_, err := os.Stat(r.live)
		return err != nil
	})
	waitFor(t, 10*time.Second, "the testslot records to go", func() bool { return len(queueLeft(t, r.state)) == 0 })
}

// TestRunGateKilledWithItsGroupStopsItsGate checks a run-gate.sh killed with its whole process group (SIGKILL): the
// watch runs in a group of its own, so it stops the gate and removes the live record all the same.
func TestRunGateKilledWithItsGroupStopsItsGate(t *testing.T) {
	r := newLiveRepo(t)
	g, step := r.stepRunning("live-group")
	if err := syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	g.wait(t, 10*time.Second)
	waitFor(t, 30*time.Second, "the step of the killed gate to end", func() bool { return !alive(step) })
	waitFor(t, 30*time.Second, "the watch to remove the live record", func() bool {
		_, err := os.Stat(r.live)
		return err != nil
	})
	waitFor(t, 10*time.Second, "the testslot records to go", func() bool { return len(queueLeft(t, r.state)) == 0 })
}

// leaderlessGroup starts a process group whose leader ends at once and whose one member runs on: a bash whose command
// line holds names (sleep 300 when it is empty). It returns the group id and the member's pid.
func leaderlessGroup(t *testing.T, names string) (int, int) {
	t.Helper()
	lead := exec.Command("bash", "-c", `bash -c 'sleep 300; :' x "$1" > /dev/null 2>&1 & echo $!`, "_", names)
	if names == "" {
		lead = exec.Command("bash", "-c", "sleep 300 > /dev/null 2>&1 & echo $!")
	}
	lead.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := lead.Output()
	if err != nil {
		t.Fatal(err)
	}
	member, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatal(err)
	}
	pg := lead.Process.Pid
	t.Cleanup(func() { syscall.Kill(-pg, syscall.SIGKILL) })
	return pg, member
}

// TestRunGateJudgesALeaderlessGroup checks a live record whose run-gate.sh and group leader are gone while the group
// is not: it counts as live only while the record is newer than the machine's start and a process of the group names
// the worktree followed by '/'. A record from before the start, or one whose group names no such path (another
// command, or a worktree whose path only starts with this one's), is stale, and its group is left alone.
func TestRunGateJudgesALeaderlessGroup(t *testing.T) {
	r := newLiveRepo(t)
	tip := r.rev("HEAD")
	wt := strings.TrimSpace(mustRun(t, r.work, r.env, "git", "rev-parse", "--show-toplevel"))
	gone := childexec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name, names string
		fresh       bool
		want        int
	}{
		{"fresh record naming the worktree", filepath.Join(wt, "hack", "gate.sh"), true, 2},
		{"record from before the start", filepath.Join(wt, "hack", "gate.sh"), false, 0},
		{"fresh record naming nothing", "", true, 0},
		{"fresh record naming a longer worktree", wt + "-r2/hack/gate.sh", true, 0},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pg, member := leaderlessGroup(t, c.names)
			write(t, r.live, "pid="+strconv.Itoa(gone.Process.Pid)+" start=Thu_Jan_1_00:00:00_2026 pgid="+strconv.Itoa(pg)+
				" gstart=Thu_Jan_1_00:00:00_2026 tag=leaderless tip="+tip+" log=/dev/null\n", 0o644)
			if !c.fresh {
				if err := os.Chtimes(r.live, old, old); err != nil {
					t.Fatal(err)
				}
			}
			out, code := r.startGate(nil, "-t", "live-"+strconv.Itoa(i), "code").wait(t, 60*time.Second)
			if code != c.want || (c.want == 2) != strings.Contains(out, "tag leaderless") {
				t.Fatalf("exit %d, want %d:\n%s", code, c.want, out)
			}
			if !alive(member) {
				t.Errorf("a gate signalled the group of the record")
			}
			if c.want == 0 {
				r.noLive("the gate")
			}
		})
	}
}

// TestRunGateSignalsStopItsGate checks that INT and HUP to run-gate.sh stop its gate as TERM does: the step ends and
// releases its testslot records, run-gate.sh exits non-zero, and it leaves no live record and no record of its tip.
func TestRunGateSignalsStopItsGate(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			// A signal ignored here is ignored in run-gate.sh too (bash cannot trap one ignored on entry).
			if signal.Ignored(sig) {
				t.Skipf("%v is ignored in this process", sig)
			}
			r := newLiveRepo(t)
			g, step := r.stepRunning("live-sig")
			if err := g.cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			out, code := g.wait(t, 60*time.Second)
			if code == 0 {
				t.Errorf("run-gate.sh exited 0 after %v:\n%s", sig, out)
			}
			if alive(step) {
				t.Errorf("the step still runs after %v to run-gate.sh", sig)
			}
			if left := queueLeft(t, r.state); len(left) > 0 {
				t.Errorf("the stopped gate left testslot records: %v", left)
			}
			r.noLive("the stopped gate")
			r.mustNotExist(r.recordPath("HEAD"))
		})
	}
}

// TestRunGateKillsNothing checks a superseded gate that does not end on TERM: the newer gate sends TERM, waits
// SXIR_GATE_SUPERSEDE_WAIT seconds, and exits 1 saying that nothing was killed, while the older gate, its step and its
// live record stay.
func TestRunGateKillsNothing(t *testing.T) {
	r := newLiveRepo(t)
	first, step := r.stepRunningAt("live-stubborn", "docs", "GATE_IGNORE_TERM=1", "SXIR_GATE_HEAD_POLL=600")
	oldPid := r.liveField("pid")
	pg, err := strconv.Atoi(r.liveField("pgid"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-pg, syscall.SIGKILL); first.wait(t, 60*time.Second) })
	r.writeFile("note.txt", "a newer tip\n")
	r.commit("Move the tip")
	out, code := r.startGate([]string{"SXIR_GATE_SUPERSEDE_WAIT=3"}, "-t", "live-new", "docs").wait(t, 60*time.Second)
	if code != 1 || !strings.Contains(out, "nothing was killed") {
		t.Fatalf("a gate superseding one that ignores TERM exited %d, want 1 saying nothing was killed:\n%s", code, out)
	}
	if !alive(step) {
		t.Errorf("the older gate's step was stopped")
	}
	if got := r.liveField("pid"); got != oldPid {
		t.Errorf("the live record names pid %q, want the older gate's %s", got, oldPid)
	}
}

// TestRunGateChecksHeadAtTheEnd checks a gate that ends before its watch looks at HEAD again: HEAD moved meanwhile,
// so run-gate.sh exits 3 and records no pass for either tip.
func TestRunGateChecksHeadAtTheEnd(t *testing.T) {
	r := newLiveRepo(t)
	old := r.rev("HEAD")
	pidFile := filepath.Join(r.state, "end.step")
	g := r.startGate([]string{"GATE_SLEEP=3", "GATE_STEP_PID=" + pidFile, "SXIR_GATE_HEAD_POLL=600"}, "-t", "live-end", "docs")
	waitFor(t, 30*time.Second, "the step", func() bool { _, err := os.Stat(pidFile); return err == nil })
	r.writeFile("note.txt", "a newer tip\n")
	r.commit("Move the tip")
	out, code := g.wait(t, 60*time.Second)
	if code != 3 || !strings.Contains(out, "the worktree moved from "+old) {
		t.Fatalf("a gate whose HEAD moved before its end exited %d, want 3:\n%s", code, out)
	}
	r.mustNotExist(r.recordPath(old))
	r.mustNotExist(r.recordPath("HEAD"))
	r.noLive("the gate")
}

// TestRunGateRejectsABadPoll checks that SXIR_GATE_HEAD_POLL is checked before any gate starts: 0, 00 and a word are
// refused, and no live record is written.
func TestRunGateRejectsABadPoll(t *testing.T) {
	r := newLiveRepo(t)
	for _, v := range []string{"0", "00", "soon"} {
		out, code := r.startGate([]string{"SXIR_GATE_HEAD_POLL=" + v}, "-t", "live-poll", "docs").wait(t, 30*time.Second)
		if code == 0 || !strings.Contains(out, "SXIR_GATE_HEAD_POLL must be") || strings.Contains(out, "log ") {
			t.Errorf("SXIR_GATE_HEAD_POLL=%s: exit %d, want a refusal before the gate:\n%s", v, code, out)
		}
		r.noLive("a refused run")
	}
}

// TestRunGateStopsWhenHeadMoves checks that a gate whose worktree's HEAD leaves the tip while it runs is stopped,
// with its step, and that run-gate.sh exits 3, names both tips, and records no pass.
func TestRunGateStopsWhenHeadMoves(t *testing.T) {
	r := newLiveRepo(t)
	old := r.rev("HEAD")
	g, step := r.stepRunning("live-move", "SXIR_GATE_HEAD_POLL=1")
	r.writeFile("note.txt", "a newer tip\n")
	r.commit("Move the tip")
	tip := r.rev("HEAD")
	out, code := g.wait(t, 60*time.Second)
	if code != 3 || !strings.Contains(out, "the worktree moved from "+old+" to "+tip+" during the gate") {
		t.Fatalf("a gate whose HEAD moved exited %d, want 3 with both tips:\n%s", code, out)
	}
	waitFor(t, 10*time.Second, "the stopped step to end", func() bool { return !alive(step) })
	if left := queueLeft(t, r.state); len(left) > 0 {
		t.Errorf("the stopped gate left testslot records: %v", left)
	}
	r.mustNotExist(r.recordPath("fix/live"))
	r.mustNotExist(r.recordPath(old))
	r.noLive("the stopped gate")
}
