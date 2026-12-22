//go:build sxir_long

package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// A queued exclusive job waits for the machine to drain, and the shared jobs queued behind it wait for it.
// The pass budget (SXIR_BENCHLOCK_PASSES, lib.sh sxir_pass_take) lets a shared job run before the exclusive
// job while it waits: that many jobs in all per exclusive job, and then no more until it has run.
func TestSharedJobsPassAQueuedExclusiveJobWithinTheBudget(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1", "SXIR_BENCHLOCK_PASSES=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	s1 := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "s1", work, run, "s1", "0")
	waitWorkEvent(t, run, "start s1", s1)
	x := benchlockClass(t, env, "exclusive", "x", work, run, "x", "0")
	waitQueued(t, state, "x")
	// s2 passes x: the budget has one pass, and it is s2's.
	s2 := benchlockClass(t, env, "shared", "s2", work, run, "s2", "0")
	waitWithin(t, "the shared job that passes the exclusive job", s2, 30*time.Second)
	// s3 finds the budget spent: it waits for the exclusive job, which waits for s1.
	s3 := benchlockClass(t, env, "shared", "s3", work, run, "s3", "0")
	waitQueued(t, state, "s3")
	time.Sleep(1500 * time.Millisecond)
	if ev := events(t, run); !slices.Contains(ev, "start s2") || slices.Contains(ev, "start s3") || slices.Contains(ev, "start x") {
		t.Fatalf("the events %v: s2 runs ahead of x; neither s3 nor x starts while s1 holds the machine", ev)
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{s1, x, s3} {
		waitWithin(t, "a job after the pass budget", c, 60*time.Second)
	}
	if ev := events(t, run); !before(ev, "end s1", "start x") || !before(ev, "end x", "start s3") {
		t.Errorf("the order is not s1, x, then s3 once the budget is spent: %v", ev)
	}
	if left := reservations(t, filepath.Join(state, "mem")); len(left) != 0 {
		t.Errorf("reservations are still held after the jobs ended: %v", left)
	}
	noStall(t, "a shared job that passes an exclusive job", state)
}

// The steps of a gate are separate jobs and each one takes a pass: a gate longer than the budget waits behind a queued
// exclusive job once the budget is spent, so the exclusive job is not held back by the length of the gate.
func TestGateStepsCountAgainstTheBudget(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=1", "SXIR_BENCHLOCK_PASSES=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	s1 := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "s1", work, run, "s1", "0")
	waitWorkEvent(t, run, "start s1", s1)
	x := benchlockClass(t, env, "exclusive", "x", work, run, "x", "0")
	waitQueued(t, state, "x")
	g1 := benchlockClass(t, env, "shared", "g1", work, run, "g1", "0")
	waitWithin(t, "the first step of the gate", g1, 30*time.Second)
	g2 := benchlockClass(t, env, "shared", "g2", work, run, "g2", "0")
	waitQueued(t, state, "g2")
	time.Sleep(1500 * time.Millisecond)
	if ev := events(t, run); slices.Contains(ev, "start g2") || slices.Contains(ev, "start x") {
		t.Fatalf("the events %v: the second step of the gate waits once the budget is spent, and x waits for s1", ev)
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{s1, x, g2} {
		waitWithin(t, "a job after the gate's budget", c, 60*time.Second)
	}
	if ev := events(t, run); !before(ev, "end x", "start g2") {
		t.Errorf("the second step of the gate started before the exclusive job ended: %v", ev)
	}
}

