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

// A heavy test slot job waits for the memory lease without the slot: while a long job holds the
// lease, a light job that arrives after the heavy one still gets the only slot and runs, and the
// heavy job runs once the lease is free. The lease holder is a fake: a live process that the lease
// record names, so that the test needs no long job. With the slot taken before the lease, the heavy
// job would sit on the only slot and the light job would wait behind the holder.
func TestHeavySlotJobLeavesTheSlotToALightJobWhileItWaitsForTheLease(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "SXIR_MEM_CLASS=heavy")
	run := t.TempDir()
	work := filepath.Join(run, "work.sh")
	write(t, work, "#!/usr/bin/env bash\necho \"start $2\" >> \"$1/events\"\nsleep 0.2\necho \"end $2\" >> \"$1/events\"\n", 0o755)

	// The fake holder, with the record the lease script reads: "pid job".
	holder := exec.Command("sleep", "300")
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = holder.Process.Kill(); _, _ = holder.Process.Wait() })
	lease := filepath.Join(state, "mem", "lease")
	if err := os.MkdirAll(filepath.Join(lease, "queue"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(lease, "holder"), fmt.Sprintf("%d fake\n", holder.Process.Pid), 0o644)

	start := func(tag string, extra ...string) *exec.Cmd {
		c := exec.Command("bash", scriptPath(t, "testslot.sh"), work, run, tag)
		c.Env = append(slices.Clone(env), extra...)
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Process.Kill() })
		return c
	}
	heavy := start("heavy")
	// The heavy job has its place in the lease queue before the light job starts.
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if m, _ := filepath.Glob(filepath.Join(lease, "queue", "*")); len(m) == 1 {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the heavy job took no ticket")
		}
	}
	light := start("light", "SXIR_MEM_CLASS=light")
	if code := leaseWait(t, light); code != 0 {
		t.Fatalf("the light job exited %d", code)
	}
	ev := leaseEvents(t, run)
	if !slices.Contains(ev, "end light") || slices.Contains(ev, "start heavy") {
		t.Fatalf("the light job did not run first while the lease was held: %v", ev)
	}

	// The lease is free: the heavy job runs.
	_ = holder.Process.Kill()
	_, _ = holder.Process.Wait()
	if code := leaseWait(t, heavy); code != 0 {
		t.Fatalf("the heavy job exited %d", code)
	}
	if ev := leaseEvents(t, run); !(slices.Index(ev, "end light") >= 0 && slices.Index(ev, "end light") < slices.Index(ev, "start heavy")) || !slices.Contains(ev, "end heavy") {
		t.Errorf("the heavy job did not run after the light job: %v", ev)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "mem", "lease", "holder")); strings.TrimSpace(string(b)) != "" {
		t.Errorf("the lease is still held: %q", b)
	}
}

// leaseWait waits up to a minute for a started command and returns its exit status.
func leaseWait(t *testing.T, c *exec.Cmd) int {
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

// leaseEvents reads the start and end events of the work command, in order.
func leaseEvents(t *testing.T, run string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(run, "events"))
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
