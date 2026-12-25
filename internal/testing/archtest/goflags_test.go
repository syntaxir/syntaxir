package archtest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// runtimeGOROOTs returns the uses of runtime.GOROOT in src, as file:line. In a test binary built with
// -trimpath, which the tree declares (hack/goflags), it returns "", so a path built from it names no
// program; a test finds the go command on PATH, where go test puts the toolchain that runs it.
func runtimeGOROOTs(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	local := ""
	for _, im := range f.Imports {
		if path, _ := strconv.Unquote(im.Path.Value); path == "runtime" {
			local = "runtime"
			if im.Name != nil {
				local = im.Name.Name
			}
		}
	}
	var bad []string
	if local == "" || local == "_" {
		return bad, nil
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			if x, ok := n.X.(*ast.Ident); ok && x.Name == local && n.Sel.Name == "GOROOT" {
				bad = append(bad, fset.Position(n.Pos()).String())
			}
		case *ast.Ident:
			if local == "." && n.Name == "GOROOT" {
				bad = append(bad, fset.Position(n.Pos()).String())
			}
		}
		return true
	})
	return bad, nil
}

// TestNoRuntimeGOROOT checks that no tracked Go file uses runtime.GOROOT (runtimeGOROOTs).
func TestNoRuntimeGOROOT(t *testing.T) {
	out, err := childexec.Command("git", "-C", moduleRoot, "ls-files", "-z", "*.go").Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	checked := 0
	for _, p := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		src, err := os.ReadFile(filepath.Join(moduleRoot, p))
		if err != nil {
			t.Fatal(err)
		}
		bad, err := runtimeGOROOTs(p, src)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, b := range bad {
			t.Errorf("%s uses runtime.GOROOT, which is empty under -trimpath: run the go command of PATH (\"go\")", b)
		}
	}
	if checked < 500 {
		t.Fatalf("checked %d files, fewer than the tree holds", checked)
	}
}

