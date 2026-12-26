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
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The slots of the queues in the backfill of the barrier (hack/memguard-lib.sh mg_res_slot_room), driven through the
// queue scripts, with a job first in line of an earlier copy of the scripts: a job that passes the barrier's job may
// not take the slot that it needs once its memory frees, so that it starts by its shadow time; a waiter of an earlier
// copy records no lane, and its script names it.

// earlierTree lays out the queue scripts of the copy before the slot-aware backfill (testdata/queue-scripts-14d494b13)
// as a checkout of their own: .agents/scripts and hack, with the memguard source of this checkout, which that copy
// builds to the same binary.
func earlierTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, dir := range map[string]string{"lib.sh": ".agents/scripts", "testslot.sh": ".agents/scripts",
		"benchlock.sh": ".agents/scripts", "memguard-lib.sh": "hack", "memguard.sh": "hack"} {
		b, err := os.ReadFile(filepath.Join("testdata", "queue-scripts-14d494b13", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, dir, name), string(b), 0o755)
	}
	if err := os.MkdirAll(filepath.Join(root, "internal", "testing"), 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := filepath.Abs(filepath.Join(moduleRoot, "internal", "testing", "memguard"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src, filepath.Join(root, "internal", "testing", "memguard")); err != nil {
		t.Fatal(err)
	}
	// That copy counts the CPUs with getconf alone, which the tests hide (hideHostCPUCount): a getconf of its own
	// counts SXIR_CPU_COUNT for it.
	write(t, filepath.Join(root, "bin", "getconf"), "#!/bin/sh\necho \"${SXIR_CPU_COUNT:?}\"\n", 0o755)
	return root
}

// earlierEnv is env with the getconf of the earlier tree first on PATH.
func earlierEnv(env []string, tree string) []string {
	env = slices.Clone(env)
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + filepath.Join(tree, "bin") + ":" + strings.TrimPrefix(kv, "PATH=")
			return env
		}
	}
	return append(env, "PATH="+filepath.Join(tree, "bin"))
}

// waitWaiter returns once the job of the pid waits for memory (reserve/waiters/<pid>).
func waitWaiter(t *testing.T, state string, pid int, out *strings.Builder) {
	t.Helper()
	f := filepath.Join(state, "mem", "reserve", "waiters", fmt.Sprint(pid))
	for begin := time.Now(); time.Since(begin) < 60*time.Second; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(f); err == nil {
			return
		}
	}
	var files []string
	_ = filepath.Walk(state, func(p string, _ os.FileInfo, _ error) error {
		b, _ := os.ReadFile(p)
		files = append(files, p+": "+strings.TrimSpace(string(b)))
		return nil
	})
	t.Fatalf("the job %d never waited for memory:\n%s\nstate:\n%s", pid, out, strings.Join(files, "\n"))
}

