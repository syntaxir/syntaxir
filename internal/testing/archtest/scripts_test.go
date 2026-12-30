package archtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// The tests below run the repository scripts (hack/check-commits.sh, .agents/scripts) against a
// temporary repository and a temporary bare remote. They never touch this repository or the
// real queue.

// gitIsolated keeps git in the scratch repositories from reading the global and system
// configuration. Resetting HOME is not enough: git also reads $XDG_CONFIG_HOME/git/config, and a
// setting there such as core.fsmonitor starts a daemon that a git fetch in a scratch repository
// can wait on forever.
var gitIsolated = []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}

// gitRepoVars point git at a repository, index or configuration from outside the scratch repository. An
// inherited one would make the scratch repositories act on the caller's repository, so they are dropped.
var gitRepoVars = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_CONFIG_PARAMETERS"}

// inheritedEnv returns the environment of the test without the variables of gitRepoVars and without the
// gate's configuration (GATE_*): a test that runs under a gate inherits the gate's GATE_STEP_WRAP, which would
// run the steps of the scratch gates through the real queue scripts.
func inheritedEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !slices.ContainsFunc(gitRepoVars, func(k string) bool { return strings.HasPrefix(kv, k+"=") }) && !strings.HasPrefix(kv, "GATE_") {
			env = append(env, kv)
		}
	}
	return env
}

// noCacheTrim keeps the queue scripts under test from trimming the build cache of the machine, whose running
// jobs their state does not name (cache-trim.py).
const noCacheTrim = "SXIR_CACHE_CAP_GB=0"

// noDiskFloor lets the jobs of a test start whatever the free disk space of the machine is (hack/memguard-lib.sh
// mg_res_disk).
const noDiskFloor = "SXIR_DISK_FLOOR_GB=0"

// repoEnv returns the environment of the git and go commands that the tests run on this repository:
// the inherited one without gitRepoVars, with git reading no global or system configuration
// (gitIsolated), as in the scratch repositories.
func repoEnv() []string {
	return append(append(inheritedEnv(), gitIsolated...), noCacheTrim, noDiskFloor)
}

// scriptEnv returns the environment of the queue scripts under test, with their state in state. It drops
// SXIR_IN_TESTSLOT, which the tests inherit when they run in a test slot job: the scripts under test run
// against their own state, not inside the caller's job. It drops the settings of the queue (SXIR_QUEUE_*) and the memory guard's settings and
// GOFLAGS, which carry the caller's guard when the tests run under one: the scripts under test wire their own.
// It drops the settings of benchlock.sh and the variables that it exports to its job, too: run-gate.sh
// starts a gate under BENCHLOCK_CLASS=shared, and a test that starts benchlock.sh without a class would
// get that class and not the default, exclusive, so it would take no exclusive lock, see no SXIR_BENCHLOCK
// and run no power guard. It drops SXIR_TRAIN, which a train's gate passes to its tests: a test of the train
// levels names its own train. The settings the tests need they set after this.
// Their jobs are light (SXIR_MEM_CLASS=light), so that the tests of the run classes see those classes alone;
// the tests of the memory reservations set heavy. memguard is built into one directory for every test. The test
// fails when a process it started outlives it (reapProcesses). A dispatcher that releases every job at once serves the
// queue of the state (dispatch); a test that decides the releases itself takes queueEnv.
func scriptEnv(t *testing.T, state string) []string {
	t.Helper()
	env := queueEnv(t, state)
	dispatch(t, filepath.Join(state, "mem"))
	return env
}

// queueEnv is scriptEnv without a dispatcher: a job of the queue waits until the test releases it.
func queueEnv(t *testing.T, state string) []string {
	t.Helper()
	reapProcesses(t)
	env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_IN_TESTSLOT=") || strings.HasPrefix(kv, "SXIR_QUEUE_") ||
			strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMEMLIMIT=") || strings.HasPrefix(kv, "GOMAXPROCS=") ||
			strings.HasPrefix(kv, "BENCHLOCK_") || strings.HasPrefix(kv, "SXIR_BENCHLOCK=") || strings.HasPrefix(kv, "SXIR_POWER_") ||
			strings.HasPrefix(kv, "SXIR_LIGHT_") || strings.HasPrefix(kv, "SXIR_TIME_") ||
			strings.HasPrefix(kv, "SXIR_TRAIN=")
	})
	env = append(env,
		"SXIR_AGENT_STATE="+state, "SXIR_QUEUE_POLL=0.1", noCacheTrim, noDiskFloor,
		"SXIR_MEM_CLASS=light", "SXIR_MEM_BUILD_DIR="+memDir(t),
		// The memory reserve of the light jobs is off, so that a heavy job without history reserves the whole
		// budget as the tests of the queue expect; the tests of the light jobs set it.
		"SXIR_MEM_LIGHT_RESERVE_GB=0",
		// A fixed CPU budget: the share of the job that runs the tests (a queued go test gets a few threads)
		// would leave too few threads for the jobs that a test runs side by side, and its GOMAXPROCS (dropped
		// above) would cap theirs.
		"SXIR_CPU_BUDGET=14",
		// The power guard of benchlock.sh reads a machine on AC power with a full battery, whatever
		// the power of the machine that runs the tests; the tests of the guard replace the probe.
		// SXIR_POWER_CMD counts only with SXIR_POWER_TEST=1 beside it. Timed jobs start without the
		// lead, which the tests of the lead set themselves.
		"SXIR_POWER_TEST=1", "SXIR_POWER_CMD=echo \"Now drawing from 'AC Power' -InternalBattery-0 (id=1) 100%; charged;\"",
		"BENCHLOCK_MIN_CHARGE=50", "BENCHLOCK_POWER_POLL=30", "BENCHLOCK_POWER_LEAD=0", "SXIR_POWER_LOG=", "SXIR_POWER_START=",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	return append(env, gitIsolated...)
}

// dispatch releases every pending job of the queue under the memory directory mem at once, and again after each refusal,
// until the test ends: the dispatcher of the tests that check what a job does and not when it starts.
func dispatch(t *testing.T, mem string) {
	t.Helper()
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				for _, seq := range pendingJobs(mem) {
					releaseJob(mem, seq)
				}
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-done })
}

// pendingJobs returns the numbers of the pending jobs of the queue under mem, in the order of their arrival.
func pendingJobs(mem string) []string {
	files, _ := filepath.Glob(filepath.Join(mem, "queue", "pending", "[0-9]*"))
	for i, f := range files {
		files[i] = filepath.Base(f)
	}
	return files
}

// releaseJob writes the release of a pending job, as release.sh does; a job that left the queue meanwhile keeps none.
func releaseJob(mem, seq string) {
	f := filepath.Join(mem, "queue", "release", seq)
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(mem, "queue", "pending", seq)); err != nil {
		os.Remove(f)
	}
}

// waitPending returns the pending jobs of the queue under mem once there are n of them.
func waitPending(t *testing.T, mem string, n int) []string {
	t.Helper()
	for begin := time.Now(); time.Since(begin) < 20*time.Second; time.Sleep(20 * time.Millisecond) {
		if jobs := pendingJobs(mem); len(jobs) >= n {
			return jobs
		}
	}
	t.Fatalf("the queue has %d pending jobs, want %d", len(pendingJobs(mem)), n)
	return nil
}

// memDir is the memory guard's directory of the scripts under test, shared by the tests of a run so that
// memguard is built once, before any test times a script; TestMain removes it. memBinPath is that build.
var (
	memDirOnce sync.Once
	memDirPath string
	memBinPath string
	memDirErr  error
)

func memDir(t *testing.T) string {
	t.Helper()
	memDirOnce.Do(func() {
		if memDirPath, memDirErr = os.MkdirTemp("", "sxir-archtest-mem-"); memDirErr != nil {
			return
		}
		cmd := exec.Command("bash", filepath.Join(moduleRoot, "hack", "memguard.sh"), "build")
		cmd.Env = append(slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "GOFLAGS=")
		}), "SXIR_MEM_BUILD_DIR="+memDirPath)
		out, err := cmd.Output()
		if err != nil {
			memDirErr = fmt.Errorf("hack/memguard.sh build: %v", err)
			return
		}
		memBinPath = strings.TrimSpace(string(out))
	})
	if memDirErr != nil {
		t.Fatal(memDirErr)
	}
	return memDirPath
}

// memguardStub stands in for hack/memguard.sh in a scratch repository, which holds the scripts but not
// the memguard source: it prints the exports the real script prints, for the memguard of this checkout.
// Its share N marks the CPU budget as split, "<budget>/N", for the tests of its callers.
func memguardStub(t *testing.T) string {
	t.Helper()
	memDir(t)
	return fmt.Sprintf(`#!/bin/sh
if [ "$1" = share ]; then echo "export SXIR_CPU_BUDGET='$SXIR_CPU_BUDGET/$2'"; exit 0; fi
if [ "$1" = plan ]; then echo "res=34359738368 cpumax=12 total=14 budget=34359738368 dir=${SXIR_MEM_DIR:-$SXIR_AGENT_STATE/mem} tlim=7200"; exit 0; fi
d=${SXIR_MEM_DIR:-$SXIR_AGENT_STATE/mem}
mkdir -p "$d" || exit 1
echo "export GOFLAGS='-exec=%[1]s-exec -p=2'"
echo "export SXIR_MEM_DIR='$d'"
echo "export SXIR_MEM_BUDGET_GB='32'"
echo "export SXIR_MEM_PROCS='2'"
echo "export SXIR_MEM_SOFT='1'"
echo "export SXIR_MEM_BIN='%[1]s'"
echo "export SXIR_CPU_BUDGET='14'"
`, memBinPath)
}

