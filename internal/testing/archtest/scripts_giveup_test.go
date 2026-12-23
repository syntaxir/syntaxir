package archtest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// A waiting step of a gate gives up when its gate is gone (hack/memguard-lib.sh mg_orphan_check): hack/gate.sh
// run_step gives each step's job the gate's pid and start time (SXIR_GATE_PID, SXIR_GATE_START). A gate that was
// killed leaves its steps' wrappers waiting otherwise, holding their places in the line. A job that is no gate step
// never gives up.

// TestOrphanGiveUpDecision checks mg_orphan_why, the decision alone, on given pids, liveness and start times.
func TestOrphanGiveUpDecision(t *testing.T) {
	needTools(t)
	const start, later = "Wed Dec 23 10:00:00 2026", "Wed Dec 23 11:00:00 2026"
	cases := []struct {
		name                       string
		gate, alive, recorded, now string
		want                       string
	}{
		{"no gate step", "", "0", "", "", ""},
		{"the gate runs", "200", "1", start, start, ""},
		{"the gate runs, not looked at now", "200", "1", start, "", ""},
		{"the gate is gone", "200", "0", start, "", "its gate (pid 200) is gone"},
		{"the gate is gone, its time never read", "200", "0", "", "", "its gate (pid 200) is gone"},
		{"another process took the pid", "200", "1", start, later, "its gate (pid 200) is gone: another process has its pid"},
		{"the time cannot be read now", "200", "1", start, "", ""},
		{"the time was never read", "200", "1", "", later, ""},
	}
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	for _, c := range cases {
		out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", `source "$1"; shift; mg_orphan_why "$@"`, "bash", lib,
			c.gate, c.alive, c.recorded, c.now)
		if err != nil {
			t.Fatalf("%s: mg_orphan_why: %v: %s", c.name, err, out)
		}
		if got := strings.TrimSpace(out); got != c.want {
			t.Errorf("%s: mg_orphan_why says %q, want %q", c.name, got, c.want)
		}
	}
}

// TestOrphanCheckLooksAtTheGate checks mg_orphan_check on a live gate (a sleep) with a stub of ps whose answer the test
// sets: the library takes SXIR_GATE_PID and SXIR_GATE_START out of the environment and keeps them; it reads the start
// time of a gate that has none recorded once, when it is sourced; a ps that fails on the live gate keeps the job
// waiting; and a start time that differs at a look a minute after the first (the pid reused) makes it give up with
// exit 143. A job without SXIR_GATE_PID waits on whatever ps says.
func TestOrphanCheckLooksAtTheGate(t *testing.T) {
	needTools(t)
	const start, later = "Wed Dec 23 10:00:00 2026", "Wed Dec 23 11:00:00 2026"
	_, pid, _ := startGate(t)
	bin := t.TempDir()
	answer := filepath.Join(bin, "answer")
	calls := filepath.Join(bin, "calls")
	// The stub prints the line in answer, or fails when answer is empty, and counts its calls.
	write(t, filepath.Join(bin, "ps"), "#!/bin/sh\necho x >> '"+calls+"'\na=$(cat '"+answer+"')\n[ -n \"$a\" ] || exit 1\necho \"$a\"\n", 0o755)
	env := inheritedEnv()
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	run := func(gateEnv []string, script string) (string, int) {
		t.Helper()
		if err := os.Remove(calls); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		out, err := runIn(t, ".", append(append([]string{}, env...), gateEnv...), "bash", "-c", `source "$1"; `+script, "bash", lib)
		var ee *exec.ExitError
		switch {
		case err == nil:
			return out, 0
		case errors.As(err, &ee):
			return out, ee.ExitCode()
		}
		t.Fatalf("bash: %v\n%s", err, out)
		return "", 0
	}
	psCalls := func() int { b, _ := os.ReadFile(calls); return strings.Count(string(b), "x") }
	given := []string{"SXIR_GATE_PID=" + pid, "SXIR_GATE_START=" + start}

	write(t, answer, start+"\n", 0o644)
	out, code := run(given, `env | grep '^SXIR_GATE' || echo stripped; echo "pid=$mg_gate_pid start=$mg_gate_start"`)
	if want := "stripped\npid=" + pid + " start=" + start + "\n"; code != 0 || out != want {
		t.Errorf("the library keeps the gate as %q (exit %d), want %q", out, code, want)
	}

	// No recorded start time: read once at source time.
	out, code = run([]string{"SXIR_GATE_PID=" + pid}, `echo "start=$mg_gate_start"`)
	if code != 0 || strings.TrimSpace(out) != "start="+start || psCalls() != 1 {
		t.Errorf("a gate without a recorded start time: %q (exit %d, %d ps calls), want it read once at source time", out, code, psCalls())
	}

	// ps fails on the live gate, at every look: the job waits on.
	write(t, answer, "", 0o644)
	out, code = run(given, `mg_orphan_check; SECONDS=1000; mg_orphan_check; echo waits`)
	if code != 0 || strings.TrimSpace(out) != "waits" {
		t.Errorf("ps failing on a live gate: %q (exit %d), want the job to wait", out, code)
	}

	// The first look sees the gate; a look a minute later sees another start time: the job gives up.
	write(t, answer, start+"\n", 0o644)
	out, code = run(given, `mg_orphan_check; echo first; echo '`+later+`' > '`+answer+`'; mg_orphan_check; echo within-the-minute
SECONDS=1000; mg_orphan_check; echo waits`)
	if code != 143 || !strings.Contains(out, "first\nwithin-the-minute\n") || strings.Contains(out, "waits") ||
		!strings.Contains(out, "gives up waiting: its gate (pid "+pid+") is gone: another process has its pid") {
		t.Errorf("a reused pid: %q (exit %d), want a give-up at the look a minute after the first", out, code)
	}
	if n := psCalls(); n != 2 {
		t.Errorf("ps ran %d times over three checks, want 2 (the first look and the one a minute later)", n)
	}

	// No gate: nothing to look at.
	write(t, answer, later+"\n", 0o644)
	out, code = run(nil, `mg_orphan_check; SECONDS=1000; mg_orphan_check; echo waits`)
	if code != 0 || strings.TrimSpace(out) != "waits" {
		t.Errorf("a job that is no gate step: %q (exit %d), want it to wait", out, code)
	}
}

