package archtest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// TestGateStepsRunThroughTheirWrapper runs hack/gate.sh in a scratch repository with GATE_STEP_WRAP set, the way
// run-gate.sh runs a gate: the gate itself is no job, and each step runs through the wrapper as a job of its
// own, with the step's memory class (light for vet) and the gate's nice level. The wrapper here records what it
// is given and runs the step; the step fails (there is no module in the scratch repository), which is not the
// point: the test reads the record of the step's invocation and the summary line of the step.
func TestGateStepsRunThroughTheirWrapper(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	state := t.TempDir()
	env := scriptEnv(t, state)
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	stubGateEnv(t, w)
	log := filepath.Join(state, "wrapper.log")
	// The stub is named benchlock.sh: gate.sh's run_step picks the wrapper by its name.
	wrap := "#!/bin/sh\necho \"$SXIR_MEM_CLASS $SXIR_CPU_NICE $*\" >> '" + log + "'\nwhile [ \"$1\" != bash ]; do shift; done\nexec \"$@\"\n"
	write(t, filepath.Join(state, "benchlock.sh"), wrap, 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	gateEnv := append(append([]string{}, env...),
		"GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate", "GATE_NICE=15")
	// The gate fails at its first step (no module here); the wrapper's record shows that the step ran through it.
	out, _ := runIn(t, w, gateEnv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "docs")
	rec, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the wrapper ran no step: %v\n%s", err, out)
	}
	if !strings.Contains(string(rec), "light 15 t-gate.vet bash -c go vet ./...") {
		t.Errorf("the vet step did not run through the wrapper as a light job of its own:\n%s\ngate output:\n%s", rec, out)
	}
	if n := strings.Count(string(rec), "\n"); n != 1 {
		t.Errorf("the wrapper ran %d steps, want exactly the first one (the gate stops at the failure):\n%s", n, rec)
	}
}

// TestNodeCheckFailsBeforeQueuing checks that a run of tests that need node names the missing node before it
// queues: testslot.sh exits with the message and claims no slot. The run is a go test of the engine package, which
// needs node (its tests import tooltest), from the module root with a PATH that has no node and no nodenv shims.
func TestNodeCheckFailsBeforeQueuing(t *testing.T) {
	needTools(t)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	home := t.TempDir()
	goEnv := func(name string) string {
		out, err := childexec.Command(goBin, "env", name).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	state := t.TempDir()
	env := append(scriptEnv(t, state), "PATH="+filepath.Dir(goBin)+":/usr/bin:/bin", "HOME="+home,
		"GOCACHE="+goEnv("GOCACHE"), "GOMODCACHE="+goEnv("GOMODCACHE"), "GOPATH="+goEnv("GOPATH"))
	if out, err := runIn(t, moduleRoot, []string{"PATH=/usr/bin:/bin"}, "bash", "-c", "command -v node"); err == nil && out != "" {
		t.Skip("node is on /usr/bin:/bin; the missing-node case cannot be built here")
	}
	out, err := runIn(t, moduleRoot, env, "bash", scriptPath(t, "testslot.sh"), "go", "test", "-count=1", "./internal/runtime/engine/...")
	if err == nil {
		t.Fatalf("a run that needs node was queued without node:\n%s", out)
	}
	if !strings.Contains(out, "node is not on PATH") {
		t.Errorf("the failure does not name node:\n%s", out)
	}
}

// TestTestNeedsNode checks which go test commands need node (lib.sh sxir_test_needs_node): a package whose tests
// import tooltest, a package that imports a test-support package which does, and the site module; not a package
// whose run filter merely names TypeScript. The check runs from the module root, as testslot.sh runs it.
func TestTestNeedsNode(t *testing.T) {
	needTools(t)
	lib := scriptPath(t, "lib.sh")
	script := `source "$1"; shift; if sxir_test_needs_node "$@"; then echo yes; else echo no; fi`
	cases := []struct {
		command string
		want    string
	}{
		{"go test -count=1 ./internal/runtime/engine/...", "yes"},
		{"go test -count=1 ./internal/testing/tooltest", "yes"},
		{"go test -count=1 ./internal/testing/complexitytest", "yes"},
		{"go test -count=1 ./site/...", "yes"},
		{"go test -tags sxir_long ./internal/backend/codegen/golang/print", "yes"},
		{"go test -count=1 -run TypeScriptish ./internal/testing/archtest", "no"},
		{"go test -count=1 -run typescript ./internal/frontend/parser", "no"},
		{"go vet ./...", "no"},
	}
	for _, c := range cases {
		out, err := runIn(t, moduleRoot, repoEnv(), "bash", append([]string{"-c", script, "_", lib}, strings.Fields(c.command)...)...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.command, err, out)
		}
		if got := strings.TrimSpace(out); got != c.want {
			t.Errorf("%s: needs node %q, want %q", c.command, got, c.want)
		}
	}
}

