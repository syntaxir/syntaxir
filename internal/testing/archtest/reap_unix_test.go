//go:build unix

package archtest

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// reaped holds the tests whose processes reapProcesses checks, so that each is checked once.
var reaped sync.Map

// reapProcesses makes sure that no process a test started outlives it. The scripts under test start
// process groups of their own (a job's command, a memory watch, a power sampler), which a test that
// kills or abandons a wrapper cannot reach through it; all of them name a path in the test's
// temporary directories on their command line. When the test ends, before its temporary directories
// go, the processes whose command line names the root of those directories get three seconds to end
// on their own; then the test fails, naming them, and they are killed with their process groups
// (reapLeft).
func reapProcesses(t *testing.T) {
	t.Helper()
	if _, loaded := reaped.LoadOrStore(t, true); loaded {
		return
	}
	// The separator keeps the root of TestX1 from matching the directories of TestX12.
	root := filepath.Dir(t.TempDir()) + string(filepath.Separator)
	t.Cleanup(func() {
		defer reaped.Delete(t)
		if left := reapLeft(t, root, 3*time.Second); len(left) > 0 {
			t.Errorf("the test left processes running; killed them with their process groups:\n%s", strings.Join(left, "\n"))
		}
	})
}

// reapLeft waits up to grace for the processes whose command line names root to end, then kills
// those that run on, each with its process group when it leads one other than this process's, and
// returns them ("pid command").
func reapLeft(t *testing.T, root string, grace time.Duration) []string {
	t.Helper()
	var left []testProc
	for begin := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		if left = processesNaming(t, root); len(left) == 0 {
			return nil
		}
		if time.Since(begin) > grace {
			break
		}
	}
	own := syscall.Getpgrp()
	var names []string
	for _, p := range left {
		names = append(names, strconv.Itoa(p.pid)+" "+p.command)
		if killsGroup(p, own) {
			syscall.Kill(-p.pgid, syscall.SIGKILL)
		}
		syscall.Kill(p.pid, syscall.SIGKILL)
	}
	return names
}

// killsGroup reports whether reapLeft kills the process group of p: only a group that p leads,
// and never the group of this process, own.
func killsGroup(p testProc, own int) bool { return p.pgid == p.pid && p.pgid != own }

type testProc struct {
	pid, pgid int
	command   string
}

// processesNaming lists the live processes whose command line holds s.
func processesNaming(t *testing.T, s string) []testProc {
	t.Helper()
	out, err := exec.Command("ps", "-axww", "-o", "pid=,pgid=,stat=,command=").Output()
	if err != nil {
		t.Errorf("ps: %v", err)
		return nil
	}
	var ps []testProc
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || strings.HasPrefix(f[2], "Z") {
			continue
		}
		cmd := strings.Join(f[3:], " ")
		if !strings.Contains(cmd, s) {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		pgid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		ps = append(ps, testProc{pid, pgid, cmd})
	}
	return ps
}

// processesNaming finds a process that a test left running, by a path of the test on its command
// line, and only while it runs.
func TestProcessesNamingFindsALeftProcess(t *testing.T) {
	root := filepath.Dir(t.TempDir())
	// The second command keeps sh from replacing itself with sleep, so the path stays on its line.
	p := exec.Command("sh", "-c", "sleep 30; :", filepath.Join(root, "marker"))
	p.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	found := false
	for begin := time.Now(); !found && time.Since(begin) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		for _, q := range processesNaming(t, root) {
			found = found || q.pid == p.Process.Pid
		}
	}
	syscall.Kill(-p.Process.Pid, syscall.SIGKILL)
	p.Wait()
	if !found {
		t.Fatal("the running process was not found")
	}
	for _, q := range processesNaming(t, root) {
		if q.pid == p.Process.Pid {
			t.Errorf("the ended process is still listed: %v", q)
		}
	}
}

// reapLeft kills a process that runs on past the grace, with the group that it leads, and names
// it; it never kills the group of the test process.
func TestReapLeftKillsALeftProcess(t *testing.T) {
	root := filepath.Dir(t.TempDir()) + string(filepath.Separator)
	leader := exec.Command("sh", "-c", "sleep 30 & sleep 30; :", root+"leader")
	leader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// The member is in the test's group, so only it is killed: its sleeps are short.
	member := exec.Command("sh", "-c", "while :; do sleep 0.1; done", root+"member")
	for _, c := range []*exec.Cmd{leader, member} {
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
	}
	defer syscall.Kill(-leader.Process.Pid, syscall.SIGKILL)
	defer member.Process.Kill()
	for begin := time.Now(); len(processesNaming(t, root)) < 2; time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 5*time.Second {
			t.Fatal("the processes did not start")
		}
	}
	begin := time.Now()
	left := reapLeft(t, root, 200*time.Millisecond)
	if len(left) != 2 || time.Since(begin) < 200*time.Millisecond {
		t.Errorf("reapLeft named %q after %v, want both processes after the grace", left, time.Since(begin))
	}
	for _, c := range []*exec.Cmd{leader, member} {
		err := c.Wait()
		if ws, ok := c.ProcessState.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
			t.Errorf("%v: %v, want killed", c.Args, err)
		}
	}
	// The leader's background sleep went with its group.
	if out, _ := exec.Command("pgrep", "-g", strconv.Itoa(leader.Process.Pid)).Output(); len(out) > 0 {
		t.Errorf("the leader's group runs on: %s", out)
	}
	own := syscall.Getpgrp()
	for _, c := range []struct {
		p    testProc
		want bool
	}{
		{testProc{pid: 10, pgid: 10}, true},
		{testProc{pid: 11, pgid: 10}, false},
		{testProc{pid: own, pgid: own}, false},
	} {
		if got := killsGroup(c.p, own); got != c.want {
			t.Errorf("killsGroup(%+v, %d) = %v, want %v", c.p, own, got, c.want)
		}
	}
}
