package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
