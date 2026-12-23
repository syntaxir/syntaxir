package archtest

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestBenchstopStopsAGateWithItsWaitingStep checks benchstop.sh --gate <tag> on a gate that run-gate.sh runs: the gate
// is recorded in gates/<tag>.run while it runs, and a second gate under that tag is refused. The gate's TERM trap
// runs only once its foreground step returns, so a stop that signaled the gate alone would leave it holding the
// step's place in the queue; --gate stops the step wrappers too (the foreground one and the one beside it), the
// gate's trap runs and the gate exits 130, and nothing below it runs on. The stop is refused from another worktree
// (exit 3), and a record whose process is not the gate it names, or whose start time differs, stops nothing. A
// refused second start leaves the running gate's summary and the branch's record, and a gate run as one job is
// stopped through the testslot.sh or benchlock.sh that the record names.
func TestBenchstopStopsAGateWithItsWaitingStep(t *testing.T) {
	needTools(t)
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	env := scriptEnv(t, state)
	w := filepath.Join(tmp, "w")
	glog := filepath.Join(tmp, "gate.log")
	// The step's wrapper waits as a queued testslot.sh does, and gives back what it holds on TERM.
	write(t, filepath.Join(w, "step.sh"), `#!/usr/bin/env bash
sleep 300 &
echo "step $1 $! $$" >> "$GLOG"
trap 'echo "released $1" >> "$GLOG"; kill $! 2>/dev/null; exit 143' TERM
wait
`, 0o755)
	write(t, filepath.Join(w, "hack", "gate.sh"), `#!/usr/bin/env bash
trap 'echo trapped >> "$GLOG"; exit 130' TERM
bash "$PWD/step.sh" beside &
bash "$PWD/step.sh" foreground
echo "gate went on" >> "$GLOG"
`, 0o755)
	mustRun(t, tmp, env, "git", "init", "-q", "-b", "main", w)
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed", "-m", "The test needs it.")
	genv := append(append([]string{}, env...), "GLOG="+glog)
	runGate := func() *exec.Cmd {
		cmd := exec.Command("bash", scriptPath(t, "run-gate.sh"), "-t", "g1", "-b", "HEAD", "docs")
		cmd.Dir, cmd.Env = w, genv
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		return cmd
	}
	gate := runGate()
	var out strings.Builder
	gate.Stdout, gate.Stderr = &out, &out
	if err := gate.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-gate.Process.Pid, syscall.SIGKILL) })
	exited := make(chan error, 1)
	go func() { exited <- gate.Wait() }()
	rec := filepath.Join(state, "gates", "g1.run")
	steps := func() []string {
		b, _ := os.ReadFile(glog)
		var s []string
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "step ") {
				s = append(s, l)
			}
		}
		return s
	}
	for begin := time.Now(); len(steps()) < 2; time.Sleep(50 * time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatalf("the gate's steps did not start:\n%s", out.String())
		}
	}
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatalf("run-gate.sh recorded no running gate: %v", err)
	}
	f := strings.Split(strings.TrimSpace(string(b)), "\t")
	if len(f) != 3 || f[2] != w {
		real, _ := filepath.EvalSymlinks(w)
		if len(f) != 3 || f[2] != real {
			t.Fatalf("the record is %q, want pid, start time and worktree %s", b, w)
		}
	}

	// A second gate under the tag is refused, and touches nothing of the running gate: its summary and the record
	// of the branch (here one that an earlier gate left) stay.
	sum := filepath.Join(state, "gates", "g1.sum")
	okRec := filepath.Join(state, "gates", "main.ok")
	write(t, sum, "summary of the running gate\n", 0o644)
	write(t, okRec, "tip=x base=y levels=docs\n", 0o644)
	if o, err := runIn(t, w, genv, "bash", scriptPath(t, "run-gate.sh"), "-t", "g1", "-b", "HEAD", "docs"); err == nil || !strings.Contains(o, "benchstop.sh --gate g1") {
		t.Errorf("a second gate tagged g1: err=%v, want a refusal naming benchstop.sh --gate g1:\n%s", err, o)
	}
	for _, f := range []string{sum, okRec} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("the refused start removed %s: %v", f, err)
		}
	}
	if _, err := os.Stat(rec + ".lock"); !os.IsNotExist(err) {
		t.Errorf("the refused start left its lock %s.lock: %v", rec, err)
	}
	// Another worktree's caller is refused, and the gate runs on.
	other := filepath.Join(tmp, "other")
	mustRun(t, tmp, env, "git", "init", "-q", other)
	o, err := runIn(t, other, env, "bash", scriptPath(t, "benchstop.sh"), "--gate", "g1")
	if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 3 || !strings.Contains(o, "--any") {
		t.Errorf("benchstop.sh --gate g1 from another worktree: %v, want exit 3 naming --any:\n%s", err, o)
	}
	select {
	case err := <-exited:
		t.Fatalf("the gate ended after a refused stop: %v\n%s", err, out.String())
	default:
	}

	o = mustRun(t, w, env, "bash", scriptPath(t, "benchstop.sh"), "--gate", "g1")
	if !strings.Contains(o, "stopped the gate g1") {
		t.Errorf("benchstop.sh --gate g1: %s", o)
	}
	select {
	case err := <-exited:
		if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 130 {
			t.Errorf("run-gate.sh exited %v, want 130 (the gate's):\n%s", err, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("run-gate.sh did not end after benchstop.sh --gate:\n%s", out.String())
	}
	logb, _ := os.ReadFile(glog)
	for _, want := range []string{"released beside", "released foreground", "trapped"} {
		if !strings.Contains(string(logb), want) {
			t.Errorf("the gate's log lacks %q:\n%s", want, logb)
		}
	}
	if strings.Contains(string(logb), "gate went on") {
		t.Errorf("the gate ran past its stopped step:\n%s", logb)
	}
	for _, s := range steps() {
		for _, p := range strings.Fields(s)[2:] {
			pid, _ := strconv.Atoi(p)
			for begin := time.Now(); syscall.Kill(pid, 0) == nil; time.Sleep(50 * time.Millisecond) {
				if time.Since(begin) > 5*time.Second {
					t.Errorf("process %d of the step %q runs on after the stop", pid, s)
					break
				}
			}
		}
	}
	if _, err := os.Stat(rec); !os.IsNotExist(err) {
		t.Errorf("run-gate.sh left its record %s: %v", rec, err)
	}

	// A record that names another live process, or the gate's pid with another start time, stops nothing.
	sleeper := exec.Command("sleep", "300")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sleeper.Process.Kill(); _ = sleeper.Wait() })
	start := strings.TrimSpace(mustRun(t, ".", env, "bash", "-c", `source "$1"; sxir_lstart "$2"`, "_", scriptPath(t, "lib.sh"), strconv.Itoa(sleeper.Process.Pid)))
	for _, line := range []string{
		strconv.Itoa(sleeper.Process.Pid) + "\t" + start + "\t" + w,
		strconv.Itoa(sleeper.Process.Pid) + "\tMon Jan  1 00:00:00 2024\t" + w,
	} {
		write(t, rec, line+"\n", 0o644)
		if o := mustRun(t, w, env, "bash", scriptPath(t, "benchstop.sh"), "--gate", "g1"); !strings.Contains(o, "no running gate") {
			t.Errorf("benchstop.sh --gate on the record %q: %s", line, o)
		}
		if err := sleeper.Process.Signal(syscall.Signal(0)); err != nil {
			t.Fatalf("benchstop.sh --gate stopped a process that is not the recorded gate: %v", err)
		}
	}

	// A gate that runs as one job (a gate.sh from before the jobs per step) is recorded by the queue script that
	// runs it, testslot.sh or benchlock.sh; --gate stops it and what runs below it.
	for _, name := range []string{"testslot.sh", "benchlock.sh"} {
		wrapper := filepath.Join(tmp, "old", ".agents", "scripts", name)
		write(t, wrapper, "#!/usr/bin/env bash\nsleep 300 &\necho \"$!\" > \"$1\"\nwait\n", 0o755)
		child := filepath.Join(tmp, name+".child")
		job := exec.Command("bash", wrapper, child)
		if err := job.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = job.Process.Kill() })
		jobDone := make(chan struct{})
		go func() { _ = job.Wait(); close(jobDone) }()
		var cpid int
		for begin := time.Now(); cpid == 0; time.Sleep(50 * time.Millisecond) {
			b, _ := os.ReadFile(child)
			cpid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			if cpid == 0 && time.Since(begin) > 10*time.Second {
				t.Fatalf("the job under %s did not start", name)
			}
		}
		jstart := strings.TrimSpace(mustRun(t, ".", env, "bash", "-c", `source "$1"; sxir_lstart "$2"`, "_", scriptPath(t, "lib.sh"), strconv.Itoa(job.Process.Pid)))
		write(t, rec, strconv.Itoa(job.Process.Pid)+"\t"+jstart+"\t"+w+"\n", 0o644)
		if o := mustRun(t, w, env, "bash", scriptPath(t, "benchstop.sh"), "--gate", "g1"); !strings.Contains(o, "stopped the gate g1") {
			t.Errorf("benchstop.sh --gate on a gate run as one job under %s: %s", name, o)
		}
		select {
		case <-jobDone:
		case <-time.After(10 * time.Second):
			t.Errorf("the gate run as one job under %s runs on after the stop", name)
		}
		for begin := time.Now(); syscall.Kill(cpid, 0) == nil; time.Sleep(50 * time.Millisecond) {
			if time.Since(begin) > 5*time.Second {
				t.Errorf("process %d below %s runs on after the stop", cpid, name)
				break
			}
		}
	}
}