// TestGateExitsWithTheFailedStepStatus checks the exit status of a gate whose wrapped step fails with 76 (memory
// stopped it, see run-gate.sh): the gate exits with that status, not with 1, so the caller sees the memory stop.
func TestGateExitsWithTheFailedStepStatus(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	state := t.TempDir()
	env := scriptEnv(t, state)
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	stubGateEnv(t, w)
	// The stub stands for benchlock.sh and stops the step with the memory-stop status.
	write(t, filepath.Join(state, "benchlock.sh"), "#!/bin/sh\nexit 76\n", 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))
	gateEnv := append(append([]string{}, env...),
		"GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate", "GATE_NICE=15")
	cmd := childexec.Command("bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "docs")
	cmd.Dir = w
	cmd.Env = gateEnv
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 76 {
		t.Fatalf("the gate exited %v, want 76 (the first failed step's status):\n%s", err, out)
	}
}

// TestBenchstopStopsAGatesQueuedSteps checks benchstop.sh <tag> on a queued job of one step of the gate <tag>
// (the job is named "<tag>.<step>"): the step's wrapper is stopped, and a job of another tag that only starts with
// <tag> is left running. Each wrapper is a process whose command line is the one benchlock.sh runs with.
func TestBenchstopStopsAGatesQueuedSteps(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	runs := filepath.Join(state, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	sleeper := func(argv0 string) *exec.Cmd {
		cmd := exec.Command("/bin/bash", "-c", `exec -a "$1" sleep 300`, "_", argv0)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill() })
		return cmd
	}
	target := sleeper("benchlock.sh t-gate.vet bash -c x")
	bystander := sleeper("benchlock.sh t-gate2.vet bash -c x")
	record := func(job string, pid int, cwd string) {
		rec := "state=queued seq=1 class=shared tag=" + job + " wrapper=" + strconv.Itoa(pid) + " cwd=" + cwd + " start=2026-12-10T00:00:00 cmd=bash -c x\n"
		write(t, filepath.Join(runs, job+"."+strconv.Itoa(pid)), rec, 0o644)
	}
	// benchlock.sh records its absolute working directory.
	root, err := filepath.Abs(moduleRoot)
	if err != nil {
		t.Fatal(err)
	}
	// A job of another worktree is refused, and nothing of the tag is stopped, unless --any is given.
	record("t-gate.vet", target.Process.Pid, "/")
	record("t-gate2.vet", bystander.Process.Pid, root)
	out, err := runIn(t, moduleRoot, env, "bash", scriptPath(t, "benchstop.sh"), "t-gate")
	if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 3 || !strings.Contains(out, "--any") {
		t.Errorf("benchstop.sh t-gate of a job in another worktree: %v, want exit 3 naming --any:\n%s", err, out)
	}
	if err := target.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("benchstop.sh t-gate stopped a job of another worktree: %v", err)
	}
	record("t-gate.vet", target.Process.Pid, root)

	exited := make(chan error, 1)
	go func() { exited <- target.Wait() }()
	out = mustRun(t, moduleRoot, env, "bash", scriptPath(t, "benchstop.sh"), "t-gate")
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatalf("benchstop.sh t-gate did not stop the queued step's wrapper:\n%s", out)
	}
	if err := bystander.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("benchstop.sh t-gate stopped the job of another tag that shares its prefix: %v\n%s", err, out)
	}
}

