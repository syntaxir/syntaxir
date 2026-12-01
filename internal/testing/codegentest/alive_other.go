//go:build !unix

package codegentest

// processAlive reports every process as running where it cannot be checked, so that no cache is
// removed.
func processAlive(int) bool { return true }
