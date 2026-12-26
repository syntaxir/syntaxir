//go:build sxir_long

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