// copyMemguardLib puts hack/memguard-lib.sh, which the scripts source, and hack/build-flags.sh, which
// they run, into the scratch repository w, beside the stub of hack/memguard.sh.
func copyMemguardLib(t *testing.T, w string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "memguard-lib.sh"), string(b), 0o644)
	write(t, filepath.Join(w, "hack", "memguard.sh"), memguardStub(t), 0o755)
	flags, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "build-flags.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "build-flags.sh"), string(flags), 0o755)
}

// cpuCountPin is the number of CPUs of the machine that the tests of the queue model (the CPU budget of 14
// that they set is the default there). The scripts read it from SXIR_CPU_COUNT before the system, so the tests
// size the same machine on a host with fewer CPUs, such as a CI runner.
const cpuCountPin = "SXIR_CPU_COUNT=18"

// isCPUSetting reports whether kv is a CPU setting that a test drops from the environment it inherits. The pin
// of the modelled machine is not one.
func isCPUSetting(kv string) bool {
	return strings.HasPrefix(kv, "SXIR_CPU") && !strings.HasPrefix(kv, "SXIR_CPU_COUNT=")
}

// hostPath is PATH as the tests inherited it, on which getconf counts the CPUs of the host.
var hostPath = os.Getenv("PATH")

// hideHostCPUCount puts a getconf first on PATH that fails to count the CPUs, so that a script under test
// which lost cpuCountPin fails on every host instead of only on one that has not 18 CPUs. It returns the
// directory of that getconf.
func hideHostCPUCount() (string, error) {
	real, err := exec.LookPath("getconf")
	if err != nil {
		return "", nil // No getconf, so there is no count to hide.
	}
	dir, err := os.MkdirTemp("", "sxir-archtest-getconf-")
	if err != nil {
		return "", err
	}
	script := "#!/bin/sh\n[ \"$1\" != _NPROCESSORS_ONLN ] || exit 1\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "getconf"), []byte(script), 0o755); err != nil {
		return dir, err
	}
	return dir, os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestMain(m *testing.M) {
	name, value, _ := strings.Cut(cpuCountPin, "=")
	if err := os.Setenv(name, value); err != nil {
		panic(err)
	}
	getconfDir, err := hideHostCPUCount()
	if err != nil {
		panic(err)
	}
	code := m.Run()
	if memDirPath != "" {
		os.RemoveAll(memDirPath)
	}
	if getconfDir != "" {
		os.RemoveAll(getconfDir)
	}
	os.Exit(code)
}