// TestBenchstopRefusesTheJobsOfANestedWorktree checks that benchstop.sh takes a job for the caller's when the job's
// working directory is in the caller's git worktree, a directory below its top level included, and not when it is
// in a worktree nested in the caller's, which is another lane's (exit 3).
func TestBenchstopRefusesTheJobsOfANestedWorktree(t *testing.T) {
	needTools(t)
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	env := scriptEnv(t, state)
	runs := filepath.Join(state, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(tmp, "outer")
	inner := filepath.Join(outer, "inner")
	sub := filepath.Join(outer, "sub")
	mustRun(t, tmp, env, "git", "init", "-q", outer)
	mustRun(t, tmp, env, "git", "init", "-q", inner)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir  string
		mine bool
	}{{inner, false}, {sub, true}} {
		job := exec.Command("/bin/bash", "-c", `exec -a "$1" sleep 300`, "_", "benchlock.sh t-nest bash -c x")
		if err := job.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = job.Process.Kill() })
		exited := make(chan error, 1)
		go func() { exited <- job.Wait() }()
		rec := filepath.Join(runs, "t-nest."+strconv.Itoa(job.Process.Pid))
		write(t, rec, "state=queued seq=1 class=shared tag=t-nest wrapper="+strconv.Itoa(job.Process.Pid)+" cwd="+c.dir+" start=2026-12-10T00:00:00 cmd=bash -c x\n", 0o644)
		out, err := runIn(t, outer, env, "bash", scriptPath(t, "benchstop.sh"), "t-nest")
		if !c.mine {
			if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 3 {
				t.Errorf("benchstop.sh of a job in the nested worktree %s: %v, want exit 3:\n%s", c.dir, err, out)
			}
			if err := job.Process.Signal(syscall.Signal(0)); err != nil {
				t.Errorf("benchstop.sh stopped the job of the nested worktree %s: %v", c.dir, err)
			}
			_ = job.Process.Kill()
			<-exited
			_ = os.Remove(rec)
			continue
		}
		if err != nil {
			t.Errorf("benchstop.sh of a job in %s, below the caller's top level: %v\n%s", c.dir, err, out)
		}
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			t.Errorf("benchstop.sh did not stop the job in %s:\n%s", c.dir, out)
		}
	}
}

// TestBenchlockRefusesTheTagsOfOtherJobs checks that benchlock.sh refuses an owner tag that names the jobs of another
// kind: light.<n>, the holders of the light lane, and testslot.<pid>, the testslot.sh jobs that benchstop.sh stops.
func TestBenchlockRefusesTheTagsOfOtherJobs(t *testing.T) {
	needTools(t)
	env := scriptEnv(t, t.TempDir())
	for _, tag := range []string{"light.1", "testslot.123"} {
		out, err := runIn(t, ".", env, "bash", scriptPath(t, "benchlock.sh"), tag, "true")
		if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(out, "name the job otherwise") {
			t.Errorf("benchlock.sh %s: %v, want exit 2 refusing the tag:\n%s", tag, err, out)
		}
	}
}

