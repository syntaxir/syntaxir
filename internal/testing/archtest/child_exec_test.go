package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// childPrograms are the programs whose children a test runs only through childexec: the go command,
// node and the TypeScript compiler, which build or run generated programs.
var childPrograms = map[string]bool{"go": true, "node": true, "tsc": true, "npx": true}

// otherChildren are the program expressions of the exec.Command calls of tests that run neither go nor
// node: a test binary that runs itself again, a binary that a test built, and editors and tools of the
// tests that need them.
var otherChildren = map[string]bool{
	"os.Args[0]":                        true, // the test binary, run again as a child test
	"self":                              true, // the memory guard's own test binary
	"prog":                              true, // a program that the memory guard's tests built
	"bin":                               true, // a test binary or tool that a test built
	"bin.(string)":                      true, // the triage tool that complexitytest built
	"b.bins[p]":                         true, // a mutant's test binary, built by childexec
	"nvim":                              true, // the editor of the language server's test
	`filepath.Join(dir, "depmemo.bin")`: true, // a generated parser, built by childexec
	`filepath.Join(bin, "bash")`:        true, // bash of a test PATH
}

// childExecScope reports whether path, relative to the module root, holds test code: a test file, or a
// file of a package under internal/testing other than the memory guard (which runs test binaries),
// childexec itself and the import fixer (a command). The site has a module of its own.
func childExecScope(path string) bool {
	if strings.HasPrefix(path, "site/") {
		return false
	}
	if strings.HasSuffix(path, "_test.go") {
		return true
	}
	if !strings.HasPrefix(path, "internal/testing/") {
		return false
	}
	for _, own := range []string{"internal/testing/memguard/", "internal/testing/childexec/", "internal/testing/importgroups/fiximports/"} {
		if strings.HasPrefix(path, own) {
			return false
		}
	}
	return true
}

// directChildren returns the exec.Command and exec.CommandContext calls of src that run go, node or tsc
// or a program that otherChildren does not name, as file:line: program.
func directChildren(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	var bad []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || x.Name != "exec" || (sel.Sel.Name != "Command" && sel.Sel.Name != "CommandContext") {
			return true
		}
		i := 0
		if sel.Sel.Name == "CommandContext" {
			i = 1
		}
		if len(call.Args) <= i {
			return true
		}
		a := call.Args[i]
		text := string(src[fset.Position(a.Pos()).Offset:fset.Position(a.End()).Offset])
		if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil && !childPrograms[filepath.Base(s)] {
				return true
			}
		} else if otherChildren[text] {
			return true
		}
		bad = append(bad, fset.Position(call.Pos()).String()+": "+text)
		return true
	})
	return bad, nil
}

// TestChildrenThroughChildexec checks that tests run their go, node and tsc children only through
// childexec, which bounds how many run at once in a test binary: an exec.Command of test code runs a
// program named by a string literal other than go, node or tsc, or one of otherChildren.
func TestChildrenThroughChildexec(t *testing.T) {
	ls := childexec.Command("git", "-C", moduleRoot, "ls-files", "-z", "*.go")
	out, err := ls.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	checked := 0
	for _, p := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if !childExecScope(p) {
			continue
		}
		src, err := os.ReadFile(filepath.Join(moduleRoot, p))
		if err != nil {
			t.Fatal(err)
		}
		bad, err := directChildren(p, src)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, b := range bad {
			t.Errorf("%s runs its child with os/exec: use childexec.Command, or add the program to otherChildren if it is neither go nor node", b)
		}
	}
	if checked < 100 {
		t.Fatalf("checked %d files of test code, fewer than the tree holds", checked)
	}
}

// TestChildrenThroughChildexecNegative is the negative control of TestChildrenThroughChildexec: each
// direct child of go, node or tsc is found, and the children of other programs are not.
func TestChildrenThroughChildexecNegative(t *testing.T) {
	src := `package p

import (
	"context"
	"os"
	"os/exec"
)

func f(ctx context.Context, goBin, node, tsc string) {
	exec.Command("go", "build")
	exec.Command("/usr/local/go/bin/go", "test")
	exec.CommandContext(ctx, "node", "x.mjs")
	exec.Command(goBin, "run", ".")
	exec.Command(node, "x.mjs")
	exec.Command(tsc, "-p", ".")
	exec.Command("git", "status")
	exec.Command(os.Args[0], "-test.run=X")
	exec.CommandContext(ctx, "sh", "-c", "true")
}
`
	bad, err := directChildren("p.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`"go"`, `"/usr/local/go/bin/go"`, `"node"`, "goBin", "node", "tsc"}
	if len(bad) != len(want) {
		t.Fatalf("found %q, want the calls of %q", bad, want)
	}
	for i, w := range want {
		if !strings.HasSuffix(bad[i], ": "+w) {
			t.Errorf("finding %d is %q, want the call of %s", i, bad[i], w)
		}
	}
	for _, c := range []struct {
		path string
		in   bool
	}{
		{"internal/runtime/engine/action_code_test.go", true},
		{"internal/testing/codegentest/reference.go", true},
		{"internal/runtime/engine/api.go", false},
		{"internal/testing/childexec/childexec.go", false},
		{"internal/testing/memguard/exec.go", false},
		{"internal/testing/memguard/memguard_test.go", true},
		{"site/assets_test.go", false},
	} {
		if got := childExecScope(c.path); got != c.in {
			t.Errorf("childExecScope(%s) = %v, want %v", c.path, got, c.in)
		}
	}
}