func runIn(t *testing.T, dir string, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := childexec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func mustRun(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	out, err := runIn(t, dir, env, name, args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

// isExit reports whether err is the exit of a command with the status code.
func isExit(err error, code int) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == code
}

func needTools(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"git", "bash", "perl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func TestCheckCommitsClosingTrailers(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := scriptEnv(t, t.TempDir())
	mustRun(t, dir, env, "git", "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "a"), "a", 0o644)
	mustRun(t, dir, env, "git", "add", "a")
	mustRun(t, dir, env, "git", "commit", "-q", "-m", "Seed", "-m", "Initial.")
	mustRun(t, dir, env, "git", "checkout", "-q", "-b", "feat/x")
	script := filepath.Join(root, "hack", "check-commits.sh")
	for _, c := range []struct {
		subject, body string
		bad           bool
	}{
		{"Stabilize the flaky tests", "Fix 3 flaky tests in the engine.", false},
		{"Fix 3 flaky tests", "They failed under load.", false},
		{"Rework the prefix handling", "This resolves nothing about issue numbering.", false},
		{"Rework the cache", "Closes #12", true},
		{"Rework the cache", "Closes syntaxir/syntaxir#1", true},
		{"Rework the cache", "fixes: #7", true},
		{"Rework the cache", "Resolved owner/repo#3", true},
	} {
		mustRun(t, dir, env, "git", "commit", "-q", "--allow-empty", "-m", c.subject, "-m", c.body)
		out, err := runIn(t, dir, env, "bash", script, "HEAD~1", "HEAD")
		if (err != nil) != c.bad {
			t.Errorf("subject %q body %q: bad=%v, got err=%v\n%s", c.subject, c.body, c.bad, err, out)
		}
	}
}

// The attribution check matches footers, not prose: a body may say that a parser was generated
// with an option.
func TestCheckCommitsAttribution(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	env := scriptEnv(t, t.TempDir())
	mustRun(t, dir, env, "git", "init", "-q", "-b", "main")
	write(t, filepath.Join(dir, "a"), "a", 0o644)
	mustRun(t, dir, env, "git", "add", "a")
	mustRun(t, dir, env, "git", "commit", "-q", "-m", "Seed", "-m", "Initial.")
	mustRun(t, dir, env, "git", "checkout", "-q", "-b", "feat/x")
	script := filepath.Join(root, "hack", "check-commits.sh")
	for _, c := range []struct {
		name, body string
		bad        bool
	}{
		{"prose", "A parser generated with -lib embed carries the library.", false},
		{"prose, capitalized, at the start of a line", "Generated with the option, a parser\nkeeps the library.", false},
		{"footer", "Rework the cache.\n\n\U0001F916 Generated with [Claude Code](https://claude.com/claude-code)", true},
		{"footer without the robot", "Rework the cache.\n\nGenerated with [Claude Code](https://claude.com/claude-code)", true},
		{"footer by", "Rework the cache.\n\nGenerated by [a tool](https://example.com)", true},
		{"co-author", "Rework the cache.\n\nCo-Authored-By: Claude <noreply@anthropic.com>", true},
	} {
		mustRun(t, dir, env, "git", "commit", "-q", "--allow-empty", "-m", "Rework the cache", "-m", c.body)
		out, err := runIn(t, dir, env, "bash", script, "HEAD~1", "HEAD")
		if (err != nil) != c.bad {
			t.Errorf("%s: bad=%v, got err=%v\n%s", c.name, c.bad, err, out)
		}
	}
}

// A golden of a protocol surface may change only with its version, compared with the merge base of the
// head and origin/main: the version that main reaches later does not matter, and one that only the
// parent of a stacked branch introduced is not served yet. The directory that the script runs in does
// not matter.
func TestCheckCommitsProtocolGoldens(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(root, "hack", "check-commits.sh")
	for _, golden := range []string{"pkg/runtime/libgo/testdata/protocol.golden", "pkg/runtime/value/impl/testdata/representation.golden"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(golden))); err != nil {
			t.Fatalf("the script checks a golden that does not exist: %v", err)
		}
		dir := t.TempDir()
		env := scriptEnv(t, t.TempDir())
		file := filepath.Join(dir, filepath.FromSlash(golden))
		commit := func(content string) {
			t.Helper()
			write(t, file, content, 0o644)
			mustRun(t, dir, env, "git", "add", golden)
			mustRun(t, dir, env, "git", "commit", "-q", "--allow-empty", "-m", "Record the surface", "-m", "It changed.")
		}
		mustRun(t, dir, env, "git", "init", "-q", "-b", "main")
		commit("protocol 3\nfunc A()\n")
		mustRun(t, dir, env, "git", "branch", "fork")
		commit("protocol 4\nfunc B()\n")
		for _, c := range []struct {
			name, content string
			bad           bool
		}{
			{"unchanged", "protocol 3\nfunc A()\n", false},
			{"another surface under the same version", "protocol 3\nfunc C()\n", true},
			{"another surface under the next version", "protocol 4\nfunc C()\n", false},
		} {
			mustRun(t, dir, env, "git", "checkout", "-q", "-B", "feat/x", "fork")
			commit(c.content)
			for _, from := range []string{dir, filepath.Join(dir, "pkg")} {
				out, err := runIn(t, from, env, "bash", script, "main", "HEAD")
				if (err != nil) != c.bad || c.bad && !strings.Contains(out, golden+" changes under protocol 3") {
					t.Errorf("%s, %s, run in %s: bad=%v, got err=%v\n%s", golden, c.name, from, c.bad, err, out)
				}
			}
		}
		mustRun(t, dir, env, "git", "update-ref", "refs/remotes/origin/main", "fork")
		mustRun(t, dir, env, "git", "branch", "parent")
		commit("protocol 4\nfunc D()\n")
		if out, err := runIn(t, dir, env, "bash", script, "parent", "HEAD"); err != nil {
			t.Errorf("%s: a version that only the parent branch introduced is refused: %v\n%s", golden, err, out)
		}
		commit("protocol 3\nfunc D()\n")
		if out, err := runIn(t, dir, env, "bash", script, "parent", "HEAD"); err == nil || !strings.Contains(out, "changes under protocol 3") {
			t.Errorf("%s: another surface under the version of origin/main passes on a stacked branch: %v\n%s", golden, err, out)
		}
	}
}

// stubGate stands in for hack/gate.sh: it records the levels, and GATE_MODE=kill makes it die
// after one passing step, as a gate killed by benchstop or a reboot does; GATE_MODE=memory makes it exit
// 76 there, as a gate that memory stopped does.
const stubGate = `#!/usr/bin/env bash
[ -z "${SEEN_TRAIN:-}" ] || echo "${SXIR_TRAIN:-}" > "$SEEN_TRAIN"
lv=
while [ $# -gt 0 ]; do case $1 in --summary) sum=$2; shift 2;; --base) shift 2;; *) lv="$lv $1"; shift;; esac; done
printf 'vet\texit 0\t0s\n' > "$sum"
[ "${GATE_MODE:-}" = kill ] && kill -9 $$
[ "${GATE_MODE:-}" = memory ] && exit 76
printf 'test\texit 0\t1s\n' >> "$sum"
echo "levels:$lv"
`

// affectedByPath stands in for hack/affected-tests.sh BASE HEAD in a scratch repository: one package whenever a
// path outside the documentation changed.
const affectedByPath = `#!/bin/sh
git diff --no-renames --name-only "$1" "$2" | grep -qvE '^(docs/|spec/|site/|README\.md$)' && echo p
exit 0
`

func TestTrainLandRequiresACompletedGate(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	env := scriptEnv(t, state)
	remote := filepath.Join(tmp, "o.git")
	mustRun(t, tmp, env, "git", "init", "-q", "--bare", "-b", "main", remote)
	w := filepath.Join(tmp, "w")
	mustRun(t, tmp, env, "git", "clone", "-q", remote, w)
	for _, name := range []string{"lib.sh", "benchlock.sh", "testslot.sh", "run-gate.sh", "train.sh", "land-cleanup.sh"} {
		b, err := os.ReadFile(filepath.Join(root, ".agents", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(w, ".agents", "scripts", name), string(b), 0o755)
	}
	b, err := os.ReadFile(filepath.Join(root, "hack", "check-commits.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "check-commits.sh"), string(b), 0o755)
	write(t, filepath.Join(w, "hack", "gate.sh"), stubGate, 0o755)
	copyHackFile(t, w, "gate-levels.sh")
	copyHackFile(t, w, "gate-paths.sh")
	// The affected packages, for the classifier of the train worktree: one package whenever a path outside the
	// documentation changed.
	affected := filepath.Join(tmp, "affected.sh")
	write(t, affected, affectedByPath, 0o755)
	env = append(env, "GATE_AFFECTED_CMD="+affected)
	// A gh that fails: a step that reaches GitHub without a stub of its own fails instead of dispatching a real run.
	nogh := filepath.Join(tmp, "nogh")
	write(t, nogh, "#!/bin/sh\necho \"nogh: $*\" >&2\nexit 3\n", 0o755)
	env = append(env, "SXIR_GH="+nogh)
	copyMemguardLib(t, w)
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed", "-m", "Initial.")
	mustRun(t, w, env, "git", "push", "-q", "origin", "main")

	branch := func(name, file string) {
		mustRun(t, w, env, "git", "checkout", "-q", "-b", name, "main")
		write(t, filepath.Join(w, file), name, 0o644)
		mustRun(t, w, env, "git", "add", file)
		mustRun(t, w, env, "git", "commit", "-q", "-m", "Add "+file, "-m", "The test needs it.")
	}
	branch("feat/code", "internal/runtime/engine/x.go")
	branch("feat/doc", "docs/a.md")
	branch("feat/lsp", "internal/lsp/x.go")
	train := filepath.Join(w, ".agents", "scripts", "train.sh")
	step := func(wantOK bool, genv []string, args ...string) string {
		t.Helper()
		out, err := runIn(t, w, append(env, genv...), "bash", append([]string{train}, args...)...)
		if (err == nil) != wantOK {
			t.Fatalf("train.sh %v: err=%v, want ok=%v\n%s", args, err, wantOK, out)
		}
		return out
	}

	step(true, nil, "stack", "c1", "feat/code")
	// A gate that was killed after a passing step leaves a partial all-pass summary: no landing.
	step(false, []string{"GATE_MODE=kill"}, "gate", "c1", "--no-actions")
	// The gate's exit status reaches the caller: 76, a gate that memory stopped, is not a failure of the stack.
	if _, err := runIn(t, w, append(env, "GATE_MODE=memory"), "bash", train, "gate", "c1", "--no-actions"); !isExit(err, 76) {
		t.Errorf("train.sh gate after a gate that exited 76: %v, want exit status 76", err)
	}
	if out := step(false, nil, "land", "c1"); !strings.Contains(out, "no completed gate") {
		t.Errorf("land after a killed gate: %s", out)
	}
	// A docs gate on a stack with code is not enough.
	step(true, nil, "gate", "c1", "docs")
	if out := step(false, nil, "land", "c1"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land after a docs gate on code: %s", out)
	}
	// An engine path needs engine, which a code gate does not cover; the default levels, which
	// hack/gate.sh auto chooses, run code in place of engine and say that the Actions run covers the rest (with
	// --no-actions, the run is left to train.sh actions).
	seen := filepath.Join(tmp, "seen-train")
	step(true, []string{"SEEN_TRAIN=" + seen}, "gate", "c1", "code")
	if b, err := os.ReadFile(seen); err != nil || strings.TrimSpace(string(b)) != "c1" {
		t.Errorf("the gate of the train c1 saw SXIR_TRAIN %q (%v), want c1", b, err)
	}
	if out := step(false, nil, "land", "c1"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land after a code gate on engine paths: %s", out)
	}
	if out := step(true, nil, "gate", "c1", "--no-actions"); !strings.Contains(out, "with code\n") || !strings.Contains(out, "train.sh actions c1") {
		t.Errorf("default levels of an engine stack: %s", out)
	}
	if out := step(false, nil, "land", "c1"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land after the default gate of an engine stack: %s", out)
	}
	step(true, nil, "gate", "c1", "engine")
	if out := step(false, nil, "land", "c1"); !strings.Contains(out, "needs a passed Actions run") {
		t.Errorf("land of an engine stack without an Actions run: %s", out)
	}
	ran := func(name, suite string) {
		t.Helper()
		tip := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-"+name), "rev-parse", "HEAD"))
		write(t, filepath.Join(state, "gates", "train-"+name+".actions"), "tip="+tip+" suite="+suite+" run=x\n", 0o644)
	}
	ran("c1", "full")
	step(true, nil, "land", "c1")
	if got := mustRun(t, w, env, "git", "--git-dir", remote, "log", "--format=%s", "main"); !strings.Contains(got, "Add internal/runtime/engine/x.go") {
		t.Errorf("main does not hold the landed commit:\n%s", got)
	}

	// A stack of documentation needs only docs.
	step(true, nil, "stack", "d1", "feat/doc")
	if out := step(true, nil, "gate", "d1"); !strings.Contains(out, "gated") || strings.Contains(out, "engine") {
		t.Errorf("default levels of a docs stack: %s", out)
	}
	step(true, nil, "land", "d1")

	// A file moved out of an engine path still counts as a change of that path.
	mustRun(t, w, env, "git", "fetch", "-q", "origin")
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "feat/mv", "origin/main")
	mustRun(t, w, env, "git", "mv", "internal/runtime/engine/x.go", "docs/moved.md")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Move x out of the engine", "-m", "The test needs it.")
	step(true, nil, "stack", "m1", "feat/mv")
	if out := step(true, nil, "gate", "m1", "--no-actions"); !strings.Contains(out, "with docs code\n") || !strings.Contains(out, "train.sh actions m1") {
		t.Errorf("default levels of a stack that moves a file out of the engine: %s", out)
	}

	// Other code needs code, and an engine gate covers it.
	step(true, nil, "stack", "l1", "feat/lsp")
	if out := step(true, nil, "gate", "l1", "--no-actions"); !strings.Contains(out, "with code\n") || !strings.Contains(out, "train.sh actions l1 full") {
		t.Errorf("default levels of a code stack: %s", out)
	}
	step(true, nil, "gate", "l1", "engine")
	if out := step(false, nil, "land", "l1"); !strings.Contains(out, "needs a passed Actions run") {
		t.Errorf("land of a code stack without an Actions run: %s", out)
	}
	ran("l1", "full")
	step(true, nil, "land", "l1")

	// An engine stack lands with a local code gate and a succeeded Actions run of the engine suite on its tip
	// (train.sh actions): the run is started on the branch train/<name>, which the landing deletes. The stub of gh
	// records what it was asked, lists the runs of GH_RUNS through the --jq filter it is given, as gh does, and
	// answers that run 7 concluded GH_CONCLUSION and any other run success.
	ghlog := filepath.Join(tmp, "gh.log")
	gh := filepath.Join(tmp, "gh")
	runs := filepath.Join(tmp, "runs.json")
	write(t, gh, `#!/bin/sh
echo "$*" >> '`+ghlog+`'
case "$1 $2" in
"workflow run") ;;
"run list")
  q=
  while [ $# -gt 0 ]; do [ "$1" = --jq ] && q=$2; shift; done
  jq -r "$q" '`+runs+`' ;;
"run view") if [ -n "$GH_VIEW_FAIL" ]; then exit 1; elif [ -n "$GH_STATUS" ]; then echo "$GH_STATUS"; elif [ "$3" = 7 ]; then echo "completed $GH_CONCLUSION"; else echo "completed success"; fi ;;
*) exit 2 ;;
esac
`, 0o755)
	mustRun(t, w, env, "git", "fetch", "-q", "origin")
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "feat/code2", "origin/main")
	write(t, filepath.Join(w, "internal/runtime/engine/y.go"), goSource("y"), 0o644)
	mustRun(t, w, env, "git", "add", "internal/runtime/engine/y.go")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Add y", "-m", "The test needs it.")
	step(true, nil, "stack", "c2", "feat/code2")
	tip := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-c2"), "rev-parse", "HEAD"))
	step(true, nil, "gate", "c2", "code")
	// Two dispatched runs of the tip: the engine suite's (7), and a newer one of the long suite (8), which the
	// engine suite must not take for its own. They are dated an hour ahead, so every dispatch of the steps below
	// finds them however long the steps take (a run counts only when created after its dispatch, less a minute).
	now := time.Now().UTC()
	write(t, runs, fmt.Sprintf(`[
{"databaseId": 8, "headSha": %q, "createdAt": %q, "displayTitle": "CI long on train/c2", "url": "https://example.invalid/runs/8"},
{"databaseId": 7, "headSha": %q, "createdAt": %q, "displayTitle": "CI engine on train/c2", "url": "https://example.invalid/runs/7"}
]`, tip, now.Add(time.Hour).Format(time.RFC3339), tip, now.Add(time.Hour-time.Second).Format(time.RFC3339)), 0o644)
	// alpha-parsers' origin: an engine run tests the head of its default branch, main.
	alphaRemote := filepath.Join(tmp, "alpha.git")
	mustRun(t, tmp, env, "git", "init", "-q", "--bare", "-b", "main", alphaRemote)
	aw := filepath.Join(tmp, "alpha")
	mustRun(t, tmp, env, "git", "clone", "-q", alphaRemote, aw)
	commitAlpha := func(msg string) string {
		mustRun(t, aw, env, "git", "commit", "-q", "--allow-empty", "-m", msg)
		return strings.TrimSpace(mustRun(t, aw, env, "git", "rev-parse", "HEAD"))
	}
	mustRun(t, aw, env, "git", "checkout", "-q", "-b", "main")
	alphaMain := commitAlpha("Main")
	mustRun(t, aw, env, "git", "push", "-q", "origin", "main")
	ghEnv := []string{"SXIR_GH=" + gh, "TRAIN_ACTIONS_POLL=0", "SXIR_ALPHA_REMOTE=" + alphaRemote}
	// A run that does not complete within TRAIN_ACTIONS_MAX fails the step.
	if out := step(false, append(ghEnv, "GH_STATUS=in_progress ", "TRAIN_ACTIONS_MAX=0"), "actions", "c2"); !strings.Contains(out, "did not complete within 0 s") {
		t.Errorf("actions with a run that does not complete: %s", out)
	}
	if out := step(false, append(ghEnv, "GH_CONCLUSION=failure"), "actions", "c2"); !strings.Contains(out, "did not succeed: https://example.invalid/runs/7") {
		t.Errorf("actions with a failed run: %s", out)
	}
	if out := step(false, nil, "land", "c2"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land after a failed Actions run: %s", out)
	}
	out := step(true, append(ghEnv, "GH_CONCLUSION=success"), "actions", "c2")
	if !strings.Contains(out, "ACTIONS train-c2 "+tip+" suite=engine success https://example.invalid/runs/7") {
		t.Errorf("actions did not record the run: %s", out)
	}
	if rec, _ := os.ReadFile(ghlog); !strings.Contains(string(rec), "workflow run ci.yml --ref train/c2 -f suite=engine") {
		t.Errorf("gh was not asked to run the engine suite on train/c2:\n%s", rec)
	}
	if got := strings.TrimSpace(mustRun(t, w, env, "git", "--git-dir", remote, "rev-parse", "train/c2")); got != tip {
		t.Errorf("origin's train/c2 is %s, want the tip %s", got, tip)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "landing-train.md")); !strings.Contains(string(b), "ACTIONS train-c2 "+tip+" suite=engine success") {
		t.Errorf("landing-train.md does not record the run:\n%s", b)
	}
	// The run is kept under the head of alpha-parsers' main that it tests, not in the marker.
	runRec := filepath.Join(state, "gates", "train-c2.actions-run")
	if b, _ := os.ReadFile(runRec); !strings.HasPrefix(string(b), tip+" engine "+alphaMain+" 7 ") {
		t.Errorf("the run record of an engine run does not name the head of alpha-parsers' main %s: %s", alphaMain, b)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "gates", "train-c2.actions")); strings.Contains(string(b), "alpha=") {
		t.Errorf("the marker of a run on alpha-parsers' default branch names a commit: %s", b)
	}
	// The same head: the run is taken again. A moved head: the run tested the older parsers, so another starts.
	write(t, ghlog, "", 0o644)
	if out := step(true, append(ghEnv, "GH_CONCLUSION=success"), "actions", "c2"); !strings.Contains(out, "started before") {
		t.Errorf("actions with the same head of alpha-parsers' main did not take its run: %s", out)
	}
	movedMain := commitAlpha("Main moved")
	mustRun(t, aw, env, "git", "push", "-q", "origin", "main")
	if out := step(true, append(ghEnv, "GH_CONCLUSION=success"), "actions", "c2"); strings.Contains(out, "started before") {
		t.Errorf("actions after alpha-parsers' main moved took the run of the older head: %s", out)
	}
	if rec, _ := os.ReadFile(ghlog); strings.Count(string(rec), "workflow run ci.yml --ref train/c2 -f suite=engine\n") != 1 {
		t.Errorf("gh was not asked once, after alpha-parsers' main moved, to run the engine suite on train/c2:\n%s", rec)
	}
	if b, _ := os.ReadFile(runRec); !strings.HasPrefix(string(b), tip+" engine "+movedMain+" 7 ") {
		t.Errorf("the run record after alpha-parsers' main moved does not name its new head %s: %s", movedMain, b)
	}
	// The full suite tests no alpha-parsers, so its record keeps -.
	step(true, append(ghEnv, "GH_CONCLUSION=success"), "actions", "c2", "full")
	if b, _ := os.ReadFile(runRec); !strings.HasPrefix(string(b), tip+" full - 8 ") {
		t.Errorf("the run record of the full suite names alpha-parsers: %s", b)
	}
	// A run whose state cannot be read is not replaced by another, which would cancel it: the start stops.
	write(t, ghlog, "", 0o644)
	if out := step(false, append(ghEnv, "GH_STATUS=", "GH_VIEW_FAIL=1", "TRAIN_ACTIONS_READS=2"), "actions", "c2", "full"); !strings.Contains(out, "cannot read the state of the CI run https://example.invalid/runs/8") {
		t.Errorf("actions with an unreadable earlier run: %s", out)
	}
	if rec, _ := os.ReadFile(ghlog); strings.Contains(string(rec), "workflow run") || strings.Count(string(rec), "run view 8 ") != 2 {
		t.Errorf("actions with an unreadable earlier run did not read it twice and stop:\n%s", rec)
	}
	step(true, append(ghEnv, "GH_CONCLUSION=success"), "actions", "c2")
	if out := step(true, nil, "land", "c2"); strings.Contains(out, "alpha-parsers") {
		t.Errorf("land after a run on the default branch of alpha-parsers names a commit of it: %s", out)
	}
	if out, err := runIn(t, w, env, "git", "--git-dir", remote, "rev-parse", "--verify", "-q", "refs/heads/train/c2"); err == nil {
		t.Errorf("origin's train/c2 stays after the landing: %s", out)
	}

	// The default gate of an engine stack starts the Actions run of its tip before the local code gate and waits for
	// it after the gate passed, so the stack lands with one command; a second gate of the same tip takes the run it
	// started instead of starting another.
	mustRun(t, w, env, "git", "fetch", "-q", "origin")
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "feat/code5", "origin/main")
	write(t, filepath.Join(w, "internal/runtime/engine/w.go"), goSource("w"), 0o644)
	mustRun(t, w, env, "git", "add", "internal/runtime/engine/w.go")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Add w", "-m", "The test needs it.")
	step(true, nil, "stack", "c5", "feat/code5")
	tip5 := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-c5"), "rev-parse", "HEAD"))
	write(t, runs, fmt.Sprintf(`[
{"databaseId": 7, "headSha": %q, "createdAt": %q, "displayTitle": "CI engine on train/c5", "url": "https://example.invalid/runs/7"}
]`, tip5, now.Add(time.Minute).Format(time.RFC3339)), 0o644)
	write(t, ghlog, "", 0o644)
	// A failed local gate leaves the run going and writes no marker.
	if out := step(false, append(ghEnv, "GH_CONCLUSION=success", "GATE_MODE=kill"), "gate", "c5"); !strings.Contains(out, "the CI run https://example.invalid/runs/7 goes on") {
		t.Errorf("a failed gate of an engine stack does not name its CI run: %s", out)
	}
	out = step(true, append(ghEnv, "GH_CONCLUSION=success"), "gate", "c5")
	if !strings.Contains(out, "started before") || !strings.Contains(out, "with code\n") || !strings.Contains(out, "ACTIONS train-c5 "+tip5+" suite=engine success https://example.invalid/runs/7") {
		t.Errorf("the default gate of an engine stack did not take its run and wait for it: %s", out)
	}
	if rec, _ := os.ReadFile(ghlog); strings.Count(string(rec), "workflow run ci.yml --ref train/c5 -f suite=engine\n") != 1 {
		t.Errorf("gh was not asked once to run the engine suite on train/c5:\n%s", rec)
	}
	step(true, nil, "land", "c5")

	// An Actions run on another tip does not count: a code change restacked after the run needs a run of its own.
	mustRun(t, w, env, "git", "fetch", "-q", "origin")
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "feat/code3", "origin/main")
	write(t, filepath.Join(w, "internal/runtime/engine/z.go"), goSource("z"), 0o644)
	mustRun(t, w, env, "git", "add", "internal/runtime/engine/z.go")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Add z", "-m", "The test needs it.")
	step(true, nil, "stack", "c3", "feat/code3")
	step(true, nil, "gate", "c3", "code")
	write(t, filepath.Join(state, "gates", "train-c3.actions"), "tip=0123456789abcdef0123456789abcdef01234567 suite=engine run=x\n", 0o644)
	if out := step(false, nil, "land", "c3"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land with an Actions run on another tip: %s", out)
	}
	tip3 := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-c3"), "rev-parse", "HEAD"))
	// --alpha-ref names the alpha-parsers of the run, by a branch or tag of its origin or the commit at its tip; the
	// run gets the full commit. What origin does not have is refused before anything is pushed or dispatched.
	mustRun(t, aw, env, "git", "checkout", "-q", "-b", "regen/protocol")
	older := commitAlpha("Older")
	pushed := commitAlpha("Regenerate")
	mustRun(t, aw, env, "git", "tag", "-a", "-m", "Tag", "v1", pushed)
	mustRun(t, aw, env, "git", "tag", "twice", older)
	mustRun(t, aw, env, "git", "push", "-q", "origin", "regen/protocol", "v1", "twice", pushed+":refs/heads/twice")
	unpushed := commitAlpha("Not pushed")
	mustRun(t, aw, env, "git", "branch", "regen/local")
	ghEnv = append(ghEnv, "GH_CONCLUSION=success")
	write(t, ghlog, "", 0o644)
	for _, c := range []struct {
		name, want string
		args       []string
	}{
		{"an unpushed commit", "push it first", []string{"--alpha-ref", unpushed}},
		{"an unpushed branch", "push it first", []string{"--alpha-ref", "regen/local"}},
		{"a pattern", "not a ref name", []string{"--alpha-ref", "regen/*"}},
		{"a name of two commits", "more than one commit", []string{"--alpha-ref", "twice"}},
		{"no ref", "--alpha-ref needs", []string{"--alpha-ref"}},
		{"the long suite", "does not test alpha-parsers", []string{"--alpha-ref", pushed, "full"}},
	} {
		if out := step(false, ghEnv, append([]string{"actions", "c3"}, c.args...)...); !strings.Contains(out, c.want) {
			t.Errorf("actions with --alpha-ref of %s does not say %q: %s", c.name, c.want, out)
		}
	}
	if rec, _ := os.ReadFile(ghlog); len(rec) != 0 {
		t.Errorf("a refused --alpha-ref reached gh:\n%s", rec)
	}
	if out, err := runIn(t, w, env, "git", "--git-dir", remote, "rev-parse", "--verify", "-q", "refs/heads/train/c3"); err == nil {
		t.Errorf("a refused --alpha-ref pushed train/c3: %s", out)
	}
	// The newer run 8 is of the same suite on alpha-parsers' default branch, so it is not this one's.
	write(t, runs, fmt.Sprintf(`[
{"databaseId": 8, "headSha": %q, "createdAt": %q, "displayTitle": "CI engine on train/c3", "url": "https://example.invalid/runs/8"},
{"databaseId": 7, "headSha": %q, "createdAt": %q, "displayTitle": "CI engine on train/c3 with alpha-parsers %s", "url": "https://example.invalid/runs/7"}
]`, tip3, now.Add(time.Hour).Format(time.RFC3339), tip3, now.Add(time.Hour-time.Second).Format(time.RFC3339), pushed), 0o644)
	for _, ref := range []string{"v1", pushed, "regen/protocol"} {
		out := step(true, ghEnv, "actions", "c3", "--alpha-ref", ref)
		if !strings.Contains(out, "ACTIONS train-c3 "+tip3+" suite=engine alpha="+pushed+" success https://example.invalid/runs/7") {
			t.Errorf("actions --alpha-ref %s did not record the run and the commit: %s", ref, out)
		}
	}
	// The three names resolve to one commit: the first call starts the run, and the two after it take that run,
	// which succeeded on the same tip, suite and alpha-parsers commit, instead of starting another.
	if rec, _ := os.ReadFile(ghlog); strings.Count(string(rec), "workflow run ci.yml --ref train/c3 -f suite=engine -f alpha_ref="+pushed+"\n") != 1 {
		t.Errorf("gh was not asked once to test alpha-parsers at %s:\n%s", pushed, rec)
	}
	// Without the ref, the run of the default branch is its own, and the dispatch names no alpha-parsers.
	if out := step(true, ghEnv, "actions", "c3"); !strings.Contains(out, "suite=engine success https://example.invalid/runs/8") {
		t.Errorf("actions without --alpha-ref: %s", out)
	}
	// The Actions run adds engine only to a local gate that covers code.
	step(true, nil, "gate", "c3", "docs")
	write(t, filepath.Join(state, "gates", "train-c3.actions"), "tip="+tip3+" suite=engine run=x\n", 0o644)
	if out := step(false, nil, "land", "c3"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land with an Actions run and a docs gate: %s", out)
	}

	// A golden path outside the engine paths needs the long tier that pins its goldens, so engine, too.
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "fix/lint", "origin/main")
	write(t, filepath.Join(w, "internal/analysis/lint/x_test.go"), goSource("x"), 0o644)
	mustRun(t, w, env, "git", "add", "internal/analysis/lint/x_test.go")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Change a lint golden", "-m", "The test needs it.")
	step(true, nil, "stack", "g1", "fix/lint")
	step(true, nil, "gate", "g1", "code")
	if out := step(false, nil, "land", "g1"); !strings.Contains(out, "needs the gate level engine") {
		t.Errorf("land of a golden change after a code gate: %s", out)
	}
	tipg := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-g1"), "rev-parse", "HEAD"))
	write(t, filepath.Join(state, "gates", "train-g1.actions"), "tip="+tipg+" suite=engine run=x\n", 0o644)
	if out := step(true, nil, "land", "g1"); strings.Contains(out, "alpha-parsers") {
		t.Errorf("land after a run without alpha= names a commit of alpha-parsers: %s", out)
	}

	// land says which commit alpha-parsers' main must move to when the run on the tip tested one.
	mustRun(t, w, env, "git", "fetch", "-q", "origin")
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "feat/code4", "origin/main")
	write(t, filepath.Join(w, "internal/runtime/engine/z.go"), goSource("a"), 0o644)
	mustRun(t, w, env, "git", "add", "internal/runtime/engine/z.go")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Add z", "-m", "The test needs it.")
	step(true, nil, "stack", "c4", "feat/code4")
	step(true, nil, "gate", "c4", "code")
	tip4 := strings.TrimSpace(mustRun(t, w, env, "git", "-C", filepath.Join(state, "wt", "train-c4"), "rev-parse", "HEAD"))
	write(t, filepath.Join(state, "gates", "train-c4.actions"), "tip="+tip4+" suite=engine alpha="+pushed+" run=x\n", 0o644)
	if out := step(true, nil, "land", "c4"); !strings.Contains(out, "alpha-parsers at "+pushed+"; alpha-parsers' main must move to it next") {
		t.Errorf("land does not name the alpha-parsers commit of the run: %s", out)
	}
}

