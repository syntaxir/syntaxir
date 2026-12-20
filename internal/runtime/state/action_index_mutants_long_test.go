//go:build sxir_long

package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestActionIndexMutants is the proof that TestActionIndexPlacesOneElement pins the engine's seq.get: with
// the source of each mutant, it fails.
func TestActionIndexMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
	}{
		{"an index materializes the elements", mutanttest.Edit{File: "internal/runtime/state/action_value.go",
			Old: "t, d := valueimpl.Follow(x.(*valueimpl.Node), 0)\n\te, ed := D(t).Elem(i)\n\treturn p.shift(e, d+ed)",
			New: "items, _ := p.valItems(x)\n\treturn items[i]"}},
		{"an index drops the distance of a shift object of the list", mutanttest.Edit{File: "internal/runtime/state/action_value.go",
			Old: "return p.shift(e, d+ed)", New: "_ = d\n\treturn p.shift(e, ed)"}},
		{"an index drops the distance of the path in a chunked list", mutanttest.Edit{File: "internal/runtime/state/action_value.go",
			Old: "return p.shift(e, d+ed)", New: "_ = ed\n\treturn p.shift(e, d)"}},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			abs := filepath.Join(root, filepath.FromSlash(m.edit.File))
			src, err := os.ReadFile(abs)
			if err != nil {
				t.Fatal(err)
			}
			mutated, err := m.edit.Apply(string(src))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, filepath.Base(abs))
			if err := os.WriteFile(path, []byte(mutated), 0o644); err != nil {
				t.Fatal(err)
			}
			overlay, err := json.Marshal(map[string]map[string]string{"Replace": {abs: path}})
			if err != nil {
				t.Fatal(err)
			}
			overlayPath := filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(overlayPath, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			// -vet=off: the verdict reads what the test reports, and vet would only analyze the mutated code again.
			cmd := childexec.Command("go", "test", "-overlay="+overlayPath, "-count=1", "-vet=off", "-run", "^TestActionIndexPlacesOneElement$", "./internal/runtime/state")
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-trimpath")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("the index test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestActionIndexPlacesOneElement") {
				t.Fatalf("the mutant %q fails no index test:\n%s", m.name, out)
			}
		})
	}
}