// TestQueueSlotsKeepAnEarlierHeadsSlot runs, for testslot.sh and for shared benchlock.sh jobs with two slots (the
// test slots that TESTSLOT_N sets, and the shared holders that the earlier copy admits by default on 12 CPUs; the
// current copy admits as many as the CPU budget does), a
// holder H of 28 of the 32 GiB (time limit 10 minutes), a job O first in line of the earlier copy that needs 8, and
// current jobs J, J2 and J3 of 2 GiB with a time limit of an hour. J passes O (it leaves O its memory and a slot at O's
// shadow time, the deadline of H). J2 and J3 come while both slots are held. Once H ends, O must start before them: they
// would take the slot that O needs, and jobs like them would keep taking it while O polls.
func TestQueueSlotsKeepAnEarlierHeadsSlot(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	old := earlierTree(t)
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(name, func(t *testing.T) {
			state := t.TempDir()
			work, run := overlapWork(t)
			base := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_CLASS=heavy", "SXIR_CPU_COUNT=12",
				"TESTSLOT_N=2", "TESTSLOT_STALL=100000", "BENCHLOCK_CLASS=shared", "BENCHLOCK_STALL=100000")
			cur := filepath.Dir(scriptPath(t, name))
			start := func(dir, tag string, env ...string) (*exec.Cmd, *strings.Builder) {
				args := []string{filepath.Join(dir, name)}
				if name == "benchlock.sh" {
					args = append(args, tag)
				}
				// Each job keeps 2 threads (its history's runs), so that the threads leave room for all of them and
				// only the memory and the slots decide.
				key := "slot-aware job " + tag
				write(t, filepath.Join(state, "mem", "reserve", "history", historyName(key)), "1073741824 "+key+"\nclass heavy\ncpu 100/4\n", 0o644)
				c := exec.Command("bash", append(args, work, run, tag, "1")...)
				c.Env = append(slices.Clone(base), append(env, "SXIR_MEM_KEY="+key)...)
				if dir != cur {
					c.Env = earlierEnv(c.Env, old)
				}
				var out strings.Builder
				c.Stdout, c.Stderr = &out, &out
				if err := c.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
				return c, &out
			}
			holdH, holdJ := filepath.Join(run, "end-H"), filepath.Join(run, "end-J")
			h, hOut := start(cur, "H", "SXIR_MEM_RESERVE_GB=28", "SXIR_TIME_LIMIT=600", "WORK_HOLD="+holdH)
			waitEventOr(t, run, "start H", hOut)
			// O polls less often than the current jobs (benchlock.sh), so that a rule that let them take its slot
			// would let them win.
			o, oOut := start(filepath.Join(old, ".agents", "scripts"), "O", "SXIR_MEM_RESERVE_GB=8", "SXIR_TIME_LIMIT=600", "BENCHLOCK_POLL=4")
			waitWaiter(t, state, o.Process.Pid, oOut)
			j, jOut := start(cur, "J", "SXIR_MEM_RESERVE_GB=2", "SXIR_TIME_LIMIT=3600", "WORK_HOLD="+holdJ)
			waitEventOr(t, run, "start J", jOut)
			j2, j2Out := start(cur, "J2", "SXIR_MEM_RESERVE_GB=2", "SXIR_TIME_LIMIT=3600")
			j3, j3Out := start(cur, "J3", "SXIR_MEM_RESERVE_GB=2", "SXIR_TIME_LIMIT=3600")
			// J2 waits for a slot or for its reservation; H ends, and O and J2 both look.
			time.Sleep(3 * time.Second)
			write(t, holdH, "", 0o644)
			waitEventOr(t, run, "start O", oOut)
			write(t, holdJ, "", 0o644)
			for _, c := range []struct {
				cmd *exec.Cmd
				out *strings.Builder
				tag string
			}{{h, hOut, "H"}, {o, oOut, "O"}, {j, jOut, "J"}, {j2, j2Out, "J2"}, {j3, j3Out, "J3"}} {
				done := make(chan error, 1)
				go func() { done <- c.cmd.Wait() }()
				select {
				case err := <-done:
					if err != nil {
						t.Fatalf("%s: %v\n%s", c.tag, err, c.out)
					}
				case <-time.After(90 * time.Second):
					t.Fatalf("%s did not end:\n%s", c.tag, c.out)
				}
			}
			ev := events(t, run)
			for _, tag := range []string{"J2", "J3"} {
				if !before(ev, "start O", "start "+tag) {
					t.Errorf("%s started before the earlier head O, which waited first: %q\nO:\n%s", tag, ev, oOut)
				}
			}
		})
	}
}

// waitEventOr is waitEvent that prints the output of the job when the event does not come.
func waitEventOr(t *testing.T, run, event string, out *strings.Builder) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 60*time.Second; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(run, "events"))
		if slices.Contains(strings.Split(strings.TrimSpace(string(b)), "\n"), event) {
			return
		}
	}
	t.Fatalf("no event %q:\n%s", event, out)
}

// noEvent fails when the work commands log the event within d.
func noEvent(t *testing.T, run, event string, d time.Duration, out *strings.Builder) {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < d; time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(run, "events"))
		if slices.Contains(strings.Split(strings.TrimSpace(string(b)), "\n"), event) {
			t.Fatalf("event %q within %v:\n%s", event, d, out)
		}
	}
}

// startOut starts a queue script with the environment and returns it with its output.
func startOut(t *testing.T, env []string, args ...string) (*exec.Cmd, *strings.Builder) {
	t.Helper()
	c := exec.Command("bash", args...)
	c.Env = env
	var out strings.Builder
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Process.Kill(); _ = c.Wait() })
	return c, &out
}