// The scripts that use the state directory stop when SXIR_AGENT_STATE is unset or relative, before
// they create anything: a default would let a lane that forgot it run a private queue beside the
// shared one. push-branch.sh does not use the state and does not ask for it.
func TestScriptsRequireAgentState(t *testing.T) {
	needTools(t)
	home := t.TempDir()
	var base []string
	for _, kv := range inheritedEnv() {
		if !strings.HasPrefix(kv, "SXIR_AGENT_STATE=") && !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "XDG_STATE_HOME=") {
			base = append(base, kv)
		}
	}
	base = append(append(base, "HOME="+home), gitIsolated...)
	src, err := filepath.Abs(filepath.Join("..", "..", "..", ".agents", "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	// The scripts run from a copy in a scratch repository, so that a script that does not stop
	// acts on the scratch repository and not on this one.
	root := filepath.Join(t.TempDir(), "w")
	names, _ := filepath.Glob(filepath.Join(src, "*.sh"))
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(root, ".agents", "scripts", filepath.Base(n)), string(b), 0o755)
	}
	gitEnv := scriptEnv(t, t.TempDir())
	mustRun(t, root, gitEnv, "git", "init", "-q", "-b", "main")
	mustRun(t, root, gitEnv, "git", "add", ".")
	mustRun(t, root, gitEnv, "git", "commit", "-q", "-m", "Seed")
	scripts := map[string][]string{
		"benchlock.sh": {"t", "true"}, "testslot.sh": {"true"}, "run-gate.sh": {"code"},
		"queue-status.sh": nil, "benchstop.sh": {"t"}, "lane-new.sh": {"x", "fix/x"},
		"ready.sh": {"scope", "checks"}, "train.sh": {"stack", "x"}, "alpha-check.sh": nil,
		"benchwindow.sh": {"open", "a reason"}, "release.sh": {"1"}, "queue-watch.sh": {"1"},
	}
	for _, state := range []string{"", "relative/state"} {
		env := base
		if state != "" {
			env = append(append([]string{}, base...), "SXIR_AGENT_STATE="+state)
		}
		for name, args := range scripts {
			out, err := runIn(t, root, env, "bash", append([]string{filepath.Join(root, ".agents", "scripts", name)}, args...)...)
			if err == nil || !strings.Contains(out, "SXIR_AGENT_STATE") {
				t.Errorf("%s with SXIR_AGENT_STATE=%q: err %v, output %q; want a stop that names SXIR_AGENT_STATE", name, state, err, out)
			}
		}
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("the scripts created %v in HOME", entries)
	}
	if _, err := os.Stat(filepath.Join(root, "relative")); err == nil {
		t.Errorf("the scripts created relative/ in the repository")
	}
	out, _ := runIn(t, root, base, "bash", filepath.Join(root, ".agents", "scripts", "push-branch.sh"))
	if strings.Contains(out, "SXIR_AGENT_STATE") {
		t.Errorf("push-branch.sh asks for SXIR_AGENT_STATE: %q", out)
	}
}

