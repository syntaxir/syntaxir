//go:build unix

package archtest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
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
// GATE_STEP_PID first.
const liveStub = `#!/usr/bin/env bash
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

// liveField reads one field (pid, pgid, tag, tip, log) of the live record; empty when there is none.
func (r *liveRepo) liveField(name string) string {
	b, err := os.ReadFile(r.live)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(b))
	if i := strings.Index(line, " start="); i >= 0 {
		line = line[:i]
	}
	for _, f := range strings.Fields(line) {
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
			g.cmd.Process.Signal(syscall.SIGTERM)
			<-g.done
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
	pidFile := filepath.Join(r.state, tag+".step")
	g := r.startGate(append([]string{"GATE_SLEEP=300", "GATE_STEP_PID=" + pidFile}, env...), "-t", tag, "code")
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

// queueLeft reports the testslot records left in the state: waiter records and held slots.
func queueLeft(t *testing.T, state string) []string {
	t.Helper()
	var left []string
	if es, err := os.ReadDir(filepath.Join(state, "slots", "queue")); err == nil {
		for _, e := range es {
			left = append(left, "slots/queue/"+e.Name())
		}
	}
	if ms, err := filepath.Glob(filepath.Join(state, "slots", "[0-9]*", "pid")); err == nil {
		for _, m := range ms {
			b, _ := os.ReadFile(m)
			if p, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && alive(p) {
				left = append(left, "held "+m)
			}
		}
	}
	return left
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
	cases := []struct{ name, pid, start string }{
		{"ended pid", strconv.Itoa(gone.Process.Pid), "Thu Jan  1 00:00:00 2026"},
		{"reused pid", strconv.Itoa(os.Getpid()), "Thu Jan  1 00:00:00 2026"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			write(t, r.liveRecord(), "pid="+c.pid+" pgid="+c.pid+" tag=stale tip="+tip+" log=/dev/null start="+c.start+"\n", 0o644)
			out, err := r.runGate(nil, "-t", "live-fresh", "code")
			if err != nil {
				t.Fatalf("a gate beside a stale live record (%s): %v\n%s", c.name, err, out)
			}
			if _, err := os.Stat(r.liveRecord()); err == nil {
				t.Errorf("the stale live record is still there after the gate")
			}
		})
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
	if _, err := os.Stat(r.liveRecord()); err == nil {
		t.Errorf("the stopped gate left its live record")
	}
}
