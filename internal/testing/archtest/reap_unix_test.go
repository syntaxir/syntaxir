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
// on their own; then the test fails, naming them, and they are killed with their process groups.
func reapProcesses(t *testing.T) {
	t.Helper()
	if _, loaded := reaped.LoadOrStore(t, true); loaded {
		return
	}
	root := filepath.Dir(t.TempDir())
	t.Cleanup(func() {
		defer reaped.Delete(t)
		var left []testProc
		for begin := time.Now(); ; time.Sleep(100 * time.Millisecond) {
			left = processesNaming(t, root)
			if len(left) == 0 {
				return
			}
			if time.Since(begin) > 3*time.Second {
				break
			}
		}
		own := syscall.Getpgrp()
		var names []string
		for _, p := range left {
			names = append(names, strconv.Itoa(p.pid)+" "+p.command)
			if p.pgid == p.pid && p.pgid != own {
				syscall.Kill(-p.pgid, syscall.SIGKILL)
			}
			syscall.Kill(p.pid, syscall.SIGKILL)
		}
		t.Errorf("the test left processes running; killed them with their process groups:\n%s", strings.Join(names, "\n"))
	})
}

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