// TestGateDocsDetection runs the planning of hack/gate.sh (--dry-run docs) in a scratch repository.
// A change list longer than a pipe buffer whose first line is under docs/ must plan the site steps:
// detection that pipes the list into grep -q under pipefail dies of SIGPIPE there and skipped them.
// A change outside the site paths skips them, and a base that git cannot diff against plans them.
func TestGateDocsDetection(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD=true")
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	plan := func(base string) string {
		t.Helper()
		return mustRun(t, w, env, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--dry-run", "docs")
	}
	planned := func(out string) bool {
		t.Helper()
		test := strings.Contains(out, "site-test       cd site")
		build := strings.Contains(out, "site-build      site/build.sh")
		if test != build {
			t.Fatalf("site-test and site-build disagree:\n%s", out)
		}
		return test
	}

	write(t, filepath.Join(w, "code", "a.go"), "package a\n", 0o644)
	mustRun(t, w, env, "git", "add", "code")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Code")
	if out := plan(base); planned(out) {
		t.Errorf("a change outside docs/, spec/, site/ and README.md plans the site steps:\n%s", out)
	} else if !strings.Contains(out, "proof-evidence") || !strings.Contains(out, "lowering proof") {
		t.Errorf("the docs level does not plan the checks of the proof pages:\n%s", out)
	}

	write(t, filepath.Join(w, "docs", "a.md"), "# A\n", 0o644)
	long := strings.Repeat("x", 60)
	for i := range 3000 {
		write(t, filepath.Join(w, "zz", long+strconv.Itoa(i)), "", 0o644)
	}
	mustRun(t, w, env, "git", "add", "docs", "zz")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Docs")
	if n := len(mustRun(t, w, env, "git", "diff", "--name-only", base, "HEAD")); n < 1<<17 {
		t.Fatalf("the change list has %d bytes; it must exceed a pipe buffer", n)
	}
	if out := plan(base); !planned(out) {
		t.Errorf("a long change list that touches docs/ skips the site steps:\n%s", out)
	}
	if out := plan(strings.Repeat("0", 40)); !planned(out) {
		t.Errorf("a base that cannot be diffed skips the site steps:\n%s", out)
	}
}

// TestAffectedTestsDeletedPackages runs hack/affected-tests.sh in a scratch module whose change deletes a
// package that the base had. The set lists only packages that exist at the head: go test fails on the
// deleted one ("no required module provides package"), although the script's own rules (the generated-program
// packages that a pkg/runtime change selects) name it. A package that imported it at the base and still exists
// is listed, and a go list that fails fails the script instead of emptying the set.
func TestAffectedTestsDeletedPackages(t *testing.T) {
	needTools(t)
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "affected-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local")
	const mod = "syntaxir.dev/sxir"
	write(t, filepath.Join(w, "hack", "affected-tests.sh"), string(b), 0o755)
	copyHackFile(t, w, "build-flags.sh")
	copyHackFile(t, w, "gate-paths.sh")
	write(t, filepath.Join(w, "go.mod"), "module "+mod+"\n\ngo 1.21\n", 0o644)
	write(t, filepath.Join(w, "pkg", "runtime", "libgo", "g.go"), "package libgo\n", 0o644)
	write(t, filepath.Join(w, "codegen", "c.go"), "package codegen\n", 0o644)
	write(t, filepath.Join(w, "user", "u.go"), "package user\n\nimport _ \""+mod+"/codegen\"\n", 0o644)
	write(t, filepath.Join(w, "dep", "d.go"), "package dep\n\nimport _ \""+mod+"/pkg/runtime/libgo\"\n", 0o644)
	write(t, filepath.Join(w, "cmd", "sxir", "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	write(t, filepath.Join(w, "internal", "optcatalog", "c.go"), "package optcatalog\n", 0o644)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	// The change deletes codegen, drops user's import of it and touches the runtime library.
	mustRun(t, w, env, "git", "rm", "-q", "-r", "codegen")
	write(t, filepath.Join(w, "user", "u.go"), "package user\n", 0o644)
	write(t, filepath.Join(w, "pkg", "runtime", "libgo", "g.go"), "package libgo\n\nconst X = 1\n", 0o644)
	mustRun(t, w, env, "git", "add", "-u")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Delete codegen")

	out := mustRun(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD")
	got := map[string]bool{}
	for _, l := range strings.Fields(out) {
		got[l] = true
	}
	if got[mod+"/codegen"] {
		t.Errorf("the deleted package is listed:\n%s", out)
	}
	for _, p := range []string{"user", "dep", "pkg/runtime/libgo"} {
		if !got[mod+"/"+p] {
			t.Errorf("%s still exists at the head and is affected, but is not listed:\n%s", p, out)
		}
	}
	for l := range got {
		if strings.HasPrefix(l, mod) {
			mustRun(t, w, env, "go", "list", l)
		}
	}

	// A head whose packages cannot be listed fails the script; it does not print an empty set.
	write(t, filepath.Join(w, "go.mod"), "module "+mod+"\n\ngo 1.21\nbogus\n", 0o644)
	if out, err := runIn(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD"); err == nil {
		t.Errorf("a failing go list succeeded with %q", out)
	}
}

// TestAffectedTestsImportersOfNamedPath runs hack/affected-tests.sh in a scratch module whose change touches a data
// file and a package. A package that names the directory of the file is selected for its own tests alone: its importers
// don't read the file. When it also imports the changed package, its importers depend on that package too and are
// selected, however far away, although the path had selected the package already. The closure also ends when external
// tests close a cycle of imports.
func TestAffectedTestsImportersOfNamedPath(t *testing.T) {
	needTools(t)
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "affected-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local")
	const mod = "syntaxir.dev/sxir"
	write(t, filepath.Join(w, "hack", "affected-tests.sh"), string(b), 0o755)
	copyHackFile(t, w, "build-flags.sh")
	copyHackFile(t, w, "gate-paths.sh")
	write(t, filepath.Join(w, "go.mod"), "module "+mod+"\n\ngo 1.21\n", 0o644)
	write(t, filepath.Join(w, "cmd", "sxir", "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	write(t, filepath.Join(w, "internal", "optcatalog", "c.go"), "package optcatalog\n", 0o644)
	write(t, filepath.Join(w, "data", "cases", "a.txt"), "a\n", 0o644)
	const dir = "\n\nconst dir = \"data/cases\"\n"
	write(t, filepath.Join(w, "changed", "c.go"), "package changed\n", 0o644)
	write(t, filepath.Join(w, "both", "b.go"), "package both\n\nimport _ \""+mod+"/changed\""+dir, 0o644)
	write(t, filepath.Join(w, "both", "b_test.go"), "package both_test\n\nimport _ \""+mod+"/near\"\n", 0o644)
	write(t, filepath.Join(w, "near", "n.go"), "package near\n\nimport _ \""+mod+"/both\"\n", 0o644)
	write(t, filepath.Join(w, "far", "f.go"), "package far\n\nimport _ \""+mod+"/near\"\n", 0o644)
	write(t, filepath.Join(w, "reader", "r.go"), "package reader"+dir, 0o644)
	write(t, filepath.Join(w, "other", "o.go"), "package other\n\nimport _ \""+mod+"/reader\"\n", 0o644)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	for _, tc := range []struct {
		name  string
		files []string
		want  []string // as -why prints them: a file that reaches the importers goes before one that the package names
	}{
		{"the file alone", []string{"data/cases/a.txt"}, []string{"both data/cases/a.txt", "reader data/cases/a.txt"}},
		{"the package alone", []string{"changed/c.go"},
			[]string{"both changed/c.go", "changed changed/c.go", "far changed/c.go", "near changed/c.go"}},
		{"both", []string{"data/cases/a.txt", "changed/c.go"},
			[]string{"both changed/c.go", "changed changed/c.go", "far changed/c.go", "near changed/c.go", "reader data/cases/a.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
			for _, f := range tc.files {
				old, err := os.ReadFile(filepath.Join(w, f))
				if err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(w, f), string(old)+"\n", 0o644)
			}
			mustRun(t, w, env, "git", "commit", "-q", "-a", "-m", "Change")
			out := mustRun(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), "-why", base, "HEAD")
			var got []string
			for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
				got = append(got, strings.Replace(strings.TrimPrefix(l, mod+"/"), "\t", " ", 1))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("the change of %v selects %q, want %q", tc.files, got, tc.want)
			}
		})
	}
}

// TestAffectedTestsPathsByName runs hack/affected-tests.sh in a scratch module whose packages name files outside every
// package in the forms that the tests of this repository use. A change of such a file selects the packages that name the
// file or a directory above it, also one directly in the root or in a top-level directory, and a file that no package
// names selects the package that checks the tree. Only a file that the docs level covers can leave the set empty.
func TestAffectedTestsPathsByName(t *testing.T) {
	needTools(t)
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "affected-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local")
	const mod = "syntaxir.dev/sxir"
	write(t, filepath.Join(w, "hack", "affected-tests.sh"), string(b), 0o755)
	copyHackFile(t, w, "build-flags.sh")
	copyHackFile(t, w, "gate-paths.sh")
	write(t, filepath.Join(w, "go.mod"), "module "+mod+"\n\ngo 1.21\n", 0o644)
	write(t, filepath.Join(w, "cmd", "sxir", "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	write(t, filepath.Join(w, "internal", "optcatalog", "c.go"), "package optcatalog\n", 0o644)
	write(t, filepath.Join(w, "internal", "testing", "archtest", "a.go"), "package archtest\n", 0o644)
	pkg := func(name, expr string) {
		imp := ""
		if strings.Contains(expr, "filepath.") {
			imp = "import \"path/filepath\"\n\n"
		}
		write(t, filepath.Join(w, name, "p.go"), "package "+name+"\n\n"+imp+"func root() string { return \"..\" }\n\nfunc path(name string) string {\n\treturn "+expr+"\n}\n", 0o644)
	}
	pkg("joined", `filepath.Join("..", "tools", "a.sh")`)
	pkg("slash", `"../tools/a.sh"`)
	pkg("whole", `filepath.Join(root(), "tools", name)`)
	pkg("wholeslash", `"../tools/" + name`)
	pkg("word", `"tools"`)
	pkg("rootslash", `root() + "/NOTES.md"`)
	pkg("comment", "\"\"\n\t// The path is ../tools/a.sh.\n")
	pkg("rootfile", `filepath.Join(root(), "NOTES.md")`)
	pkg("rootbare", `"NOTES.md"`)
	pkg("glob", `"misc/*.sh"`)
	pkg("deep", `filepath.Join("..", "tools", "sub", name)`)
	pkg("data", `"testdata/" + name`)
	pkg("dataother", `"../data/testdata/x.go"`)
	pkg("dataimporter", `"" // no path`)
	write(t, filepath.Join(w, "dataimporter", "i.go"), "package dataimporter\n\nimport _ \""+mod+"/data\"\n", 0o644)
	files := []string{"tools/a.sh", "tools/b.sh", "tools/sub/c.txt", "NOTES.md", "OTHER.md", "misc/d.txt", "misc/f.sh", "docs/a.md", "data/testdata/x.go"}
	for _, f := range files {
		write(t, filepath.Join(w, f), "// a\n", 0o644)
	}
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	for i, want := range [][]string{
		{"joined", "slash", "whole", "wholeslash"},
		{"whole", "wholeslash"},
		{"deep", "whole", "wholeslash"},
		{"rootbare", "rootfile", "rootslash"},
		{"internal/testing/archtest"},
		{"internal/testing/archtest"},
		{"glob"},
		nil,
		{"data", "dataimporter", "dataother"},
	} {
		t.Run(files[i], func(t *testing.T) {
			mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
			write(t, filepath.Join(w, files[i]), "// b\n", 0o644)
			mustRun(t, w, env, "git", "commit", "-q", "-a", "-m", "Change")
			out := mustRun(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD")
			var got []string
			for _, l := range strings.Fields(out) {
				got = append(got, strings.TrimPrefix(l, mod+"/"))
			}
			if !slices.Equal(got, want) {
				t.Errorf("the change of %s selects %q, want %q", files[i], got, want)
			}
		})
	}
}

// TestAffectedTestsGeneratorDependencies runs hack/affected-tests.sh in a scratch module whose generator, cmd/sxir,
// imports a middle-end package and whose catalog generator, internal/optcatalog, imports the registry package. A change
// of a non-test file of the middle-end package, or of a file it embeds, changes what the generator prints, so it
// affects go generate and alpha-parsers ("# generate" and "# alpha") although no path rule names the package. A
// change of a non-test Go file of the registry package, or of a catalog page, changes only what the catalog generator
// writes, so it affects go generate and not alpha-parsers. A change of a test or of a package neither generator
// imports affects neither, and a module without either generator fails the script instead of printing neither.
func TestAffectedTestsGeneratorDependencies(t *testing.T) {
	needTools(t)
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "affected-tests.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local")
	const mod = "syntaxir.dev/sxir"
	write(t, filepath.Join(w, "hack", "affected-tests.sh"), string(b), 0o755)
	copyHackFile(t, w, "build-flags.sh")
	copyHackFile(t, w, "gate-paths.sh")
	write(t, filepath.Join(w, "go.mod"), "module "+mod+"\n\ngo 1.21\n", 0o644)
	write(t, filepath.Join(w, "cmd", "sxir", "main.go"), "package main\n\nimport _ \""+mod+"/internal/middleend/flowlower\"\n\nfunc main() {}\n", 0o644)
	write(t, filepath.Join(w, "internal", "middleend", "flowlower", "l.go"), "package flowlower\n\nimport _ \"embed\"\n\n//go:embed t.txt\nvar T string\n", 0o644)
	write(t, filepath.Join(w, "internal", "middleend", "flowlower", "t.txt"), "t\n", 0o644)
	write(t, filepath.Join(w, "internal", "middleend", "flowlower", "l_test.go"), "package flowlower\n", 0o644)
	write(t, filepath.Join(w, "internal", "lsp", "sxirls", "s.go"), "package sxirls\n", 0o644)
	write(t, filepath.Join(w, "internal", "optcatalog", "c.go"), "package optcatalog\n\nimport _ \""+mod+"/internal/pass\"\n", 0o644)
	write(t, filepath.Join(w, "internal", "pass", "r.go"), "package pass\n", 0o644)
	write(t, filepath.Join(w, "internal", "pass", "r_test.go"), "package pass\n", 0o644)
	write(t, filepath.Join(w, "docs", "optimizations", "p.md"), "p\n", 0o644)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))
	for _, c := range []struct {
		dir, file  string
		gen, alpha bool
	}{
		{"internal/middleend/flowlower", "l.go", true, true},
		{"internal/middleend/flowlower", "t.txt", true, true},
		{"cmd/sxir", "main.go", true, true},
		{"internal/middleend/flowlower", "l_test.go", false, false},
		{"internal/lsp/sxirls", "s.go", false, false},
		{"internal/pass", "r.go", true, false},
		{"internal/optcatalog", "c.go", true, false},
		{"docs/optimizations", "p.md", true, false},
		{"internal/pass", "r_test.go", false, false},
	} {
		mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
		f := filepath.Join(w, c.dir, c.file)
		old, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		write(t, f, string(old)+"\n// changed\n", 0o644)
		if !strings.HasSuffix(c.file, ".go") {
			write(t, f, "changed\n", 0o644)
		}
		mustRun(t, w, env, "git", "commit", "-q", "-a", "-m", c.dir+"/"+c.file)
		out := mustRun(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD")
		lines := strings.Split(out, "\n")
		gen, alpha := slices.Contains(lines, "# generate"), slices.Contains(lines, "# alpha")
		if gen != c.gen || alpha != c.alpha {
			t.Errorf("a change of %s/%s: generate %v, alpha %v, want %v, %v:\n%s", c.dir, c.file, gen, alpha, c.gen, c.alpha, out)
		}
	}

	mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
	mustRun(t, w, env, "git", "rm", "-q", "-r", "cmd")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Delete the generator")
	if out, err := runIn(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD"); err == nil {
		t.Errorf("a module without cmd/sxir succeeded with %q", out)
	}

	mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
	mustRun(t, w, env, "git", "rm", "-q", "-r", "internal/optcatalog")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Delete the catalog generator")
	if out, err := runIn(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD"); err == nil {
		t.Errorf("a module without internal/optcatalog succeeded with %q", out)
	}

	// The build flags of the tree decide how every package is built, so a change of the file that declares them or
	// of the script that reads them affects every package, both generators' checks included.
	mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
	all := append(strings.Fields(mustRun(t, w, env, "go", "list", "./...")), "# alpha", "# generate")
	slices.Sort(all)
	for file, text := range map[string]string{"goflags": "-trimpath\n", "build-flags.sh": ""} {
		mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
		f := filepath.Join(w, "hack", file)
		if text == "" {
			old, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			text = string(old) + "# changed\n"
		}
		write(t, f, text, 0o755)
		mustRun(t, w, env, "git", "add", "hack/"+file)
		mustRun(t, w, env, "git", "commit", "-q", "-m", "Change hack/"+file)
		out := mustRun(t, w, env, "sh", filepath.Join(w, "hack", "affected-tests.sh"), base, "HEAD")
		got := strings.Split(strings.TrimSpace(out), "\n")
		slices.Sort(got)
		if !slices.Equal(got, all) {
			t.Errorf("a change of hack/%s selects %q, want every package: %q", file, got, all)
		}
	}
}

// The scratch repositories are steered only by their own configuration: a git variable inherited from the
// caller's environment is dropped from the environment of every script run.
func TestScriptEnvDropsGitRepositoryVariables(t *testing.T) {
	for _, k := range gitRepoVars {
		t.Setenv(k, "/outside")
	}
	env := scriptEnv(t, t.TempDir())
	for _, kv := range env {
		for _, k := range gitRepoVars {
			if strings.HasPrefix(kv, k+"=") {
				t.Errorf("the script environment inherits %s", kv)
			}
		}
	}
}

// TestRepoEnvDropsInheritedGitVariables checks that the git commands the tests run on this repository
// (repoEnv) ask this repository, whatever the inherited environment points git at.
func TestRepoEnvDropsInheritedGitVariables(t *testing.T) {
	for _, k := range gitRepoVars {
		t.Setenv(k, filepath.Join(t.TempDir(), "outside"))
	}
	cmd := exec.Command("git", "-C", moduleRoot, "rev-parse", "--show-toplevel")
	cmd.Env = repoEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git rev-parse with the inherited variables dropped: %v\n%s", err, out)
	}
	for _, kv := range repoEnv() {
		if slices.ContainsFunc(gitRepoVars, func(k string) bool { return strings.HasPrefix(kv, k+"=") }) {
			t.Errorf("%s is inherited", kv)
		}
	}
}

