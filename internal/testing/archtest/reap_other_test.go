//go:build !unix

package archtest

import "testing"

// reapProcesses is a no-op where the scripts under test do not run.
func reapProcesses(*testing.T) {}
