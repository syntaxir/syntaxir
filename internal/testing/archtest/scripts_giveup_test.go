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

// A waiting job of the queue gives up when no one would read its outcome (hack/memguard-lib.sh mg_orphan_check):
// its caller is gone, or the gate of a gate step is (SXIR_GATE_PID and SXIR_GATE_START, set by hack/gate.sh
// run_step). A gate that was killed leaves its steps' wrappers waiting otherwise, holding their places in the line.

// TestOrphanGiveUpDecision checks mg_orphan_why, the decision alone, on given pids and start times.
func TestOrphanGiveUpDecision(t *testing.T) {
	needTools(t)
	const start, later = "Wed Dec 23 10:00:00 2026", "Wed Dec 23 11:00:00 2026"
	cases := []struct {
		name                     string
		caller, cStart, cNow     string
		gate, gStart, gNow, want string
	}{
		{"caller runs, no gate", "100", start, start, "", "", "", ""},
		{"caller gone", "100", start, "", "", "", "", "its caller (pid 100) is gone"},
		{"caller's pid taken by another process", "100", start, later, "", "", "", "its caller (pid 100) is gone"},
		{"caller gone before the first look", "100", "", "x", "", "", "", "its caller (pid 100) is gone"},
		{"started by init: no caller to lose", "1", "", "", "", "", "", ""},
		{"gate runs", "100", start, start, "200", start, start, ""},
		{"gate gone", "100", start, start, "200", start, "", "its gate (pid 200) is gone"},
		{"gate's pid taken by another process", "100", start, start, "200", start, later, "its gate (pid 200) is gone"},
		{"started by init, gate gone", "1", "", "", "200", start, "", "its gate (pid 200) is gone"},
		{"both gone: the caller is named", "100", start, "", "200", start, "", "its caller (pid 100) is gone"},
	}
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	for _, c := range cases {
		out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", `source "$1"; shift; mg_orphan_why "$@"`, "bash", lib,
			c.caller, c.cStart, c.cNow, c.gate, c.gStart, c.gNow)
		if err != nil {
			t.Fatalf("%s: mg_orphan_why: %v: %s", c.name, err, out)
		}
		if got := strings.TrimSpace(out); got != c.want {
			t.Errorf("%s: mg_orphan_why says %q, want %q", c.name, got, c.want)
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

// startWaiter starts a wrapper (testslot.sh, or benchlock.sh in the shared class) of a command that marks a file
// when it runs, under bash -c with the given environment, and returns the wrapper and the marker.
func startWaiter(t *testing.T, state, wrapper string, env []string) (*childexec.Cmd, *bytes.Buffer, string) {
	t.Helper()
	ran := filepath.Join(state, wrapper+".ran")
	args := []string{scriptPath(t, wrapper)}
	if wrapper == "benchlock.sh" {
		args = append(args, "t-wait")
		env = append(env, "BENCHLOCK_CLASS=shared")
	}
	args = append(args, "bash", "-c", "touch '"+ran+"'")
	cmd := childexec.Command("bash", args...)
	cmd.Dir = moduleRoot
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd, &out, ran
}

// waitExit waits up to d for cmd to exit and returns its error; it fails the test when cmd still runs.
func waitExit(t *testing.T, cmd *childexec.Cmd, d time.Duration, what string, out *bytes.Buffer) error {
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

// TestWaiterGivesUpWithoutItsGate checks a gate step's wrapper, testslot.sh and benchlock.sh alike: while its gate
// (here a sleep, recorded with its start time as hack/gate.sh records itself) runs, the wrapper waits; once the gate
// is gone, the wrapper exits 143 without running its command, says why, and leaves no record in the line.
func TestWaiterGivesUpWithoutItsGate(t *testing.T) {
	needTools(t)
	for _, wrapper := range []string{"testslot.sh", "benchlock.sh"} {
		t.Run(wrapper, func(t *testing.T) {
			state := t.TempDir()
			openWindow(t, state)
			gate := exec.Command("sleep", "300")
			if err := gate.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = gate.Process.Kill() })
			pid := strconv.Itoa(gate.Process.Pid)
			started, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
			if err != nil {
				t.Fatal(err)
			}
			env := append(scriptEnv(t, state), "SXIR_GATE_PID="+pid, "SXIR_GATE_START="+strings.TrimSpace(string(started)))
			cmd, out, ran := startWaiter(t, state, wrapper, env)
			time.Sleep(3 * time.Second)
			if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
				t.Fatalf("%s exited while its gate runs:\n%s", wrapper, out)
			}
			_ = gate.Process.Kill()
			_ = gate.Wait()
			err = waitExit(t, cmd, 20*time.Second, wrapper+" without its gate", out)
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 143 {
				t.Errorf("%s without its gate exited %v, want 143:\n%s", wrapper, err, out)
			}
			if want := "gives up waiting: its gate (pid " + pid + ") is gone"; !strings.Contains(out.String(), want) {
				t.Errorf("%s does not say %q:\n%s", wrapper, want, out)
			}
			if _, err := os.Stat(ran); err == nil {
				t.Errorf("%s ran its command after its gate was gone", wrapper)
			}
			waiters, _ := os.ReadDir(filepath.Join(state, "mem", "reserve", "waiters"))
			if len(waiters) != 0 {
				t.Errorf("%s left %d waiter records", wrapper, len(waiters))
			}
		})
	}
}

