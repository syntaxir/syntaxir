//go:build unix

package codegentest

import (
	"errors"
	"syscall"
)

// processAlive reports whether a process with the pid runs; one that cannot be signalled (EPERM)
// runs.
func processAlive(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
