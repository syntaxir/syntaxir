// Package inlinetest returns the compiler's inlining decisions to the tests that keep functions inlinable.
package inlinetest

import (
	"crypto/rand"
	"fmt"
	"os"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// packageLine is the line that go build prints before the compiler's output of a package.
var packageLine = regexp.MustCompile(`(?m)^# \S+`)

// Decisions compiles the packages at the import paths or relative paths pkgs, from the directory dir (the
// test's own if it is empty), and returns what the compiler prints with -m=2. It skips t in short mode and
// fails it unless the compiler printed decisions for every package.
//
// The packages are compiled anew at each call. The go command replays the output of a package that is in the
// build cache, but it ignores a failure to read that output, and then a build prints nothing and succeeds,
// which would read as no function being inlinable.
func Decisions(t testing.TB, dir string, pkgs ...string) []byte {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the compiler")
	}
	// The flags of the compiler are a part of the key of the cache. -D sets the path for relative imports, which
	// no package of a module has, so a random one changes the key and nothing else.
	cmd := childexec.Command("go", append([]string{"build", "-o", os.DevNull, "-gcflags=-m=2 -D=" + rand.Text()}, pkgs...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	if err := complete(out, len(pkgs)); err != nil {
		t.Fatal(err)
	}
	return out
}

// complete returns an error unless out holds the compiler's output of n packages.
func complete(out []byte, n int) error {
	if got := len(packageLine.FindAll(out, -1)); got != n {
		return fmt.Errorf("go build printed the inlining decisions of %d packages, want %d, so nothing is known about the others:\n%s", got, n, out)
	}
	return nil
}
