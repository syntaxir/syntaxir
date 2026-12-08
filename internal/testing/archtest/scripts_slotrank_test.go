package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The ranking of the test slot waiters (testslot.sh): a waiter that does not poll does not hold the waiters
// behind it.

// TestTestSlotPassesAWaiterThatDoesNotPoll checks the ranking of the slot waiters: a live waiter's record ahead
// in the queue holds a later waiter while it is touched, and once it has not been touched for TESTSLOT_STALE
// seconds the later waiter runs, long before the stall backstop, and leaves the record in place.
func TestTestSlotPassesAWaiterThatDoesNotPoll(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "TESTSLOT_STALE=2", "TESTSLOT_STALL=3600")
	pid, start := liveJob(t)
	q := filepath.Join(state, "slots", "queue")
	if err := os.MkdirAll(q, 0o755); err != nil {
		t.Fatal(err)
	}
	rec := filepath.Join(q, "000000000000."+pid)
	write(t, rec, pid+" "+start+"\n", 0o644)
	// The record is touched, as by a waiter that polls, until stop is closed.
	stop := make(chan struct{})
	touched := make(chan struct{})
	go func() {
		defer close(touched)
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
				now := time.Now()
				_ = os.Chtimes(rec, now, now)
			}
		}
	}()
	run := t.TempDir()
	done := filepath.Join(run, "done")
	c := exec.Command("bash", scriptPath(t, "testslot.sh"), "touch", done)
	c.Env = env
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill() })
	time.Sleep(4 * time.Second)
	if _, err := os.Stat(done); err == nil {
		t.Fatal("the later waiter ran while the waiter ahead of it polled")
	}
	close(stop)
	<-touched
	stopped := time.Now()
	if code := jobWait(t, c); code != 0 {
		t.Fatalf("testslot.sh exited %d", code)
	}
	if _, err := os.Stat(done); err != nil {
		t.Fatalf("the command did not run: %v", err)
	}
	if d := time.Since(stopped); d > 30*time.Second {
		t.Errorf("the later waiter ran %v after the record went stale, want within seconds", d)
	}
	if b, err := os.ReadFile(rec); err != nil || string(b) != fmt.Sprintf("%s %s\n", pid, start) {
		t.Errorf("the stale record was changed or removed: %q, %v", b, err)
	}
}