// TestQueueStatusNamesWaitersThatDoNotPoll checks how queue-status.sh shows a test slot waiter that testslot.sh passes
// over: a live one that has not touched its record for TESTSLOT_STALE seconds is not polling, and a stopped one
// (ps state T) is stopped; a waiter that polls is waiting, and a record whose process ended is gone.
func TestQueueStatusNamesWaitersThatDoNotPoll(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	queue := filepath.Join(state, "slots", "queue")
	if err := os.MkdirAll(queue, 0o755); err != nil {
		t.Fatal(err)
	}
	sleeper := func() *exec.Cmd {
		cmd := exec.Command("sleep", "300")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Signal(syscall.SIGCONT); _ = cmd.Process.Kill(); _ = cmd.Wait() })
		return cmd
	}
	lib := scriptPath(t, "lib.sh")
	record := func(seq, pid int, age time.Duration) string {
		start := strings.TrimSpace(mustRun(t, ".", env, "bash", "-c", `source "$1"; sxir_lstart "$2"`, "_", lib, strconv.Itoa(pid)))
		name := fmt.Sprintf("%012d.%d", seq, pid)
		f := filepath.Join(queue, name)
		write(t, f, fmt.Sprintf("%d %s\n", pid, start), 0o644)
		at := time.Now().Add(-age)
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
		return name
	}
	polling, idle, stopped := sleeper(), sleeper(), sleeper()
	if err := stopped.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		record(1001, polling.Process.Pid, 0):            "waiting",
		record(1002, idle.Process.Pid, time.Minute):     "not polling (skipped)",
		record(1003, stopped.Process.Pid, time.Minute):  "stopped (skipped: it does not poll)",
		fmt.Sprintf("%012d.%d", 1004, gone.Process.Pid): "gone",
	}
	write(t, filepath.Join(queue, fmt.Sprintf("%012d.%d", 1004, gone.Process.Pid)), fmt.Sprintf("%d x\n", gone.Process.Pid), 0o644)
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	for name, w := range want {
		if !strings.Contains(out, "slot waiter "+name+" pid ") || !strings.Contains(out, name+" pid "+strings.TrimPrefix(filepath.Ext(name), ".")+": "+w+"\n") {
			t.Errorf("queue-status.sh does not show %s as %q:\n%s", name, w, out)
		}
	}
}

// TestQueueStatusNamesWaitersOfAnotherCopy checks that queue-status.sh names a memory waiter whose queue scripts
// differ from those of the shared copy wt/slot-tools, and gives an OLD COPY line, with exit status 1, when that
// waiter is the barrier; a waiter of a copy with the same scripts is not named.
func TestQueueStatusNamesWaitersOfAnotherCopy(t *testing.T) {
	needTools(t)
	if _, err := exec.LookPath("lsof"); err != nil {
		t.Skip("lsof is not installed")
	}
	state := t.TempDir()
	env := scriptEnv(t, state)
	ref := queueCopy(t, filepath.Join(state, "wt", "slot-tools-new"), false)
	if err := os.Symlink(ref, filepath.Join(state, "wt", "slot-tools")); err != nil {
		t.Fatal(err)
	}
	old, err := filepath.EvalSymlinks(queueCopy(t, filepath.Join(state, "wt", "lane-old"), true))
	if err != nil {
		t.Fatal(err)
	}
	same := queueCopy(t, filepath.Join(state, "wt", "lane-same"), false)
	lib := scriptPath(t, "lib.sh")
	waiter := func(root string) (int, string) {
		// The waiter runs its copy's path as its script: a bash that reads a script holds it open.
		w := filepath.Join(root, ".agents", "scripts", "wait-testslot.sh")
		// A second command keeps bash from replacing itself with the last one.
		write(t, w, "sleep 300\nexit 0\n", 0o755)
		cmd := exec.Command("bash", w)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		start := strings.TrimSpace(mustRun(t, ".", env, "bash", "-c", `source "$1"; sxir_lstart "$2"`, "_", lib, strconv.Itoa(cmd.Process.Pid)))
		return cmd.Process.Pid, start
	}
	reserve := filepath.Join(state, "mem", "reserve")
	if err := os.MkdirAll(filepath.Join(reserve, "waiters"), 0o755); err != nil {
		t.Fatal(err)
	}
	op, ost := waiter(old)
	sp, sst := waiter(same)
	write(t, filepath.Join(reserve, "waiters", strconv.Itoa(op)), fmt.Sprintf("%d 1001 heavy %s\n", op, ost), 0o644)
	write(t, filepath.Join(reserve, "waiters", strconv.Itoa(sp)), fmt.Sprintf("%d 1002 heavy %s\n", sp, sst), 0o644)
	write(t, filepath.Join(reserve, "barrier"), fmt.Sprintf("%d %s\n", op, ost), 0o644)
	write(t, filepath.Join(reserve, "barrier.state"), fmt.Sprintf("%d heavy 0\n", op), 0o644)
	// lsof finds the script once bash has opened it.
	time.Sleep(500 * time.Millisecond)
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 1 {
		t.Errorf("queue-status.sh with a barrier of another copy: %v, want exit 1:\n%s", err, out)
	}
	note := "another version of the queue scripts, in " + old
	for _, want := range []string{fmt.Sprintf("pid %d (", op), note, fmt.Sprintf("OLD COPY: the barrier, pid %d, runs %s,", op, note)} {
		if !strings.Contains(out, want) {
			t.Errorf("queue-status.sh output lacks %q:\n%s", want, out)
		}
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, fmt.Sprintf("memory waiter: arrival 1002, pid %d ", sp)) && strings.Contains(l, "another version") {
			t.Errorf("queue-status.sh names a waiter of a copy with the same scripts: %s", l)
		}
	}
}

