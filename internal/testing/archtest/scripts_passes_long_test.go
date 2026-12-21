//go:build sxir_long

package archtest

import (
	"os/exec"
	"path/filepath"
	"slices"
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