// An exclusive benchlock.sh job starts only when no other job runs, so one started inside a testslot.sh job
// would wait for its own job for good: it refuses at once with status 2 and says why. A shared job, which uses the
// reservation of the job around it, runs there.
func TestBenchlockExclusiveRefusesInsideATestSlot(t *testing.T) {
	needTools(t)
	scripts, err := filepath.Abs(filepath.Join("..", "..", "..", ".agents", "scripts"))
	if err != nil {
		t.Fatal(err)
	}
	env := scriptEnv(t, t.TempDir())
	inSlot := func(class string) (string, int) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "bash", filepath.Join(scripts, "testslot.sh"),
			"env", "BENCHLOCK_CLASS="+class, "bash", filepath.Join(scripts, "benchlock.sh"), "inner", "true")
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("a %s benchlock.sh job inside a test slot job still waits after 30 seconds:\n%s", class, out)
		}
		code := 0
		if e := (*exec.ExitError)(nil); errors.As(err, &e) {
			code = e.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return string(out), code
	}
	if out, code := inSlot("exclusive"); code != 2 || !strings.Contains(out, "inside a testslot.sh job") {
		t.Errorf("an exclusive job inside a test slot job: status %d, output %q; want status 2 and the reason", code, out)
	}
	if out, code := inSlot("shared"); code != 0 {
		t.Errorf("a shared job inside a test slot job: status %d, output %q; want it to run", code, out)
	}
}

