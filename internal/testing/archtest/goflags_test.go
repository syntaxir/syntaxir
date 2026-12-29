package archtest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// ciJobsWithoutBuildFlags returns the jobs of the workflow that set up Go and do not set GOFLAGS to the
// declared build flags before it.
func ciJobsWithoutBuildFlags(workflow string) (jobs int, missing []string) {
	_, body, _ := strings.Cut(workflow, "\njobs:\n")
	var name, job string
	check := func() {
		before, _, ok := strings.Cut(job, "uses: actions/setup-go@")
		if !ok {
			return
		}
		jobs++
		if !strings.Contains(before, "build-flags.sh merge ") || !strings.Contains(before, `echo "GOFLAGS=$flags" >> "$GITHUB_ENV"`) {
			missing = append(missing, name)
		}
	}
	for line := range strings.Lines(body) {
		if strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") && strings.HasSuffix(line, ":\n") {
			check()
			name, job = strings.TrimSuffix(strings.TrimSpace(line), ":"), ""
		}
		job += line
	}
	check()
	return jobs, missing
}

// TestCIUsesDeclaredBuildFlags checks that every job of the workflow that runs Go builds with the flags of
// the tree, with a negative control.
func TestCIUsesDeclaredBuildFlags(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(moduleRoot, ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if jobs, missing := ciJobsWithoutBuildFlags(string(b)); jobs < 7 || len(missing) != 0 {
		t.Errorf("%d jobs set up Go; without the build flags: %v", jobs, missing)
	}
	const planted = "on: push\njobs:\n  a:\n    steps:\n      - uses: actions/setup-go@v5\n  b:\n    steps:\n" +
		"      - run: |\n          flags=$(hack/build-flags.sh merge .) || exit 1\n          echo \"GOFLAGS=$flags\" >> \"$GITHUB_ENV\"\n" +
		"      - uses: actions/setup-go@v5\n"
	if jobs, missing := ciJobsWithoutBuildFlags(planted); jobs != 2 || !slices.Equal(missing, []string{"a"}) {
		t.Errorf("negative control: %d jobs, without the flags %v, want 2 and [a]", jobs, missing)
	}
}

// gorootHelper is the package that sets the GOROOT of go/build.Default for the tests
// (typecheck.BuildContext), the one place that names it.
const gorootHelper = "internal/testing/typecheck/"

// gorootUses returns the uses in the Go file src of what needs the GOROOT compiled into the binary, as
// file:line: what. In a test binary built with -trimpath, which the tree declares (hack/goflags), that
// GOROOT is "": runtime.GOROOT names no directory, so a path built from it names no program, and
// go/build.Default, build.Import, importer.Default and an importer of go/importer without a lookup
// find no standard package (go/build reads a directory without it, as build.ImportDir does). A test runs the go command of PATH, where go test puts the toolchain that
// runs it, and type-checks with internal/testing/typecheck.
func gorootUses(name string, src []byte) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	var bad []string
	report := func(n ast.Node, what string) {
		bad = append(bad, fset.Position(n.Pos()).String()+": "+what)
	}
	// The local names of the imports that hold the uses.
	local := map[string]string{}
	for _, im := range f.Imports {
		path, _ := strconv.Unquote(im.Path.Value)
		base := map[string]string{"runtime": "runtime", "go/build": "build", "go/importer": "importer"}[path]
		if base == "" {
			continue
		}
		n := base
		if im.Name != nil {
			n = im.Name.Name
		}
		switch n {
		case "_":
		case ".":
			report(im, "dot import of "+path)
		default:
			local[n] = base
		}
	}
	selected := func(e ast.Expr) string {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return ""
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || local[x.Name] == "" {
			return ""
		}
		return local[x.Name] + "." + sel.Sel.Name
	}
	noLookup := func(args []ast.Expr, i int) bool {
		if len(args) <= i {
			return false
		}
		id, ok := args[i].(*ast.Ident)
		return ok && id.Name == "nil"
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			switch what := selected(n); what {
			case "runtime.GOROOT", "build.Import", "importer.Default":
				report(n, what)
			case "build.Default":
				if !strings.HasPrefix(name, gorootHelper) {
					report(n, what)
				}
			}
		case *ast.CallExpr:
			switch what := selected(n.Fun); {
			case what == "importer.ForCompiler" && noLookup(n.Args, 2), what == "importer.For" && noLookup(n.Args, 1):
				report(n, what+" without a lookup")
			}
		}
		return true
	})
	return bad, nil
}

