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

// shells are the programs that run a command line of their own: with -c (sh, bash, zsh) or as their
// arguments (env).
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "env": true}

// directChildren returns the children of src that a test starts with os/exec rather than childexec, as
// file:line: what: the exec.Command and exec.CommandContext calls (os/exec imported under any name, or
// dot-imported) that run go, node, tsc or npx, a program that otherChildren does not name, or a shell
// whose command line names one of them or is not a literal; and every exec.Cmd literal. A file that makes
// a childexec.Worker must also call childexec.Acquire, the slot of each job of the worker.
//
// It is a lint, not a proof: a program name that a variable holds is judged by the variable's text, a
// child started through another package or by os.StartProcess is not seen, and the Acquire of a worker's
// job is checked only to exist in the file.
func directChildren(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	execName, childexecName := "", ""
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		local := filepath.Base(path)
		if im.Name != nil {
			local = im.Name.Name
		}
		switch path {
		case "os/exec":
			execName = local
		case "syntaxir.dev/sxir/internal/testing/childexec":
			childexecName = local
		}
	}
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	// execFunc reports the name of the os/exec function that fun names, or "".
	execFunc := func(fun ast.Expr) string {
		switch fun := fun.(type) {
		case *ast.SelectorExpr:
			if x, ok := fun.X.(*ast.Ident); ok && execName != "" && execName != "." && x.Name == execName {
				return fun.Sel.Name
			}
		case *ast.Ident:
			if execName == "." {
				return fun.Name
			}
		}
		return ""
	}
	literal := func(e ast.Expr) (string, bool) {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(lit.Value)
		return v, err == nil
	}
	namesChild := func(line string) bool {
		for _, w := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\n;&|()`$\"'", r) }) {
			if childPrograms[filepath.Base(w)] {
				return true
			}
		}
		return false
	}
	var bad []string
	workers, acquires := 0, 0
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if execName != "" && (execFunc(n.Type) == "Cmd") {
				bad = append(bad, fset.Position(n.Pos()).String()+": "+text(n.Type)+" literal")
			}
			return true
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && childexecName != "" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == childexecName {
					switch sel.Sel.Name {
					case "Worker":
						workers++
					case "Acquire":
						acquires++
					}
				}
			}
			fn := execFunc(n.Fun)
			if fn != "Command" && fn != "CommandContext" {
				return true
			}
			i := 0
			if fn == "CommandContext" {
				i = 1
			}
			if len(n.Args) <= i {
				return true
			}
			a, rest := n.Args[i], n.Args[i+1:]
			if prog, ok := literal(a); ok {
				base := filepath.Base(prog)
				if !childPrograms[base] && !(shells[base] && shellRunsChild(base, rest, literal, namesChild)) {
					return true
				}
			} else if otherChildren[text(a)] {
				return true
			}
			bad = append(bad, fset.Position(n.Pos()).String()+": "+text(a))
		}
		return true
	})
	if workers > 0 && acquires == 0 {
		bad = append(bad, name+": makes a childexec.Worker but takes no slot for its jobs (childexec.Acquire)")
	}
	return bad, nil
}

// shellRunsChild reports whether the shell sh, with the arguments args, may run go, node, tsc or npx: its
// command line (after -c, or every argument of env) names one, or is not a literal. A shell that runs a
// script file is judged by nothing more than its literal arguments.
func shellRunsChild(sh string, args []ast.Expr, literal func(ast.Expr) (string, bool), namesChild func(string) bool) bool {
	line := args
	if sh != "env" {
		line = nil
		for i, a := range args {
			if v, ok := literal(a); ok && v == "-c" && i+1 < len(args) {
				line = args[i+1 : i+2]
				break
			}
		}
	}
	for _, a := range line {
		v, ok := literal(a)
		if !ok || namesChild(v) {
			return true
		}
	}
	return false
}

// TestChildrenThroughChildexec checks that tests run their go, node and tsc children only through
// childexec, which bounds how many run at once in a test binary (directChildren, a lint: see its limits).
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

func f(ctx context.Context, goBin, node, tsc, script string) {
	exec.Command("go", "build")
	exec.Command("/usr/local/go/bin/go", "test")
	exec.CommandContext(ctx, "node", "x.mjs")
	exec.Command(goBin, "run", ".")
	exec.Command(node, "x.mjs")
	exec.Command(tsc, "-p", ".")
	exec.Command("npx", "tsc")
	exec.Command("sh", "-c", "cd x && go build")
	exec.Command("bash", "-c", script)
	exec.Command("env", "GOOS=js", "go", "build")
	_ = &exec.Cmd{Path: "/bin/true"}
	exec.Command("git", "status")
	exec.Command(os.Args[0], "-test.run=X")
	exec.CommandContext(ctx, "sh", "-c", "true")
	exec.Command("bash", "x.sh", "gopher")
	_ = []*exec.Cmd{}
}
`
	aliased := `package p

import run "os/exec"

func f() { run.Command("go", "vet"); run.Command("git", "log") }
`
	dotted := `package p

import . "os/exec"

func f() { Command("node", "x.mjs"); _ = Cmd{} }
`
	worker := `package p

import "syntaxir.dev/sxir/internal/testing/childexec"

func f() { childexec.Worker("node", "w.mjs").Start() }
`
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"p.go", src, []string{`"go"`, `"/usr/local/go/bin/go"`, `"node"`, "goBin", "node", "tsc", `"npx"`, `"sh"`, `"bash"`, `"env"`, "exec.Cmd literal"}},
		{"aliased.go", aliased, []string{`"go"`}},
		{"dotted.go", dotted, []string{`"node"`, "Cmd literal"}},
		{"worker.go", worker, []string{"takes no slot for its jobs (childexec.Acquire)"}},
	} {
		bad, err := directChildren(c.name, []byte(c.src))
		if err != nil {
			t.Fatal(err)
		}
		if len(bad) != len(c.want) {
			t.Errorf("%s: found %q, want the calls of %q", c.name, bad, c.want)
			continue
		}
		for i, w := range c.want {
			if !strings.HasSuffix(bad[i], ": "+w) && !strings.HasSuffix(bad[i], " "+w) {
				t.Errorf("%s: finding %d is %q, want %s", c.name, i, bad[i], w)
			}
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