// TestMemguardEnvKeepsTheCPUBudget checks the parallelism that hack/memguard.sh env sets: -p times
// GOMAXPROCS within SXIR_CPU_BUDGET for every job, timed ones included, a lower GOMAXPROCS of the caller
// kept, and an invalid budget refused.
func TestMemguardEnvKeepsTheCPUBudget(t *testing.T) {
	needTools(t)
	env := func(vars ...string) (map[string]string, error) {
		t.Helper()
		args := []string{filepath.Join(moduleRoot, "hack", "memguard.sh"), "env"}
		var rest []string
		for _, v := range vars {
			if v == "timed" {
				args = append(args, v)
			} else {
				rest = append(rest, v)
			}
		}
		base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMAXPROCS=")
		})
		out, err := runIn(t, ".", append(append(base, "SXIR_MEM_DIR="+t.TempDir(), "SXIR_MEM_BUILD_DIR="+memDir(t)), rest...), "bash", args...)
		if err != nil {
			return nil, fmt.Errorf("%v: %s", err, out)
		}
		got := map[string]string{}
		for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
			kv, ok := strings.CutPrefix(line, "export ")
			if !ok {
				continue
			}
			k, v, _ := strings.Cut(kv, "=")
			got[k] = strings.Trim(v, "'")
		}
		return got, nil
	}
	procs := func(t *testing.T, flags string) int {
		t.Helper()
		for f := range strings.FieldsSeq(flags) {
			if v, ok := strings.CutPrefix(f, "-p="); ok {
				n, _ := strconv.Atoi(v)
				return n
			}
		}
		t.Fatalf("no -p in GOFLAGS %q", flags)
		return 0
	}
	for _, c := range []struct {
		name      string
		vars      []string
		p, maxprc int
	}{
		{"default share", []string{"SXIR_CPU_BUDGET=14"}, 3, 4},
		{"two per test", []string{"SXIR_CPU_BUDGET=14", "SXIR_CPU_PER_TEST=2"}, 7, 2},
		{"memory bound", []string{"SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=8"}, 2, 7},
		{"lower GOMAXPROCS kept", []string{"SXIR_CPU_BUDGET=14", "GOMAXPROCS=2"}, 3, 2},
		{"timed", []string{"SXIR_CPU_BUDGET=14", "timed"}, 1, 14},
		{"timed with GOMAXPROCS=1", []string{"SXIR_CPU_BUDGET=14", "GOMAXPROCS=1", "timed"}, 1, 1},
		{"tiny budget", []string{"SXIR_CPU_BUDGET=1"}, 1, 1},
	} {
		got, err := env(c.vars...)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		p, g := procs(t, got["GOFLAGS"]), 0
		g, _ = strconv.Atoi(got["GOMAXPROCS"])
		budget, _ := strconv.Atoi(got["SXIR_CPU_BUDGET"])
		if p != c.p || g != c.maxprc || p*g > budget {
			t.Errorf("%s: -p %d GOMAXPROCS %d under a budget of %d, want -p %d GOMAXPROCS %d", c.name, p, g, budget, c.p, c.maxprc)
		}
	}
	if _, err := env("SXIR_CPU_BUDGET=many"); err == nil || !strings.Contains(err.Error(), "SXIR_CPU_BUDGET") {
		t.Errorf("an invalid budget: %v, want a refusal naming SXIR_CPU_BUDGET", err)
	}
}

