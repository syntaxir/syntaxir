//go:build darwin || linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startHog starts a hog that holds a little memory for a minute under memguard exec as job, and returns
// the guard, its output and the ledger entry of its binary once the binary runs.
func startHog(t *testing.T, dir, job string) (*exec.Cmd, *bytes.Buffer, entry) {
	t.Helper()
	self, _ := os.Executable()
	cmd := memguard(t, dir, "4", []string{"SXIR_MEM_JOB=" + job, "MEMGUARD_TEST_HOG=8", "MEMGUARD_TEST_HOLD=60s"}, "exec", self)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// The binary goes with its guard: left behind, it would hold the output open until its hold ends.
	child := 0
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			if child > 0 {
				_ = syscall.Kill(child, syscall.SIGKILL)
			}
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(dir, "bins", strconv.Itoa(cmd.Process.Pid)))
		if err == nil {
			if e, err := parseEntry(string(b)); err == nil && e.child > 0 {
				child = e.child
				return cmd, &out, e
			}
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatalf("the binary of job %s did not start:\n%s", job, out.String())
		}
	}
}

func signals(t *testing.T, dir string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(dir, "signals.log"))
	return string(b)
}

// A signal that reaches a guard goes on to its binary, and signals.log names the signal, the binary, the
// job and the guard that forwarded it.
func TestExecLogsTheSignalsItForwards(t *testing.T) {
	dir := t.TempDir()
	cmd, out, e := startHog(t, dir, "fwd.1")
	if err := cmd.Process.Signal(syscall.SIGQUIT); err != nil {
		t.Fatal(err)
	}
	r := finish(t, cmd, out, time.Now())
	if r.status == 0 || !strings.Contains(r.out, "SIGQUIT") {
		t.Fatalf("status %d, want the binary's stacks and a failure:\n%s", r.status, r.out)
	}
	want := fmt.Sprintf("job=fwd.1 sent SIGQUIT to pid %d (test binary %s): forwarded by its guard (pid %d), which received SIGQUIT",
		e.child, e.label, cmd.Process.Pid)
	if ev := signals(t, dir); !strings.Contains(ev, want) {
		t.Errorf("signals.log has no line %q:\n%s", want, ev)
	}
}

// A watch's stop logs one line per process it sends TERM to and one per process it sends KILL to, each
// with the target, the job and the reason.
func TestWatchLogsEachSignalItSends(t *testing.T) {
	dir := t.TempDir()
	// The job ignores TERM, and so do its two children (an ignored signal stays ignored across exec), so
	// every member gets TERM and then KILL.
	job := exec.Command("sh", "-c", `trap "" TERM; sleep 60 & sleep 60 & wait`)
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-job.Process.Pid, syscall.SIGKILL); job.Wait() })
	members := func() int {
		b, _ := exec.Command("pgrep", "-g", strconv.Itoa(job.Process.Pid)).Output()
		return len(strings.Fields(string(b)))
	}
	for begin := time.Now(); members() < 3; time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatal("the job did not start its children")
		}
	}
	// A wrapper that is gone already: the watch stops the job at once.
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "4", []string{"SXIR_MEM_JOB=w.1"}, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(gone.Process.Pid))
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	if r := finish(t, w, &out, time.Now()); r.status != 0 {
		t.Fatalf("watch: status %d:\n%s", r.status, r.out)
	}
	ev := signals(t, dir)
	for _, sig := range []string{"SIGTERM", "SIGKILL"} {
		re := regexp.MustCompile(fmt.Sprintf(`job=w\.1 sent %s to pid (\d+) \(a process of the job, group %d\): watch stop: the job's wrapper \(pid %d\) is gone`,
			sig, job.Process.Pid, gone.Process.Pid))
		pids := map[string]bool{}
		for _, m := range re.FindAllStringSubmatch(ev, -1) {
			pids[m[1]] = true
		}
		if len(pids) != 3 || !pids[strconv.Itoa(job.Process.Pid)] {
			t.Errorf("%s went to %v, want the three members, the leader %d among them:\n%s", sig, pids, job.Process.Pid, ev)
		}
	}
}

// quit sends QUIT to the binaries of the jobs whose id starts with the prefix, logged, and to no other;
// with no such binary it fails and sends nothing.
func TestQuitSignalsOnlyTheJobsBinaries(t *testing.T) {
	dir := t.TempDir()
	mine, mout, me := startHog(t, dir, "lane.12.100.1")
	other, oout, _ := startHog(t, dir, "lane.123.100.2")
	q := memguard(t, dir, "4", nil, "quit", "lane.12.", "stacks asked for")
	b, err := q.CombinedOutput()
	if err != nil {
		t.Fatalf("quit: %v:\n%s", err, b)
	}
	if want := fmt.Sprintf("sent SIGQUIT to pid %d", me.child); !strings.Contains(string(b), want) {
		t.Errorf("quit printed %q, want %q", b, want)
	}
	if r := finish(t, mine, mout, time.Now()); r.status == 0 || !strings.Contains(r.out, "SIGQUIT") {
		t.Errorf("the job's binary: status %d, want its stacks:\n%s", r.status, r.out)
	}
	want := fmt.Sprintf("job=lane.12.100.1 sent SIGQUIT to pid %d (test binary %s): stacks asked for", me.child, me.label)
	ev := signals(t, dir)
	if !strings.Contains(ev, want) {
		t.Errorf("signals.log has no line %q:\n%s", want, ev)
	}
	if strings.Contains(ev, "job=lane.123.") {
		t.Errorf("the other job was signalled:\n%s", ev)
	}
	time.Sleep(200 * time.Millisecond)
	if err := other.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("the other job's guard ended: %v:\n%s", err, oout.String())
	}
	none := memguard(t, dir, "4", nil, "quit", "lane.9.", "stacks asked for")
	if b, err := none.CombinedOutput(); err == nil || !strings.Contains(string(b), "no running test binary") {
		t.Errorf("quit with no binary: %v, %q; want a failure", err, b)
	}
}
