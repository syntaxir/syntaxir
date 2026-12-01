package codegentest

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

func TestWithWitnessTag(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "-tags=sxir_feature_witness",
		"-trimpath":              "-trimpath -tags=sxir_feature_witness",
		"-tags=sxir_x -trimpath": "-tags=sxir_x,sxir_feature_witness -trimpath",
		"-trimpath --tags=a,b":   "-trimpath --tags=a,b,sxir_feature_witness",
		"-tags= -mod=mod":        "-tags=sxir_feature_witness -mod=mod",
	} {
		if got := WithWitnessTag(in); got != want {
			t.Errorf("WithWitnessTag(%q) = %q, want %q", in, got, want)
		}
	}
}

// reapGoCaches removes the caches of SetGoCache whose process is gone, and keeps those of running
// processes and every other directory.
func TestReapGoCaches(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("processes are not checked on Windows")
	}
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Join(p, "00"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	stale := mk(goCachePrefix + strconv.Itoa(gone.Process.Pid) + "-1")
	live := mk(goCachePrefix + strconv.Itoa(os.Getpid()) + "-2")
	old := mk(goCachePrefix + "123")
	other := mk("go-build1")
	reapGoCaches(dir)
	for p, want := range map[string]bool{stale: false, live: true, old: true, other: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s: present %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
}
