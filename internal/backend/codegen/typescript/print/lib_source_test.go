package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// libDir is the directory of the TypeScript library, from the directory of this package, in which
// go test runs.
var libDir = filepath.Join("..", "..", "..", "..", "..", "internal", "backend", "codegen", "typescript", "lib")

// readLib returns the text of the file name of the TypeScript library.
func readLib(t testing.TB, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(libDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestGuardedBodyDiffersFromBare pins the two forms of truncate that the setting ts-guarded-lengths selects: they
// differ, and the guarded one occurs once in the library source, which is what assembleLib replaces.
func TestGuardedBodyDiffersFromBare(t *testing.T) {
	if libSwitches[0].fast == libSwitches[0].ref {
		t.Fatal("the guarded body of truncate equals the bare store")
	}
	if n := strings.Count(readLib(t, "lib.ts"), libSwitches[0].fast); n != 1 {
		t.Fatalf("lib.ts has %d occurrences of the guarded body, want 1", n)
	}
}
