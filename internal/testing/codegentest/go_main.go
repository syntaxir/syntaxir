package codegentest

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// RunGoParserMain builds the generated Go parser code as the module fixture with the program main,
// which imports it as "fixture", runs the program and returns what it prints.
func RunGoParserMain(t *testing.T, code []byte, main string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string][]byte{
		"go.mod":       []byte(GoMod("fixture")),
		"parser.go":    code,
		"main/main.go": []byte(main),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}