// TestGateGivesItsStepsItsPid runs hack/gate.sh in a scratch repository with a stub step wrapper (named testslot.sh,
// as run_step picks the wrapper by its name) that records SXIR_GATE_PID and SXIR_GATE_START and the start time of that
// pid while the gate waits for it: each step gets the gate's own pid and its start time.
func TestGateGivesItsStepsItsPid(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	state := t.TempDir()
	env := scriptEnv(t, state)
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", f))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(w, "hack", f), string(b), 0o755)
	}
	stubGateEnv(t, w)
	log := filepath.Join(state, "wrapper.log")
	write(t, filepath.Join(state, "testslot.sh"), "#!/bin/sh\necho \"${SXIR_GATE_PID-unset}|${SXIR_GATE_START-unset}|$(ps -o lstart= -p \"$SXIR_GATE_PID\" | sed 's/^ *//; s/ *$//')\" >> '"+log+"'\n", 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))
	affected := filepath.Join(state, "affected.sh")
	write(t, affected, "#!/bin/sh\necho syntaxir.dev/sxir/internal/runtime/vm\n", 0o755)
	cmd := childexec.Command("bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "code")
	cmd.Dir = w
	cmd.Env = append(append([]string{}, env...), "GATE_STEP_WRAP="+filepath.Join(state, "testslot.sh"), "GATE_STEP_TAG=t-gate", "GATE_AFFECTED_CMD="+affected)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(cmd.Process.Pid)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("gate: %v\n%s", err, &out)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the wrapper ran no step: %v\n%s", err, &out)
	}
	for line := range strings.Lines(strings.TrimSpace(string(b))) {
		line = strings.TrimSuffix(line, "\n")
		f := strings.Split(line, "|")
		if len(f) != 3 || f[0] != pid || f[1] == "" || f[1] == "unset" || f[1] != f[2] {
			t.Errorf("a step ran with gate|start|start of that pid %q, want the gate's pid %s and its start time", line, pid)
		}
	}
}

// openWindow opens a measurement window in the state, so that the queue's jobs wait (testslot.sh claims and
// shared benchlock.sh jobs wait while one is open).
func openWindow(t *testing.T, state string) {
	t.Helper()
	until := time.Now().Add(10 * time.Minute).Unix()
	write(t, filepath.Join(state, "window"), "id=t owner=t start=1 until="+strconv.FormatInt(until, 10)+" reason=test\n", 0o644)
}

// startWaiter starts a wrapper (testslot.sh, or benchlock.sh in the shared class) of a command, with the given
// environment, and returns the wrapper and its output.
func startWaiter(t *testing.T, wrapper string, env []string, command string) (*childexec.Cmd, *bytes.Buffer) {
	t.Helper()
	args := []string{scriptPath(t, wrapper)}
	if wrapper == "benchlock.sh" {
		args = append(args, "t-wait")
		env = append(env, "BENCHLOCK_CLASS=shared")
	}
	args = append(args, "bash", "-c", command)
	cmd := childexec.Command("bash", args...)
	cmd.Dir = moduleRoot
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd, &out
}

// waitWaiter waits up to d for cmd to exit and returns its error; it fails the test when cmd still runs.
func waitWaiter(t *testing.T, cmd *childexec.Cmd, d time.Duration, what string, out *bytes.Buffer) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("%s still waits after %v:\n%s", what, d, out)
		return nil
	}
}

