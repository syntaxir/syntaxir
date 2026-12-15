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

// TestManyWaitersLeaveTheLocksFree checks that the waiters of a full machine do not delay the first job: with a
// landing train's job first in line and 40 others behind it, only the first job asks for the locks at each
// poll. It counts the lock calls (each is one perl with a flock) over five polls of the first job, and those that
// the first job needs from the moment the room comes.
func TestManyWaitersLeaveTheLocksFree(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const waiters = 40
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_CLASS=heavy", "TESTSLOT_N=4")
	env, log := countingTool(t, env, "perl")
	holder, hstart := liveJob(t)
	hold(t, mem, holder, hstart, strconv.Itoa(32*gbytes), "12", "alone")
	arrived := func(c *exec.Cmd) bool {
		_, err := os.Stat(filepath.Join(mem, "reserve", "waiters", strconv.Itoa(c.Process.Pid)))
		return err == nil
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for begin := time.Now(); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Since(begin) > 3*time.Minute {
				t.Fatalf("not within 3 minutes: %s", what)
			}
		}
	}
	wt := filepath.Join(state, "wt", "train-a")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	started := filepath.Join(state, "started")
	first := startScript(t, append(slices.Clone(env), "SXIR_TRAIN=a"), "-c", `cd "$1" && shift && exec bash "$@"`, "_", wt,
		scriptPath(t, "testslot.sh"), "touch", started)
	until("the train's job waits", func() bool { return arrived(first) })
	var jobs []*exec.Cmd
	for range waiters {
		c := startScript(t, env, scriptPath(t, "testslot.sh"), "sleep", "60")
		jobs = append(jobs, c)
	}
	t.Cleanup(func() {
		for _, c := range jobs {
			_ = c.Process.Signal(os.Interrupt)
		}
		for _, c := range jobs {
			_ = c.Wait()
		}
	})
	until("every job waits for memory", func() bool { return !slices.ContainsFunc(jobs, func(c *exec.Cmd) bool { return !arrived(c) }) })
	// locks returns the lock calls of the first job and of all others since the log had skip lines.
	locks := func(skip int) (own, others int) {
		for _, l := range calls(t, log, "flock")[skip:] {
			if strings.HasPrefix(l, fmt.Sprintf("%d ", first.Process.Pid)) {
				own++
			} else {
				others++
			}
		}
		return own, others
	}
	time.Sleep(2 * time.Second)
	skip := len(calls(t, log, "flock"))
	// A poll of the first job is two lock calls: the claim lock and the reservation lock.
	until("five polls of the first job", func() bool { own, _ := locks(skip); return own >= 10 })
	// The others ask once a minute each (mg_look_max); a job that polled the locks would ask five times.
	if _, others := locks(skip); others > waiters {
		t.Errorf("%d waiters asked for the locks %d times in five polls of the first job, want at most %d", waiters, others, waiters)
	}
	skip = len(calls(t, log, "flock"))
	if err := os.Remove(filepath.Join(mem, "reserve", "holders", holder)); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the train's job", first, time.Minute)
	if _, err := os.Stat(started); err != nil {
		t.Fatal(err)
	}
	// One poll may have begun before the room came, the next one starts the job, and its end takes the lock to release
	// the reservation and to note the history.
	if own, _ := locks(skip); own > 8 {
		t.Errorf("the first job asked for the locks %d times from the room to its end, want at most 8", own)
	}
}

// TestQueuedJobsDoNotCountAWindowAsAStall checks the look of the jobs behind the first one (testslot.sh must_wait): they
// wait for their turn without the claim lock, and the free slot that a measurement window keeps free does not count
// toward the stall backstop, so that they still start in their order when it ends.
func TestQueuedJobsDoNotCountAWindowAsAStall(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1", "TESTSLOT_STALL=3")
	env, log := countingTool(t, env, "perl")
	window := filepath.Join(state, "window")
	write(t, window, fmt.Sprintf("owner=t until=%d reason=test\n", time.Now().Add(time.Hour).Unix()), 0o644)
	work, run := overlapWork(t)
	var jobs []*exec.Cmd
	for i := range 4 {
		jobs = append(jobs, startScript(t, env, scriptPath(t, "testslot.sh"), work, run, fmt.Sprintf("j%d", i), "0.1"))
		waitRecords(t, state, i+1)
	}
	time.Sleep(6 * time.Second)
	if got := jobEvents(t, run); len(got) != 1 || got[0] != "" {
		t.Errorf("jobs ran while the window was open: %v", got)
	}
	for _, c := range jobs[1:] {
		if n := len(slices.DeleteFunc(calls(t, log, "LOCK_NB"), func(l string) bool { return !strings.HasPrefix(l, fmt.Sprintf("%d ", c.Process.Pid)) })); n > 0 {
			t.Errorf("a job behind the first one asked for the claim lock %d times", n)
		}
	}
	if err := os.Remove(window); err != nil {
		t.Fatal(err)
	}
	for _, c := range jobs {
		waitWithin(t, "a queued job", c, time.Minute)
	}
	var starts []string
	for _, e := range jobEvents(t, run) {
		if n, ok := strings.CutPrefix(e, "start "); ok {
			starts = append(starts, n)
		}
	}
	if want := []string{"j0", "j1", "j2", "j3"}; !slices.Equal(starts, want) {
		t.Errorf("the jobs started in the order %v, want %v", starts, want)
	}
	noStall(t, "window", state)
}