// queueCopy writes a copy of the queue scripts (lib.sh sxir_queue_files) under root, with one of them changed when
// changed is set, and returns root.
func queueCopy(t *testing.T, root string, changed bool) string {
	t.Helper()
	for _, f := range []string{".agents/scripts/testslot.sh", ".agents/scripts/benchlock.sh", ".agents/scripts/lib.sh", "hack/memguard.sh", "hack/memguard-lib.sh"} {
		b, err := os.ReadFile(filepath.Join(moduleRoot, f))
		if err != nil {
			t.Fatal(err)
		}
		if changed && f == "hack/memguard-lib.sh" {
			b = append(b, "# an older version\n"...)
		}
		write(t, filepath.Join(root, f), string(b), 0o755)
	}
	return root
}

// TestQueueScriptsRefuseAnotherCopy checks that run-gate.sh, testslot.sh and benchlock.sh refuse, with status 2
// and before they queue, to run from a copy of the queue scripts that differs from the shared copy wt/slot-tools of
// the state, naming the shared copy's scripts to run instead; a copy with the same scripts runs. A state without
// the shared copy (a test's scratch state) takes any copy, which the other tests of the scripts rely on.
func TestQueueScriptsRefuseAnotherCopy(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared")
	shared := queueCopy(t, filepath.Join(state, "wt", "slot-tools-new"), false)
	if err := os.Symlink(shared, filepath.Join(state, "wt", "slot-tools")); err != nil {
		t.Fatal(err)
	}
	q := filepath.Join(state, "wt", "slot-tools", ".agents", "scripts")
	for _, name := range []string{"run-gate.sh", "testslot.sh", "benchlock.sh"} {
		args := []string{scriptPath(t, name), "true"}
		if name == "benchlock.sh" {
			args = []string{scriptPath(t, name), "t-copy", "true"}
		}
		if name == "run-gate.sh" {
			args = []string{scriptPath(t, name), "docs"}
		}
		// The module's own scripts differ from a shared copy that holds a changed memguard-lib.sh.
		queueCopy(t, shared, true)
		out, err := runIn(t, moduleRoot, env, "bash", args...)
		if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 2 ||
			!strings.Contains(out, "differs from the shared copy") || !strings.Contains(out, "Q="+q+", $Q/"+name) {
			t.Errorf("%s from another copy: %v, want exit 2 naming $Q=%s:\n%s", name, err, q, out)
		}
		if runs, _ := filepath.Glob(filepath.Join(state, "runs", "*")); len(runs) != 0 {
			t.Errorf("%s from another copy queued: %v", name, runs)
		}
		if name == "run-gate.sh" {
			continue // a gate run of the module is not a check of the copy
		}
		queueCopy(t, shared, false)
		if out, err := runIn(t, moduleRoot, env, "bash", args...); err != nil {
			t.Errorf("%s from a copy with the shared scripts: %v\n%s", name, err, out)
		}
	}
}

// switchLink points the symbolic link at target by a rename, as the rollout switches the shared copy.
const switchLink = `perl -e 'symlink $ARGV[0], "$ARGV[1].new" or die "symlink: $!"; rename "$ARGV[1].new", $ARGV[1] or die "rename: $!"'`

