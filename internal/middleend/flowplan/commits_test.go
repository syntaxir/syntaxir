package flowplan

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCommittingIsNotWired checks that no backend runs Committing yet: the backends do not run the
// operations of commit points, so a pipeline that set lowerdata.Options.Commits would build parsers
// that fail. The check goes when the first backend runs the operations and its pipeline calls
// Committing.
func TestCommittingIsNotWired(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	for _, dir := range []string{"internal", "pkg", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(src), "flowplan.Committing") {
				t.Errorf("%s calls flowplan.Committing before a backend runs the operations of commit points", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