// A test slot claim passes a queued exclusive job the same way: a test run beside a shared holder runs before the
// timed job, and the claim that finds the budget spent waits for it.
func TestTestSlotClaimsPassAQueuedExclusiveJobWithinTheBudget(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_SHARED=3", "TESTSLOT_N=2", "SXIR_BENCHLOCK_PASSES=1")
	work, run := overlapWork(t)
	hold := filepath.Join(run, "hold")
	s1 := benchlockClass(t, append(slices.Clone(env), "WORK_HOLD="+hold), "shared", "s1", work, run, "s1", "0")
	waitWorkEvent(t, run, "start s1", s1)
	x := benchlockClass(t, env, "exclusive", "x", work, run, "x", "0")
	waitQueued(t, state, "x")
	t1 := startQueued(t, env, run, scriptPath(t, "testslot.sh"), work, run, "t1", "0")
	waitWithin(t, "the test claim that passes the exclusive job", t1, 30*time.Second)
	t2 := startScript(t, env, scriptPath(t, "testslot.sh"), work, run, "t2", "0")
	// A test slot job waits in slots/queue, not runs/, and polls once a second: give it time to claim.
	time.Sleep(3 * time.Second)
	if ev := events(t, run); !slices.Contains(ev, "start t1") || slices.Contains(ev, "start t2") || slices.Contains(ev, "start x") {
		t.Fatalf("the events %v: t1 passes x; t2 and x wait for s1", ev)
	}
	write(t, hold, "", 0o644)
	for _, c := range []*exec.Cmd{s1, x, t2} {
		waitWithin(t, "a job after the test claim", c, 60*time.Second)
	}
	if ev := events(t, run); !before(ev, "end x", "start t2") {
		t.Errorf("the test claim started before the exclusive job ended: %v", ev)
	}
}

// A test slot claim passes only the queued exclusive jobs that wait for the claims to drain: those ahead of every
// queued shared job. An exclusive job queued behind a shared one waits for that job first, so the claims take no pass
// of it, however many of them run, and once nothing ranks ahead of it they take its passes again.
func TestTestSlotClaimsPassOnlyTheExclusiveJobsFirstInLine(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=3", "SXIR_BENCHLOCK_PASSES=1", "SXIR_MEM_CLASS=light")
	runs := filepath.Join(state, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	// queued writes the runs/ record of a queued benchlock.sh job whose wrapper is a live process named like one.
	queued := func(tag, class, seq, start string) string {
		w := exec.Command("sh", "-c", "sleep 600; :", "benchlock.sh", tag, "cmd")
		if err := w.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Process.Kill(); _ = w.Wait() })
		pid := strconv.Itoa(w.Process.Pid)
		f := filepath.Join(runs, tag+"."+pid)
		write(t, f, fmt.Sprintf("state=queued seq=%s class=%s tag=%s wrapper=%s cwd=/ start=%s cmd=x\n", seq, class, tag, pid, start), 0o644)
		return f
	}
	claim := func(name string) error {
		c := exec.Command("bash", scriptPath(t, "testslot.sh"), "true")
		c.Env = env
		done := make(chan error, 1)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		go func() { done <- c.Wait() }()
		select {
		case err := <-done:
			return err
		case <-time.After(20 * time.Second):
			_ = c.Process.Kill()
			<-done
			return fmt.Errorf("%s still waits after 20s", name)
		}
	}
	s := queued("s", "shared", "1", "2026-01-01T00:00:00")
	queued("x", "exclusive", "2", "2026-01-01T00:00:01")
	for i := 1; i <= 3; i++ {
		if err := claim(fmt.Sprintf("claim %d behind the shared job", i)); err != nil {
			t.Fatalf("a claim with the exclusive job behind a queued shared job: %v", err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(state, "passes")); strings.Contains(string(b), "x.") {
		t.Errorf("the claims took passes of an exclusive job behind a queued shared job: %q", b)
	}
	// Without the shared job, the exclusive job is first in line: one claim passes it, and the next one waits.
	if err := os.Remove(s); err != nil {
		t.Fatal(err)
	}
	if err := claim("the claim that passes the exclusive job"); err != nil {
		t.Fatalf("the first claim past an exclusive job first in line: %v", err)
	}
	if err := claim("the claim past the budget"); err == nil {
		t.Errorf("a claim past the pass budget of an exclusive job first in line did not wait")
	}
}