// TestQueueScriptsRecordTheirSlotLane checks the lane that a job of the queue scripts records when it waits for
// memory (reserve/waitslot/<pid>: "<lane> <slots> <start>"), which the backfill keeps for it: ts-heavy with the test
// slots, bl-shared with the shared holders that the CPU budget admits (6 of 14 threads) and bl-light with the light
// ones (7).
func TestQueueScriptsRecordTheirSlotLane(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, c := range []struct {
		name, script, class, want string
		env                       []string
	}{
		{"testslot.sh heavy", "testslot.sh", "heavy", "ts-heavy 2", nil},
		{"benchlock.sh shared", "benchlock.sh", "heavy", "bl-shared 6", nil},
		{"benchlock.sh light", "benchlock.sh", "light", "bl-light 7", []string{"SXIR_LIGHT_LANE=1"}},
	} {
		state := t.TempDir()
		holder, hstart := liveJob(t)
		write(t, filepath.Join(state, "mem", "reserve", "holders", holder), fmt.Sprintf("%s %d 2 fake heavy %s\n", holder, int64(31)<<30, hstart), 0o644)
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=32", "SXIR_MEM_CLASS="+c.class, "TESTSLOT_N=2", "BENCHLOCK_CLASS=shared")
		env = append(env, c.env...)
		args := []string{scriptPath(t, c.script)}
		if c.script == "benchlock.sh" {
			args = append(args, "lane")
		}
		job, out := startOut(t, env, append(args, "true")...)
		f := filepath.Join(state, "mem", "reserve", "waitslot", fmt.Sprint(job.Process.Pid))
		var got string
		for begin := time.Now(); time.Since(begin) < 60*time.Second; time.Sleep(20 * time.Millisecond) {
			if b, err := os.ReadFile(f); err == nil && len(b) > 0 {
				got = strings.TrimSpace(string(b))
				break
			}
		}
		if !strings.HasPrefix(got, c.want+" ") {
			t.Errorf("%s: reserve/waitslot is %q, want %q and the start:\n%s", c.name, got, c.want, out)
		}
	}
}

// TestTestslotStallClaimLeavesAnEarlierWaiterASlot checks the stall backstop of testslot.sh beside a waiter of an
// earlier copy queued first (a record without the mark of newq/), which counts 1 test slot (slots/count.earlier) of
// the 2: with one held, a claim would leave it none, and the backstop waits; once no slot is held, the backstop claims
// as before, though the claim then takes that copy's only slot.
func TestTestslotStallClaimLeavesAnEarlierWaiterASlot(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	work, run := overlapWork(t)
	env := append(scriptEnv(t, state), "TESTSLOT_N=2", "TESTSLOT_STALL=1", "TESTSLOT_STALE=100000")
	held := exec.Command("sleep", "600")
	if err := held.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Process.Kill(); _ = held.Wait() })
	hp := held.Process.Pid
	write(t, filepath.Join(state, "slots", "1", "pid"), fmt.Sprintf("%d\n", hp), 0o644)
	write(t, filepath.Join(state, "slots", "1.start"), fmt.Sprintf("%d %s\n", hp, procStart(t, hp)), 0o644)
	write(t, filepath.Join(state, "slots", "count.earlier"), "1\n", 0o644)
	frontRecord(t, state)
	job, out := startOut(t, env, scriptPath(t, "testslot.sh"), work, run, "J", "0")
	noEvent(t, run, "start J", 6*time.Second, out)
	_ = held.Process.Kill()
	_ = held.Wait()
	waitEventOr(t, run, "start J", out)
	if err := job.Wait(); err != nil {
		t.Fatalf("the job: %v\n%s", err, out)
	}
}