// TestGateStepsKeepTheVersionTheGateStartedWith checks that a gate whose queue scripts matched the shared copy when
// it started runs its later steps through them after the link is switched to a version whose queue scripts differ:
// run-gate.sh accepts its copy once and passes the accepted root to the wrappers of its steps (machine-load.md,
// rollout), which would otherwise refuse with status 2. A new job from the old copy is refused after the switch.
func TestGateStepsKeepTheVersionTheGateStartedWith(t *testing.T) {
	needTools(t)
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	env := append(scriptEnv(t, state), "SKIP_NODE=1")
	root, err := filepath.EvalSymlinks(filepath.Dir(filepath.Dir(filepath.Dir(scriptPath(t, "lib.sh")))))
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(state, "wt", "slot-tools")
	newer := queueCopy(t, filepath.Join(state, "wt", "slot-tools-new"), true)
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	w := filepath.Join(tmp, "w")
	glog := filepath.Join(tmp, "steps.log")
	// The gate's steps run through GATE_STEP_WRAP; the link is switched between them.
	write(t, filepath.Join(w, "hack", "gate.sh"), `#!/usr/bin/env bash
"$GATE_STEP_WRAP" bash -c 'echo step one >> "$GLOG"' || exit $?
`+switchLink+` "$NEWER" "$LINK" || exit 1
"$GATE_STEP_WRAP" bash -c 'echo step two >> "$GLOG"' || exit $?
`, 0o755)
	mustRun(t, tmp, env, "git", "init", "-q", "-b", "main", w)
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed", "-m", "The test needs it.")
	genv := append(append([]string{}, env...), "GLOG="+glog, "NEWER="+newer, "LINK="+link)
	out, err := runIn(t, w, genv, "bash", scriptPath(t, "run-gate.sh"), "-t", "g-switch", "-b", "HEAD", "code")
	logb, _ := os.ReadFile(filepath.Join(state, "gates", "g-switch.log"))
	if err != nil {
		t.Errorf("the gate across a switch of the shared copy: %v\n%s\ngate log:\n%s", err, out, logb)
	}
	steps, _ := os.ReadFile(glog)
	if string(steps) != "step one\nstep two\n" {
		t.Errorf("the gate's steps ran %q, want both:\n%s\ngate log:\n%s", steps, out, logb)
	}
	// A job that starts from the old copy after the switch is refused: an exported SXIR_QUEUE_ACCEPTED admits only the
	// copy it names, and one that names another copy (here the new shared copy, or none) is no bypass.
	newReal, err := filepath.EvalSymlinks(newer)
	if err != nil {
		t.Fatal(err)
	}
	for _, accepted := range []string{"", newReal, "/elsewhere"} {
		o, err := runIn(t, w, append(genv, "SXIR_QUEUE_ACCEPTED="+accepted), "bash", scriptPath(t, "testslot.sh"), "true")
		if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(o, "differs from the shared copy") {
			t.Errorf("testslot.sh from the old copy after the switch, SXIR_QUEUE_ACCEPTED=%q: %v, want exit 2:\n%s", accepted, err, o)
		}
	}
}

// TestQueueScriptsRefuseADanglingSharedCopy checks that a shared copy wt/slot-tools that links to nothing admits
// no copy of the queue scripts: the refusal (status 2) says the link leads nowhere.
func TestQueueScriptsRefuseADanglingSharedCopy(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	if err := os.MkdirAll(filepath.Join(state, "wt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(state, "wt", "slot-tools-gone"), filepath.Join(state, "wt", "slot-tools")); err != nil {
		t.Fatal(err)
	}
	out, err := runIn(t, moduleRoot, env, "bash", scriptPath(t, "testslot.sh"), "true")
	if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(out, "a link to nothing") {
		t.Errorf("testslot.sh with a dangling shared copy: %v, want exit 2 naming a link to nothing:\n%s", err, out)
	}
	if runs, _ := filepath.Glob(filepath.Join(state, "runs", "*")); len(runs) != 0 {
		t.Errorf("testslot.sh with a dangling shared copy queued: %v", runs)
	}
}
