//go:build darwin

package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"
)

// A descendant that is listed and then runs a set-user-ID program (a shell that runs ps, top) cannot
// be read any more (EPERM): it counts zero, as the process list counts it, and does not stop the
// guard. An EPERM for a process of the caller's own user stays a lost measurement.
func TestSumFootprintSkipsADescendantThatRunsASetIDProgram(t *testing.T) {
	const prog = "/usr/bin/top"
	if fi, err := os.Stat(prog); err != nil || fi.Mode()&os.ModeSetuid == 0 {
		t.Skipf("%s is not a set-user-ID program here", prog)
	}
	sh := exec.Command("/bin/sh", "-c", "read x; exec "+prog+" -l 0 -s 1 -n 0 >/dev/null")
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
			t.Fatalf("the footprint of %s stays readable: %v", prog, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !setID(sh.Process.Pid, syscall.EPERM) {
		t.Fatalf("setID(%s) = false, want true", prog)
	}
	if _, err := sumFootprint(desc); err != nil {
		t.Fatalf("sumFootprint over a descendant that runs %s: %v", prog, err)
	}
	if slices.ContainsFunc(must(t, processes), func(p proc) bool { return p.pid == sh.Process.Pid }) {
		t.Fatalf("the process list holds %s, which the guard cannot read", prog)
	}

	// Only EPERM, and only for a process that changed its credentials or runs as another user.
	if setID(sh.Process.Pid, syscall.EACCES) {
		t.Fatal("setID with EACCES = true, want false")
	}
	if setID(os.Getpid(), syscall.EPERM) {
		t.Fatal("setID of this process = true, want false: an EPERM for the own user is a lost measurement")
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