// TestNoRuntimeGOROOTNegative is the negative control of TestNoRuntimeGOROOT: each form of the use is
// found, and a GOROOT of another package or of go env is not.
func TestNoRuntimeGOROOTNegative(t *testing.T) {
	for src, want := range map[string]int{
		"package p\nimport \"runtime\"\nvar a = runtime.GOROOT()\nvar b = runtime.GOROOT":                      2,
		"package p\nimport rt \"runtime\"\nvar a = rt.GOROOT()":                                                1,
		"package p\nimport . \"runtime\"\nvar a = GOROOT()":                                                    1,
		"package p\nimport \"runtime\"\nvar a, b = runtime.NumCPU(), \"GOROOT\"\nvar c = build.Default.GOROOT": 0,
		"package p\nvar a = runtime.GOROOT()":                                                                  0,
	} {
		bad, err := runtimeGOROOTs("p.go", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if len(bad) != want {
			t.Errorf("%q: found %v, want %d uses", src, bad, want)
		}
	}
}

// flagTree returns a git worktree of a module named syntaxir.dev/sxir whose hack/goflags holds flags; a
// tree with flags "-" has no such file.
func flagTree(t *testing.T, flags string) string {
	t.Helper()
	w := t.TempDir()
	mustRun(t, w, repoEnv(), "git", "init", "-q")
	write(t, filepath.Join(w, "go.mod"), "module syntaxir.dev/sxir\n", 0o644)
	if flags != "-" {
		write(t, filepath.Join(w, "hack", "goflags"), flags, 0o644)
	}
	return w
}

func TestDeclaredBuildFlags(t *testing.T) {
	needTools(t)
	script := filepath.Join(moduleRoot, "hack", "build-flags.sh")
	abs, err := filepath.Abs(script)
	if err != nil {
		t.Fatal(err)
	}
	env := func(goflags string) []string {
		return append(slices.DeleteFunc(repoEnv(), func(kv string) bool { return strings.HasPrefix(kv, "GOFLAGS=") }), "GOFLAGS="+goflags)
	}
	if got := mustRun(t, ".", env(""), "bash", abs, "declared", moduleRoot); got != "-trimpath\n" {
		t.Errorf("this tree declares %q, want -trimpath", got)
	}
	two := flagTree(t, "# why\n-trimpath -buildvcs=false # more\n")
	for _, c := range []struct{ mode, goflags, dir, want string }{
		{"declared", "", two, "-trimpath -buildvcs=false\n"},
		{"declared", "", flagTree(t, "-"), ""},
		{"declared", "", t.TempDir(), ""},
		{"merge", "-mod=mod -trimpath", two, "-mod=mod -trimpath -buildvcs=false\n"},
		{"merge", "-mod=mod", flagTree(t, "-"), "-mod=mod\n"},
	} {
		if got := mustRun(t, ".", env(c.goflags), "bash", abs, c.mode, c.dir); got != c.want {
			t.Errorf("%s of GOFLAGS %q in %s: %q, want %q", c.mode, c.goflags, c.dir, got, c.want)
		}
	}
	for _, bad := range []string{"trimpath", "-p=2", "-exec=x", `-ldflags="-s"`} {
		out, err := runIn(t, ".", env(""), "bash", abs, "declared", flagTree(t, bad))
		var e *exec.ExitError
		if !errors.As(err, &e) || e.ExitCode() != 2 {
			t.Errorf("a tree declaring %s: %v %q, want status 2", bad, err, out)
		}
	}
}

// TestMemguardEnvAddsTreeBuildFlags checks that the wiring of a job adds the build flags of the tree of
// its working directory to GOFLAGS, and none for a tree without them.
func TestMemguardEnvAddsTreeBuildFlags(t *testing.T) {
	needTools(t)
	script, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	wired := func(dir string) string {
		t.Helper()
		base := slices.DeleteFunc(repoEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU") || strings.HasPrefix(kv, "GOFLAGS=")
		})
		out := mustRun(t, dir, append(base, "SXIR_MEM_DIR="+t.TempDir(), "SXIR_MEM_BUILD_DIR="+memDir(t)), "bash", script, "env")
		for line := range strings.SplitSeq(out, "\n") {
			if v, ok := strings.CutPrefix(line, "export GOFLAGS="); ok {
				return v
			}
		}
		t.Fatalf("no GOFLAGS in %q", out)
		return ""
	}
	if got := wired(flagTree(t, "-trimpath\n")); !strings.Contains(got, "-trimpath -exec=") {
		t.Errorf("GOFLAGS of a tree declaring -trimpath: %s", got)
	}
	if got := wired(flagTree(t, "-")); strings.Contains(got, "-trimpath ") {
		t.Errorf("GOFLAGS of a tree declaring nothing: %s", got)
	}
}

// TestBenchlockTimedRefusesDifferingBuildFlags checks that a timed job whose command names SyntaxIR
// trees of differing build flags does not start, that one of agreeing trees does and records its flags,
// and that a shared job, which measures no time, runs either way.
func TestBenchlockTimedRefusesDifferingBuildFlags(t *testing.T) {
	needTools(t)
	lane := flagTree(t, "-trimpath\n")
	same := flagTree(t, "-trimpath\n")
	other := flagTree(t, "-")
	script := scriptPath(t, "benchlock.sh")
	run := func(state, class string, words ...string) (string, error) {
		t.Helper()
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS="+class)
		return runIn(t, lane, env, "bash", append([]string{script, "ab", "true"}, words...)...)
	}
	out, err := run(t.TempDir(), "exclusive", "-base="+other)
	var e *exec.ExitError
	if !errors.As(err, &e) || e.ExitCode() != 2 || !strings.Contains(out, "same flags") {
		t.Errorf("a timed job over differing trees: %v %q, want status 2 and the reason", err, out)
	}
	state := t.TempDir()
	if out, err := run(state, "exclusive", same); err != nil {
		t.Fatalf("a timed job over agreeing trees: %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(state, "benchlock-flags.log"))
	if err != nil || !strings.Contains(string(b), "goflags=-trimpath ") {
		t.Errorf("benchlock-flags.log: %v %q, want the job's flags", err, b)
	}
	if out, err := run(t.TempDir(), "shared", other); err != nil {
		t.Errorf("a shared job over differing trees: %v\n%s", err, out)
	}
}