// TestNoCompiledInGOROOT checks that no tracked Go file needs the GOROOT compiled into its binary
// (gorootUses).
func TestNoCompiledInGOROOT(t *testing.T) {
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
		bad, err := gorootUses(p, src)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, b := range bad {
			t.Errorf("%s needs the compiled-in GOROOT, which is empty under -trimpath: run the go of PATH, or type-check with internal/testing/typecheck", b)
		}
	}
	if checked < 500 {
		t.Fatalf("checked %d files, fewer than the tree holds", checked)
	}
}

// TestNoCompiledInGOROOTNegative is the negative control of TestNoCompiledInGOROOT: each form of each
// use is found, and the calls that need no GOROOT are not.
func TestNoCompiledInGOROOTNegative(t *testing.T) {
	const imports = "package p\nimport (\n\"go/build\"\n\"go/importer\"\n\"runtime\"\n)\n"
	for _, c := range []struct {
		name, src string
		want      int
	}{
		{"p.go", "package p\nimport \"runtime\"\nvar a = runtime.GOROOT()\nvar b = runtime.GOROOT", 2},
		{"p.go", "package p\nimport rt \"runtime\"\nvar a = rt.GOROOT()", 1},
		{"p.go", "package p\nimport . \"runtime\"\nvar a = GOROOT()", 1},
		{"p.go", imports + "var a, _ = build.Default.ImportDir(\".\", 0)", 1},
		{"p.go", imports + "var a = build.Default.GOROOT", 1},
		{"p.go", imports + "var a, _ = build.Import(\"fmt\", \"\", 0)", 1},
		{"p.go", imports + "var a = importer.Default()", 1},
		{"p.go", imports + "var a = importer.ForCompiler(nil, \"source\", nil)", 1},
		{"p.go", imports + "var a = importer.ForCompiler(nil, \"gc\", nil)", 1},
		{"p.go", imports + "var a = importer.For(\"gc\", nil)", 1},
		{"p.go", "package p\nimport imp \"go/importer\"\nvar a = imp.Default()", 1},
		{"p.go", imports + "var a = importer.ForCompiler(nil, \"gc\", lookup)\nvar b, _ = build.ImportDir(\".\", 0)\nvar c = runtime.NumCPU()", 0},
		{"p.go", "package p\nvar a = runtime.GOROOT()\nvar b = build.Default", 0},
		{gorootHelper + "p.go", imports + "var a = build.Default", 0},
	} {
		bad, err := gorootUses(c.name, []byte(c.src))
		if err != nil {
			t.Fatal(err)
		}
		if len(bad) != c.want {
			t.Errorf("%q: found %v, want %d uses", c.src, bad, c.want)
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
		return append(slices.DeleteFunc(repoEnv(), func(kv string) bool { return strings.HasPrefix(kv, "GOFLAGS=") }), "GOFLAGS="+goflags, "GOENV=off")
	}
	if got := mustRun(t, ".", env(""), "bash", abs, "declared", moduleRoot); got != "-trimpath\n" {
		t.Errorf("this tree declares %q, want -trimpath", got)
	}
	two := flagTree(t, "# why\n-trimpath -buildvcs=false # more\n")
	foreign := flagTree(t, "-trimpath\n")
	write(t, filepath.Join(foreign, "go.mod"), "module example.com/other\n", 0o644)
	for _, c := range []struct{ mode, goflags, dir, want string }{
		{"declared", "", two, "-trimpath -buildvcs=false\n"},
		{"declared", "", flagTree(t, "-"), ""},
		{"declared", "", t.TempDir(), ""},
		{"declared", "", foreign, ""},
		{"merge", "-mod=mod", foreign, "-mod=mod\n"},
		{"merge", "-mod=mod -trimpath", two, "-mod=mod -trimpath -buildvcs=false\n"},
		{"merge", "-mod=mod", flagTree(t, "-"), "-mod=mod\n"},
		{"merge", "-trimpath=false", two, "-trimpath=false -buildvcs=false\n"},
		{"merge", "--buildvcs=true", two, "--buildvcs=true -trimpath\n"},
	} {
		if got := mustRun(t, ".", env(c.goflags), "bash", abs, c.mode, c.dir); got != c.want {
			t.Errorf("%s of GOFLAGS %q in %s: %q, want %q", c.mode, c.goflags, c.dir, got, c.want)
		}
	}
	// Flags set with go env -w, which the printed GOFLAGS would hide, stay in it.
	goenv := filepath.Join(t.TempDir(), "goenv")
	write(t, goenv, "GOFLAGS=-mod=vendor\n", 0o644)
	if got := mustRun(t, ".", append(env(""), "GOENV="+goenv), "bash", abs, "merge", two); got != "-mod=vendor -trimpath -buildvcs=false\n" {
		t.Errorf("merge with GOFLAGS set by go env -w: %q", got)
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
		out := mustRun(t, dir, append(base, cpuCountPin, "SXIR_MEM_DIR="+t.TempDir(), "SXIR_MEM_BUILD_DIR="+memDir(t)), "bash", script, "env")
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

// TestBenchlockRecordsBuildFlags checks that the record of a job holds the build flags of the tree it
// runs in, and that benchlock-flags.log holds those of a timed job and none of a shared one.
func TestBenchlockRecordsBuildFlags(t *testing.T) {
	needTools(t)
	lane := flagTree(t, "-trimpath\n")
	script := scriptPath(t, "benchlock.sh")
	for _, class := range []string{"exclusive", "shared"} {
		state := t.TempDir()
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS="+class)
		out, err := runIn(t, lane, env, "bash", script, "ab", "sh", "-c", `cat "$1"/runs/ab.*`, "sh", state)
		if err != nil {
			t.Fatalf("a %s job: %v\n%s", class, err, out)
		}
		if !strings.Contains(out, "state=running ") || !strings.Contains(out, " goflags=-trimpath ") {
			t.Errorf("the record of a %s job: %q, want the job's flags", class, out)
		}
		b, err := os.ReadFile(filepath.Join(state, "benchlock-flags.log"))
		switch {
		case class == "shared" && !errors.Is(err, os.ErrNotExist):
			t.Errorf("a shared job wrote benchlock-flags.log: %v %q", err, b)
		case class == "exclusive" && (err != nil || !strings.Contains(string(b), "goflags=-trimpath ")):
			t.Errorf("benchlock-flags.log: %v %q, want the job's flags", err, b)
		}
	}
}

// TestBenchlockRecordsRunBeforeStart checks that the record of a job says running, with the process group of its
// command, before the command starts, whatever the wrapper still does then: a command that reads its record at once
// must not find the job queued. It also checks that a command that cannot start leaves no record, and that a command
// whose record cannot be written does not start.
func TestBenchlockRecordsRunBeforeStart(t *testing.T) {
	needTools(t)
	script := scriptPath(t, "benchlock.sh")
	// job runs the command as a shared job with the stub of a tool of the wrapper first in PATH, and returns its
	// output and the records left.
	job := func(tool, stub string, cmd ...string) (string, []string, error) {
		t.Helper()
		state, bin := t.TempDir(), t.TempDir()
		write(t, filepath.Join(bin, tool), stub, 0o755)
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared", "STATE="+state)
		for i, kv := range env {
			if p, ok := strings.CutPrefix(kv, "PATH="); ok {
				env[i] = "PATH=" + bin + string(os.PathListSeparator) + p
			}
		}
		out, err := runIn(t, ".", env, "bash", append([]string{script, "ab"}, cmd...)...)
		left, rerr := os.ReadDir(filepath.Join(state, "runs"))
		if rerr != nil {
			t.Fatal(rerr)
		}
		var names []string
		for _, e := range left {
			names = append(names, e.Name())
		}
		return out, names, err
	}
	// A slow date holds the wrapper up wherever it takes the time for a record.
	const slowDate = "#!/bin/sh\nsleep 0.5\nexec /bin/date \"$@\"\n"
	out, left, err := job("date", slowDate, "sh", "-c", `echo "$$"; cat "$STATE"/runs/ab.*`)
	if err != nil {
		t.Fatalf("a job: %v\n%s", err, out)
	}
	// The wrapper's own lines (stderr) may stand around the command's two.
	m := regexp.MustCompile(`(?m)^(\d+)\n(state=.*)$`).FindStringSubmatch(out)
	if m == nil || !strings.HasPrefix(m[2], "state=running ") || !strings.Contains(m[2], " pgid="+m[1]+" ") {
		t.Errorf("the command's process ID and the record it reads at its start: %q, want state=running with that pgid", out)
	}
	if len(left) != 0 {
		t.Errorf("records left after the job: %q", left)
	}

	var exit *exec.ExitError
	out, left, err = job("date", "#!/bin/sh\nexec /bin/date \"$@\"\n", filepath.Join(t.TempDir(), "missing"))
	if !errors.As(err, &exit) || exit.ExitCode() != 127 || len(left) != 0 {
		t.Errorf("a command that does not exist: %v, records %q, want status 127 and no record\n%s", err, left, out)
	}

	const failingMv = "#!/bin/sh\nfor a; do case $a in */runs/*) exit 1 ;; esac; done\nexec /bin/mv \"$@\"\n"
	out, left, err = job("mv", failingMv, "echo", "the command ran")
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || strings.Contains(out, "the command ran\n") ||
		!strings.Contains(out, "the command was not started") || len(left) != 0 {
		t.Errorf("a job whose record cannot be written: %v, records %q, want status 1 and no start\n%s", err, left, out)
	}
}

// hackGoCommand matches a line of a script that runs a go command which builds or lists packages.
var hackGoCommand = regexp.MustCompile(`(^|[;&|(]|\bexec|\bif|\bGOWORK=\S+|\bGOFLAGS="[^"]*")\s*go (build|vet|test|run|list|generate|install)\b`)

// TestScriptsTakeBuildFlags checks that every script of hack/, bench/ and site/ that runs go commands takes the
// tree's build flags itself, so that a direct run builds as the gate does, and that such a run passes them on.
func TestScriptsTakeBuildFlags(t *testing.T) {
	needTools(t)
	var scripts []string
	for _, glob := range []string{"hack/*.sh", "bench/*.sh", "site/*.sh"} { // hack/affected-tests.sh reads these literals
		in, err := filepath.Glob(filepath.Join(moduleRoot, glob))
		if err != nil {
			t.Fatal(err)
		}
		if len(in) == 0 {
			t.Fatalf("%s matches no script", glob)
		}
		scripts = append(scripts, in...)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(moduleRoot, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// gate.sh takes them for its steps itself, and memguard.sh names -trimpath on the one build it runs.
	own := map[string]bool{"hack/gate.sh": true, "hack/memguard.sh": true}
	found := 0
	for _, p := range scripts {
		name := filepath.Base(filepath.Dir(p)) + "/" + filepath.Base(p)
		text := read(name)
		runs := false
		for line := range strings.SplitSeq(text, "\n") {
			runs = runs || !strings.HasPrefix(strings.TrimSpace(line), "#") && hackGoCommand.MatchString(line)
		}
		if !runs || own[name] {
			continue
		}
		found++
		if strings.Contains(text, "alpha-parsers-common.sh") {
			text = read("hack/alpha-parsers-common.sh")
		}
		if !strings.Contains(text, `/build-flags.sh" merge "`) || !strings.Contains(text, "export GOFLAGS\n") {
			t.Errorf("%s runs go without taking the build flags of the tree (hack/build-flags.sh)", name)
		}
	}
	if found < 7 {
		t.Errorf("found %d scripts that run go: the pattern no longer sees them", found)
	}

	w := flagTree(t, "-trimpath\n")
	copyHackFile(t, w, "fix-imports.sh")
	copyHackFile(t, w, "build-flags.sh")
	bin := t.TempDir()
	write(t, filepath.Join(bin, "go"), "#!/bin/sh\n[ \"$1\" = env ] || echo \"flags: $GOFLAGS\"\n", 0o755)
	env := slices.DeleteFunc(repoEnv(), func(kv string) bool { return strings.HasPrefix(kv, "GOFLAGS=") })
	for i, kv := range env {
		if p, ok := strings.CutPrefix(kv, "PATH="); ok {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + p
		}
	}
	// Run from hack/, where the script's own directory is ".".
	if got := mustRun(t, filepath.Join(w, "hack"), env, "bash", "fix-imports.sh"); got != "flags: -trimpath\n" {
		t.Errorf("fix-imports.sh runs go with %q, want the tree's flags", got)
	}
}

// TestModuleGoFlagsAreTheDeclared checks that the go commands that tests run on the packages of this module
// use the flags that hack/build-flags.sh reads from hack/goflags, and that the flags given come after them.
func TestModuleGoFlagsAreTheDeclared(t *testing.T) {
	needTools(t)
	declared := strings.TrimSpace(mustRun(t, moduleRoot, repoEnv(), "bash", filepath.Join("hack", "build-flags.sh"), "declared"))
	if declared == "" {
		t.Fatal("the tree declares no build flags")
	}
	if got, want := childexec.ModuleGoFlags(), "GOFLAGS="+declared; got != want {
		t.Errorf("ModuleGoFlags() is %q, want %q", got, want)
	}
	if got, want := childexec.ModuleGoFlags("-tags=a", "-race"), "GOFLAGS="+declared+" -tags=a -race"; got != want {
		t.Errorf("ModuleGoFlags with flags is %q, want %q", got, want)
	}
}

// clearedGoFlags matches the environment of a command that clears GOFLAGS.
var clearedGoFlags = regexp.MustCompile(`append\(os\.Environ\(\)[^\n]*, "GOFLAGS="[,)]`)

// TestNoTestClearsBuildFlags checks that no Go file runs a command with GOFLAGS cleared: a go command that builds
// the packages of this module without the flags of the tree keeps copies of them in the build cache for each
// worktree. childexec.ModuleGoFlags gives the flags. The test of mutanttest builds a scratch module, which declares
// none.
func TestNoTestClearsBuildFlags(t *testing.T) {
	for text, want := range map[string]bool{
		`append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS=")`:                        true,
		`append(os.Environ(), "GOFLAGS=", "GOWORK=off")`:                               true,
		`append(os.Environ(), "GOFLAGS="+flags)`:                                       false,
		`append(os.Environ(), childexec.ModuleGoFlags())`:                              false,
		`slices.DeleteFunc(env, func(kv string) bool { return hasPrefix("GOFLAGS=")})`: false,
	} {
		if clearedGoFlags.MatchString(text) != want {
			t.Errorf("control: the pattern matches %s: %v, want %v", text, !want, want)
		}
	}
	out, err := childexec.Command("git", "-C", moduleRoot, "grep", "-lF", `"GOFLAGS="`, "--", "*.go").Output()
	if err != nil {
		t.Fatalf("git grep: %v", err)
	}
	for _, name := range strings.Fields(string(out)) {
		if name == "internal/testing/mutanttest/schemata_test.go" || name == "internal/testing/archtest/goflags_test.go" {
			continue
		}
		src, err := os.ReadFile(filepath.Join(moduleRoot, name))
		if err != nil {
			t.Fatal(err)
		}
		if m := clearedGoFlags.Find(src); m != nil {
			t.Errorf("%s clears the build flags of the tree: %s", name, m)
		}
	}
}
