//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// tmpPrefix names the temporary directory of a guarded binary in the machine's temporary directory.
const tmpPrefix = "sxir-mg-"

// ownerFile, in a binary's temporary directory, holds the pid and the start time of its guard.
const ownerFile = ".owner"

// makeTmp gives the test binary of the guard me a temporary directory of its own, base/sxir-mg-<pid>,
// which becomes the binary's TMPDIR: its t.TempDir, the build caches of the go commands it runs and
// their work directories all go there, and the guard removes it once the binary has ended, also when
// the binary was killed and could not clean up. The directories of guards that are gone (a killed
// guard) are removed first; a directory whose owner file is missing or unreadable is left alone, as it
// is not known to be stale.
func makeTmp(base string, me entry) (string, error) {
	reapTmp(base)
	dir := filepath.Join(base, tmpPrefix+strconv.Itoa(me.owner))
	// A directory of this pid is a leftover of an earlier process with the same pid.
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	owner := fmt.Sprintf("%d %d\n", me.owner, me.ostart)
	if err := os.WriteFile(filepath.Join(dir, ownerFile), []byte(owner), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// reapTmp removes the temporary directories in base whose guard is gone, checked by its start time,
// so that a reused pid does not keep a stale directory alive; a guard whose start time cannot be
// read while its pid runs is left alone. It is best effort.
func reapTmp(base string) {
	ents, err := os.ReadDir(base)
	if err != nil {
		return
	}
	for _, d := range ents {
		if !d.IsDir() || !strings.HasPrefix(d.Name(), tmpPrefix) {
			continue
		}
		dir := filepath.Join(base, d.Name())
		b, err := os.ReadFile(filepath.Join(dir, ownerFile))
		if err != nil {
			continue
		}
		var pid int
		var start uint64
		if _, err := fmt.Sscan(string(b), &pid, &start); err != nil || pid <= 0 || start == 0 {
			continue
		}
		if st := startTime(pid); st != start {
			// No start time for a process that exists: it cannot be read, so the owner is not known
			// to be gone.
			if st == 0 && !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
				continue
			}
			if err := os.RemoveAll(dir); err != nil {
				fmt.Fprintf(os.Stderr, "memguard: cannot remove the stale temporary directory %s: %v\n", dir, err)
			}
		}
	}
}