// startGate starts a stand-in for a gate (a sleep) and returns it, its pid and its start time, as hack/gate.sh records
// itself.
func startGate(t *testing.T) (*exec.Cmd, string, string) {
	t.Helper()
	gate := exec.Command("sleep", "300")
	if err := gate.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gate.Process.Kill(); _ = gate.Wait() })
	pid := strconv.Itoa(gate.Process.Pid)
	started, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	return gate, pid, strings.TrimSpace(string(started))
}

// gaveUp checks how a wrapper ended once its gate was gone: exit 143, the reason given, its command not run (no file
// ran), and no waiter record and no run record (benchlock.sh's runs/<tag>.<pid>) left.
func gaveUp(t *testing.T, err error, out, state, ran, pid, what string) {
	t.Helper()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 143 {
		t.Errorf("%s without its gate exited %v, want 143:\n%s", what, err, out)
	}
	if want := "gives up waiting: its gate (pid " + pid + ") is gone"; !strings.Contains(out, want) {
		t.Errorf("%s does not say %q:\n%s", what, want, out)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Errorf("%s ran its command after its gate was gone", what)
	}
	for _, d := range []string{filepath.Join(state, "mem", "reserve", "waiters"), filepath.Join(state, "runs")} {
		if left, _ := os.ReadDir(d); len(left) != 0 {
			t.Errorf("%s left %d records in %s", what, len(left), d)
		}
	}
}

// TestWaiterGivesUpWithoutItsGate checks a gate step's wrapper, testslot.sh and benchlock.sh alike: while its gate
// runs, the wrapper waits; once the gate is gone, the wrapper gives up (gaveUp).
func TestWaiterGivesUpWithoutItsGate(t *testing.T) {
	needTools(t)
	for _, wrapper := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(wrapper, func(t *testing.T) {
			state := t.TempDir()
			openWindow(t, state)
			gate, pid, start := startGate(t)
			ran := filepath.Join(state, "ran")
			env := append(scriptEnv(t, state), "SXIR_GATE_PID="+pid, "SXIR_GATE_START="+start)
			cmd, out := startWaiter(t, wrapper, env, "touch '"+ran+"'")
			time.Sleep(3 * time.Second)
			if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
				t.Fatalf("%s exited while its gate runs:\n%s", wrapper, out)
			}
			_ = gate.Process.Kill()
			_ = gate.Wait()
			err := waitWaiter(t, cmd, 20*time.Second, wrapper+" without its gate", out)
			gaveUp(t, err, out.String(), state, ran, pid, wrapper)
		})
	}
}

// TestDetachedWaiterWaitsOn checks a wrapper that is no gate step, started in the background of a shell that then
// exits, as lanes start jobs: it keeps waiting once that shell is gone, and runs its command when the window closes.
func TestDetachedWaiterWaitsOn(t *testing.T) {
	needTools(t)
	for _, wrapper := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(wrapper, func(t *testing.T) {
			state := t.TempDir()
			openWindow(t, state)
			env := scriptEnv(t, state)
			if wrapper == "benchlock.sh" {
				env = append(env, "BENCHLOCK_CLASS=shared")
			}
			pidFile := filepath.Join(state, "wrapper.pid")
			ran := filepath.Join(state, "ran")
			args := []string{"-c", `"$@" > '` + filepath.Join(state, "out") + `' 2>&1 & echo $! > '` + pidFile + `'`, "bash", "bash", scriptPath(t, wrapper)}
			if wrapper == "benchlock.sh" {
				args = append(args, "t-wait")
			}
			args = append(args, "bash", "-c", "touch '"+ran+"'")
			mustRun(t, moduleRoot, env, "bash", args...)
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			w, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			if w == 0 {
				t.Fatalf("no pid of %s: %q", wrapper, b)
			}
			t.Cleanup(func() { _ = syscall.Kill(w, syscall.SIGKILL) })
			out := func() string { b, _ := os.ReadFile(filepath.Join(state, "out")); return string(b) }
			time.Sleep(3 * time.Second)
			if err := syscall.Kill(w, 0); err != nil {
				t.Fatalf("%s gave up once the shell that started it was gone:\n%s", wrapper, out())
			}
			if err := os.Remove(filepath.Join(state, "window")); err != nil {
				t.Fatal(err)
			}
			gone := false
			for deadline := time.Now().Add(30 * time.Second); !gone && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
				gone = syscall.Kill(w, 0) != nil
			}
			if !gone {
				t.Fatalf("%s still waits 30 s after the window closed:\n%s", wrapper, out())
			}
			if _, err := os.Stat(ran); err != nil {
				t.Errorf("%s did not run its command once the window closed:\n%s", wrapper, out())
			}
		})
	}
}