// TestBenchlockCountsAnEarlierWaitersSlots checks the shared and light slots of benchlock.sh beside a waiter of an
// earlier copy queued first (a record without the mark of benchlock-new/): the job counts with that copy's default
// (one shared holder per six CPUs, 2 on 12; one light holder) while it waits before it, so that with one holder and
// the earlier waiter it waits, and runs once that waiter is gone.
func TestBenchlockCountsAnEarlierWaitersSlots(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, c := range []struct {
		name, class, prefix string
		env                 []string
	}{
		{"shared", "heavy", "", []string{"BENCHLOCK_SHARED=3"}},
		{"light", "light", "light.", []string{"SXIR_LIGHT_LANE=1", "SXIR_LIGHT_SLOTS=3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			work, run := overlapWork(t)
			// The stall backstop is near: the lock does not count as free while a holder that the earlier waiter counts
			// holds it, so that the waiter has the stall's time to take the lock once the holder ends.
			env := append(scriptEnv(t, state), "SXIR_CPU_COUNT=12", "SXIR_MEM_CLASS="+c.class, "BENCHLOCK_CLASS=shared",
				"BENCHLOCK_STALL=5", "BENCHLOCK_POLL=1")
			env = append(env, c.env...)
			hp, hs := namedJob(t, "benchlock.sh hold x")
			write(t, filepath.Join(state, "benchlock", "shared", c.prefix+"hold."+hp), "hold "+hp+" "+hs+"\n", 0o644)
			op, _ := namedJob(t, "benchlock.sh old x")
			rec := filepath.Join(state, "runs", "old."+op)
			write(t, rec, "state=queued seq=000000000001 class=shared tag=old wrapper="+op+" cwd=/ start=2000-01-01T00:00:00 cmd=x\n", 0o644)
			if c.prefix != "" {
				write(t, filepath.Join(state, "benchlock-light", "queue", "old."+op), "", 0o644)
			}
			job, out := startOut(t, env, scriptPath(t, "benchlock.sh"), "J", work, run, "J", "0")
			noEvent(t, run, "start J", 6*time.Second, out)
			if c.prefix != "" {
				// The light lane is the earlier waiter's alone (1 slot): once the holder ends, the job takes it only by
				// the backstop, a stall's time later.
				if err := os.Remove(filepath.Join(state, "benchlock", "shared", c.prefix+"hold."+hp)); err != nil {
					t.Fatal(err)
				}
				noEvent(t, run, "start J", 3*time.Second, out)
			}
			if err := os.Remove(rec); err != nil {
				t.Fatal(err)
			}
			waitEventOr(t, run, "start J", out)
			if err := job.Wait(); err != nil {
				t.Fatalf("the job: %v\n%s", err, out)
			}
			if m, _ := filepath.Glob(filepath.Join(state, "benchlock-new", "*")); len(m) != 0 {
				t.Errorf("marks left behind: %q", m)
			}
		})
	}
}

// TestBenchlockStallPassesAStoppedEarlierWaiter checks the stall backstop of benchlock.sh behind a waiter of an earlier
// copy that does not take the lock (stopped): with no holder, the lock is free, and after BENCHLOCK_STALL seconds of it
// the job takes it past the waiter, which counts with the defaults of its copy (one shared holder for 6 CPUs, 1 light
// one), as it would past a waiter of its own copy.
func TestBenchlockStallPassesAStoppedEarlierWaiter(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, c := range []struct {
		name, class string
		light       bool
		env         []string
	}{
		{"shared", "heavy", false, []string{"BENCHLOCK_SHARED=3"}},
		{"light", "light", true, []string{"SXIR_LIGHT_LANE=1", "SXIR_LIGHT_SLOTS=3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			work, run := overlapWork(t)
			env := append(scriptEnv(t, state), "SXIR_CPU_COUNT=6", "SXIR_MEM_CLASS="+c.class, "BENCHLOCK_CLASS=shared",
				"BENCHLOCK_STALL=2", "BENCHLOCK_POLL=1")
			env = append(env, c.env...)
			op, _ := namedJob(t, "benchlock.sh old x")
			pid, err := strconv.Atoi(op)
			if err != nil {
				t.Fatal(err)
			}
			if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(state, "runs", "old."+op),
				"state=queued seq=000000000001 class=shared tag=old wrapper="+op+" cwd=/ start=2000-01-01T00:00:00 cmd=x\n", 0o644)
			if c.light {
				write(t, filepath.Join(state, "benchlock-light", "queue", "old."+op), "", 0o644)
			}
			job, out := startOut(t, env, scriptPath(t, "benchlock.sh"), "J", work, run, "J", "0")
			waitEventOr(t, run, "start J", out)
			if err := job.Wait(); err != nil {
				t.Fatalf("the job: %v\n%s", err, out)
			}
			b, _ := os.ReadFile(filepath.Join(state, "benchlock-stalls.log"))
			if !strings.Contains(string(b), "stall: lock free") || !strings.Contains(string(b), "J.") {
				t.Errorf("benchlock-stalls.log does not log the stall of J: %q\n%s", b, out)
			}
		})
	}
}
