package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestWasmSmoke builds the playground for WebAssembly and the sxir command, and runs
// testdata/smoke.mjs in Node, which compares the WebAssembly API with the command on every example of
// examples.txt. It fails when node is not installed (SKIP_NODE=1 skips it) and is skipped in -short mode.
func TestWasmSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("builds WebAssembly; skipped in -short mode")
	}
	node := tooltest.RequireNode(t)
	goTool := filepath.Join(goEnv(t, "GOROOT"), "bin", "go")
	dir := t.TempDir()
	wasm := filepath.Join(dir, "sxir.wasm")
	cli := filepath.Join(dir, "sxir")

	build := childexec.Command(goTool, "build", "-o", wasm, ".")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building sxir.wasm: %v\n%s", err, out)
	}
	if out, err := childexec.Command(goTool, "build", "-o", cli, "../sxir").CombinedOutput(); err != nil {
		t.Fatalf("building sxir: %v\n%s", err, out)
	}
	wasmExec := filepath.Join(goEnv(t, "GOROOT"), "lib", "wasm", "wasm_exec.js")
	if _, err := os.Stat(wasmExec); err != nil {
		t.Fatalf("wasm_exec.js: %v", err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command(node, "testdata/smoke.mjs", "--wasm", wasm, "--wasm-exec", wasmExec, "--cli", cli, "--repo", repo)
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatalf("smoke test failed: %v", err)
	}
}

func goEnv(t *testing.T, name string) string {
	t.Helper()
	out, err := childexec.Command("go", "env", name).Output()
	if err != nil {
		t.Fatalf("go env %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}