// TestMemguardShareSplitsTheBudget checks hack/memguard.sh share: the parts of a job that run at once
// (the steps of a gate group, the tags of hack/test-reference-tags.sh, one split inside the other)
// keep -p times GOMAXPROCS within their share, and all of them together within the whole budget; an
// environment that env did not wire is refused.
func TestMemguardShareSplitsTheBudget(t *testing.T) {
	needTools(t)
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMAXPROCS=")
	})
	base = append(base, "SXIR_MEM_DIR="+t.TempDir(), "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "M="+filepath.Join(moduleRoot, "hack", "memguard.sh"))
	// split prints "-p GOMAXPROCS budget" after env and a share of each of the counts.
	split := func(counts ...int) (p, g, budget int) {
		t.Helper()
		script := `eval "$("$M" env)" || exit 1` + "\n"
		for _, n := range counts {
			script += fmt.Sprintf(`eval "$("$M" share %d)" || exit 1`+"\n", n)
		}
		script += `p=; for f in $GOFLAGS; do case $f in -p=*) p=${f#-p=} ;; esac; done; echo "$p $GOMAXPROCS $SXIR_CPU_BUDGET"`
		out, err := runIn(t, ".", base, "bash", "-c", script)
		if err != nil {
			t.Fatalf("share %v: %v: %s", counts, err, out)
		}
		if _, err := fmt.Sscan(out, &p, &g, &budget); err != nil {
			t.Fatalf("share %v: %q: %v", counts, out, err)
		}
		return p, g, budget
	}
	for _, c := range []struct {
		counts       []int
		p, g, budget int
	}{
		{[]int{1}, 3, 4, 14},
		{[]int{2}, 1, 6, 7},
		{[]int{3}, 1, 4, 4},
		{[]int{3, 4}, 1, 1, 1}, // the tags of reference-tags inside a group of three steps
		{[]int{20}, 1, 1, 1},
	} {
		p, g, budget := split(c.counts...)
		parts := 1
		for _, n := range c.counts {
			parts *= n
		}
		if p != c.p || g != c.g || budget != c.budget || p*g > budget || (parts <= 14 && parts*p*g > 14) {
			t.Errorf("share %v: -p %d GOMAXPROCS %d budget %d, want -p %d GOMAXPROCS %d budget %d, within 14 for all %d parts",
				c.counts, p, g, budget, c.p, c.g, c.budget, parts)
		}
	}
	if out, err := runIn(t, ".", base, "bash", "-c", `"$M" share 2`); err == nil || !strings.Contains(out, "wired") {
		t.Errorf("share outside a wired environment: %v %s, want a refusal", err, out)
	}
}

// TestQueueScriptsRunAtNice checks that the command of a job runs at nice 10 (SXIR_CPU_NICE), on top
// of the caller's, in testslot.sh and benchlock.sh, and that an invalid increment is refused.
func TestQueueScriptsRunAtNice(t *testing.T) {
	needTools(t)
	self, err := exec.Command("ps", "-o", "nice=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Fatal(err)
	}
	base, err := strconv.Atoi(strings.TrimSpace(string(self)))
	if err != nil {
		t.Fatal(err)
	}
	want := strconv.Itoa(min(base+10, 20))
	for _, c := range []struct {
		script string
		args   []string
	}{
		{"testslot.sh", nil},
		{"benchlock.sh", []string{"n"}},
	} {
		state := t.TempDir()
		out := filepath.Join(t.TempDir(), "nice")
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared")
		args := append(append([]string{scriptPath(t, c.script)}, c.args...), "sh", "-c", `ps -o nice= -p $$ > "$0"`, out)
		mustRun(t, ".", env, "bash", args...)
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("%s: %v", c.script, err)
		}
		if got := strings.TrimSpace(string(b)); got != want {
			t.Errorf("%s: the command ran at nice %q, want %s (this test's %d and 10)", c.script, got, want, base)
		}
		if o, err := runIn(t, ".", append(env, "SXIR_CPU_NICE=high"), "bash", args...); err == nil || !strings.Contains(o, "SXIR_CPU_NICE") {
			t.Errorf("%s with SXIR_CPU_NICE=high: %v, want a refusal:\n%s", c.script, err, o)
		}
	}
}

func scriptPath(t *testing.T, name string) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, ".agents", "scripts", name)
}
