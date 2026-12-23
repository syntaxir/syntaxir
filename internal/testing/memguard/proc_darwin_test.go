//go:build darwin

package main

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// A descendant that is listed and then runs a set-user-ID program (a shell that runs top, or ps)
// cannot be read any more (EPERM): it counts zero, as the process list counts it, and does not stop
// the guard. An EPERM for a process of the caller's own user stays a lost measurement.
func TestSumFootprintSkipsADescendantThatRunsASetIDProgram(t *testing.T) {
	// top stays running; ps ends at once, and its zombie keeps the credentials of the program.
	var script string
	for _, c := range []struct{ prog, script string }{
		{"/usr/bin/top", "read x; exec /usr/bin/top -l 0 -s 1 -n 0 >/dev/null"},
		{"/bin/ps", "read x; exec /bin/ps -p 1 >/dev/null"},
	} {
		if fi, err := os.Stat(c.prog); err == nil && fi.Mode()&os.ModeSetuid != 0 {
			script = c.script
			break
		}
	}
	if script == "" {
		t.Skip("neither /usr/bin/top nor /bin/ps is set-user-ID here: the skip of set-id descendants in sumFootprint is untested")
	}
	sh := childexec.Command("/bin/sh", "-c", script)
	in, err := sh.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := sh.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sh.Process.Kill(); sh.Wait() })

	// The guard lists its descendants while the shell is still of this user.
	ps, err := processes()
	if err != nil {
		t.Fatal(err)
	}
	desc := tree(ps, os.Getpid(), 0)
	if !slices.Contains(desc, sh.Process.Pid) {
		t.Fatalf("the listed descendants %v leave out the shell %d", desc, sh.Process.Pid)
	}
	if _, err := footprint(sh.Process.Pid); err != nil {
		t.Fatalf("the shell before its exec: %v", err)
	}

	// Then the shell becomes the set-user-ID program.
	io.WriteString(in, "\n")
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, err := footprint(sh.Process.Pid)
		if errors.Is(err, syscall.EPERM) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the footprint of the set-user-ID program stays readable: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !setID(sh.Process.Pid, syscall.EPERM) {
		t.Fatal("setID of the set-user-ID program = false, want true")
	}
	if _, err := sumFootprint(desc); err != nil {
		t.Fatalf("sumFootprint over a descendant that runs a set-user-ID program: %v", err)
	}
	if slices.ContainsFunc(must(t, processes), func(p proc) bool { return p.pid == sh.Process.Pid }) {
		t.Fatal("the process list holds the set-user-ID program, which the guard cannot read")
	}

	// Only EPERM, and only for a process that changed its credentials or runs as another user.
	if setID(sh.Process.Pid, syscall.EACCES) {
		t.Fatal("setID with EACCES = true, want false")
	}
	if setID(os.Getpid(), syscall.EPERM) {
		t.Fatal("setID of this process = true, want false: an EPERM for the own user is a lost measurement")
	}
}

// setID holds for a process of this user that ran a set-group-ID program (P_SUGID alone, the
// effective user unchanged) and for a process that has ended.
func TestSetIDOfASetGIDProgramAndAnEndedProcess(t *testing.T) {
	const prog = "/usr/bin/write" // set-group-ID tty; it ends at once without a terminal
	if fi, err := os.Stat(prog); err != nil || fi.Mode()&os.ModeSetgid == 0 || fi.Mode()&os.ModeSetuid != 0 {
		t.Skipf("%s is not set-group-ID only here: the P_SUGID clause of setID is tested only by TestSetIDInfo", prog)
	}
	c := exec.Command(prog, "nobody")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	pid := c.Process.Pid
	defer c.Wait()
	// Its zombie keeps the credentials until Wait reaps it.
	deadline := time.Now().Add(10 * time.Second)
	for {
		info, err := kinfoProc(pid)
		if err != nil {
			t.Fatal(err)
		}
		if len(info) >= kinfoProcSize && binary.LittleEndian.Uint32(info[kinfoFlag:])&pSUGID != 0 {
			if uid := binary.LittleEndian.Uint32(info[kinfoUID:]); uid != uint32(os.Geteuid()) {
				t.Fatalf("%s runs as user %d, want this user %d", prog, uid, os.Geteuid())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s never shows P_SUGID", prog)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !setID(pid, syscall.EPERM) {
		t.Fatalf("setID of %s (P_SUGID, this user) = false, want true", prog)
	}

	ended := exec.Command("/usr/bin/true")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	if !setID(ended.Process.Pid, syscall.EPERM) {
		t.Fatal("setID of an ended process = false, want true")
	}
}

func TestSetIDInfo(t *testing.T) {
	const me = 501
	info := func(flag, uid uint32) []byte {
		b := make([]byte, kinfoProcSize)
		binary.LittleEndian.PutUint32(b[kinfoFlag:], flag)
		binary.LittleEndian.PutUint32(b[kinfoUID:], uid)
		return b
	}
	yes := func() bool { return true }
	no := func() bool { return false }
	for _, c := range []struct {
		name  string
		info  []byte
		ended func() bool
		want  bool
	}{
		{"no information, ended (ESRCH)", nil, yes, true},
		{"no information, not ended", nil, no, false},
		{"short information with P_SUGID", info(pSUGID, 0)[:kinfoProcSize-1], yes, false},
		{"P_SUGID, this user", info(pSUGID, me), no, true},
		{"another user, no P_SUGID", info(0, 0), no, true},
		{"this user, no P_SUGID", info(0, me), yes, false},
		{"other flags only", info(^uint32(pSUGID), me), no, false},
	} {
		if got := setIDInfo(c.info, me, c.ended); got != c.want {
			t.Errorf("%s: setIDInfo = %v, want %v", c.name, got, c.want)
		}
	}
}

func must[T any](t *testing.T, f func() (T, error)) T {
	t.Helper()
	v, err := f()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// awaitExit leaves an ended child a zombie, whose lifetime peak footprint the kernel still keeps: the read finds
// the 128 MiB the hog touched, and Wait then reaps the child with its status. Once reaped, the peak cannot be
// read, which is why exec reads it in between: the child's peak resident size, which outlives the reaping, leaves
// out the pages that the system compressed or swapped out under memory pressure.
func TestAwaitExitKeepsTheLifetimePeak(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = append(os.Environ(), "MEMGUARD_TEST_HOG=128")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if err := awaitExit(pid); err != nil {
		cmd.Wait()
		t.Fatalf("awaitExit: %v", err)
	}
	peak, err := peakFootprint(pid)
	if err != nil || peak < 128<<20 {
		t.Errorf("the zombie's lifetime peak footprint is %d bytes (%v), want at least the 128 MiB the hog touched", peak, err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("Wait after awaitExit: %v, want the hog's status 0", err)
	}
	if _, err := peakFootprint(pid); !gone(err) {
		t.Errorf("the reaped child's peak footprint read %v, want ESRCH", err)
	}
}
