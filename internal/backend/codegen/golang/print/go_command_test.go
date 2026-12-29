package print_test

import (
	"os/exec"
	"testing"
)

// goCommand returns the go command of the PATH, which builds and runs the generated programs of a test. It
// skips the test when there is none.
func goCommand(t testing.TB) string {
	t.Helper()
	path, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go command not found")
	}
	return path
}