// TestWaiterGivesUpWithoutItsCaller checks a wrapper that is no gate step: it waits while the shell that started it
// runs, and gives up (exit 143, without running its command) once that shell is gone and it is left to init.
func TestWaiterGivesUpWithoutItsCaller(t *testing.T) {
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
			// The caller starts the wrapper in the background and waits; killing it leaves the wrapper to init.
			script := `"$@" & echo $! > '` + pidFile + `'; wait`
			args := []string{"-c", script, "bash", "bash", scriptPath(t, wrapper)}
			if wrapper == "benchlock.sh" {
				args = append(args, "t-wait")
			}
			args = append(args, "bash", "-c", "touch '"+ran+"'")
			caller := childexec.Command("bash", args...)
			caller.Dir = moduleRoot
			caller.Env = env
			// A file, not a pipe: the wrapper keeps writing to it after the caller is gone.
			logPath := filepath.Join(state, "out")
			logFile, err := os.Create(logPath)
			if err != nil {
				t.Fatal(err)
			}
			defer logFile.Close()
			caller.Stdout, caller.Stderr = logFile, logFile
			out := func() string { b, _ := os.ReadFile(logPath); return string(b) }
			if err := caller.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = caller.Process.Kill(); _ = caller.Wait() })
			var w int
			for deadline := time.Now().Add(10 * time.Second); w == 0 && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
				if b, err := os.ReadFile(pidFile); err == nil {
					w, _ = strconv.Atoi(strings.TrimSpace(string(b)))
				}
			}
			if w == 0 {
				t.Fatalf("the caller did not start %s:\n%s", wrapper, out())
			}
			t.Cleanup(func() { _ = syscall.Kill(w, syscall.SIGKILL) })
			time.Sleep(3 * time.Second)
			if err := syscall.Kill(w, 0); err != nil {
				t.Fatalf("%s exited while its caller runs:\n%s", wrapper, out())
			}
			_ = caller.Process.Kill()
			_ = caller.Wait()
			gone := false
			for deadline := time.Now().Add(20 * time.Second); !gone && time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
				gone = syscall.Kill(w, 0) != nil
			}
			if !gone {
				t.Fatalf("%s still waits 20 s after its caller is gone:\n%s", wrapper, out())
			}
			if want := "gives up waiting: its caller (pid "; !strings.Contains(out(), want) {
				t.Errorf("%s does not say %q:\n%s", wrapper, want, out())
			}
			if _, err := os.Stat(ran); err == nil {
				t.Errorf("%s ran its command after its caller was gone", wrapper)
			}
			waiters, _ := os.ReadDir(filepath.Join(state, "mem", "reserve", "waiters"))
			if len(waiters) != 0 {
				t.Errorf("%s left %d waiter records", wrapper, len(waiters))
			}
		})
	}
}
