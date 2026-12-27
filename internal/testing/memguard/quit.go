//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// runQuit sends SIGQUIT, through the logged path, to the running test binaries of the jobs whose id
// starts with prefix, as the ledger lists them, so that each prints the stacks of its running tests;
// the jobs go on. It prints one line per binary signalled and returns 1 when there is none.
func runQuit(prefix, why string) int {
	dir := os.Getenv("SXIR_MEM_DIR")
	if dir == "" {
		fatalf("SXIR_MEM_DIR is not set: run through hack/memguard.sh")
	}
	l, err := openLedger(dir)
	if err != nil {
		fatalf("quit: ledger: %v", err)
	}
	var bins []entry
	if err := l.update(os.Getpid(), lazyProcesses(), func(others []entry) error {
		for _, o := range others {
			if o.kind == kindBin && o.child > 0 && strings.HasPrefix(o.job, prefix) {
				bins = append(bins, o)
			}
		}
		return nil
	}); err != nil {
		fatalf("quit: ledger: %v", err)
	}
	sent := 0
	for _, b := range bins {
		if signalLogged(dir, b.job, map[int]uint64{b.child: b.cstart}, syscall.SIGQUIT, "test binary "+b.label, why) == 1 {
			fmt.Printf("sent SIGQUIT to pid %d (test binary %s of job %s)\n", b.child, b.label, b.job)
			sent++
		}
	}
	if sent == 0 {
		fmt.Fprintf(os.Stderr, "memguard: quit: no running test binary of a job %s*\n", prefix)
		return 1
	}
	return 0
}
