package archtest

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
// queues: testslot.sh exits with the message and leaves no queue record. The run is a go test of the engine package, which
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
	// lib.sh needs the state directory of the machine, which a CI runner does not export.
	state := t.TempDir()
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
		env := append(repoEnv(), "SXIR_AGENT_STATE="+state)
		out, err := runIn(t, moduleRoot, env, "bash", append([]string{"-c", script, "_", lib}, strings.Fields(c.command)...)...)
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

// TestBenchlockRefusesTheTagsOfOtherJobs checks that benchlock.sh refuses an owner tag that names the jobs of another
// kind: testslot.<pid>, the testslot.sh jobs that benchstop.sh stops.
func TestBenchlockRefusesTheTagsOfOtherJobs(t *testing.T) {
	needTools(t)
	env := scriptEnv(t, t.TempDir())
	for _, tag := range []string{"testslot.123", "testslot.x"} {
		out, err := runIn(t, ".", env, "bash", scriptPath(t, "benchlock.sh"), tag, "true")
		if ee := (*exec.ExitError)(nil); !errors.As(err, &ee) || ee.ExitCode() != 2 || !strings.Contains(out, "name the job otherwise") {
			t.Errorf("benchlock.sh %s: %v, want exit 2 refusing the tag:\n%s", tag, err, out)
		}
	}
}

// TestQueueStatusNamesWaitersThatDoNotPoll checks how queue-status.sh shows a pending job that would not take its
// release: a stopped one (ps state T) is named as stopped, one whose process ended, or whose pid now belongs to a
// process that started at another time, is stale and no pending job, and one that polls is listed without a note.
func TestQueueStatusNamesWaitersThatDoNotPoll(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := queueEnv(t, state)
	mem := filepath.Join(state, "mem")
	record := func(seq int, pid, start string) {
		write(t, filepath.Join(mem, "queue", "pending", fmt.Sprintf("%012d", seq)), fmt.Sprintf(
			"seq=%012d\npid=%s\nstart=%s\nscript=benchlock\ntag=t%d\nclass=light\nbytes=0\ncpu_min=2\ncpu_max=4\nqueued=%d\ncmd=true\n",
			seq, pid, start, seq, time.Now().Unix()), 0o644)
	}
	polling, pstart := liveJob(t)
	stopped, sstart := liveJob(t)
	pid, err := strconv.Atoi(stopped)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	record(1, polling, pstart)
	record(2, stopped, sstart)
	record(3, deadJob(t), "Mon Jan  1 00:00:00 2001")
	record(4, polling, "Mon Jan  1 00:00:00 2001")
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	if err == nil {
		t.Errorf("queue-status.sh exited 0 with stale records:\n%s", out)
	}
	for _, want := range []string{
		`(?m)^pending: 2$`,
		`(?m)^  000000000001 t1 pid ` + polling + `: light, 0\.0 GB, 2-4 threads, no earlier run, waited \d+s; $`,
		`(?m)^  000000000002 t2 pid ` + stopped + `: .*STOPPED by a signal$`,
		`(?m)^STALE: pending 000000000003 \(t3\): its job is gone$`,
		`(?m)^STALE: pending 000000000004 \(t4\): its job is gone$`,
	} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("queue-status.sh output does not match %q:\n%s", want, out)
		}
	}
}

// TestGateRunsFmtOutsideItsWrapper checks the fmt step of a gate with a step wrapper: it runs without the wrapper,
// so it waits for no queue, and it fails on a file that gofmt lists and on one that gofmt cannot read, which it
// does not list.
func TestGateRunsFmtOutsideItsWrapper(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	state := t.TempDir()
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		copyHackFile(t, w, f)
	}
	stubGateEnv(t, w)
	log := filepath.Join(state, "wrapper.log")
	// The wrapper notes the job's tag and fails it, which ends the gate at its first job.
	wrap := filepath.Join(state, "benchlock.sh")
	write(t, wrap, "#!/bin/sh\necho \"$1\" >> '"+log+"'\nexit 1\n", 0o755)
	affected := filepath.Join(state, "affected.sh")
	write(t, affected, "#!/bin/sh\n", 0o755)
	env := append(scriptEnv(t, state), "GATE_AFFECTED_CMD="+affected, "GATE_STEP_WRAP="+wrap, "GATE_STEP_TAG=t-gate")
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for _, c := range []struct {
		name, source, want, jobs string
	}{
		{"formatted", "package x\n", "fmt\texit 0", "t-gate.build\n"},
		{"misformatted", "package x\nfunc  f() {}\n", "fmt\texit 1", ""},
		{"unparsable", "package x\nfunc (\n", "fmt\texit 1", ""},
	} {
		write(t, filepath.Join(w, "x.go"), c.source, 0o644)
		mustRun(t, w, env, "git", "add", "x.go")
		if err := os.RemoveAll(log); err != nil {
			t.Fatal(err)
		}
		sum := filepath.Join(state, "sum")
		out, _ := runIn(t, w, env, "bash", "hack/gate.sh", "--base", "HEAD", "--summary", sum, "code")
		s, err := os.ReadFile(sum)
		if err != nil {
			t.Fatalf("%s: no summary: %v\n%s", c.name, err, out)
		}
		if !strings.Contains(string(s), c.want) {
			t.Errorf("%s: the summary lacks %q:\n%s\ngate output:\n%s", c.name, c.want, s, out)
		}
		jobs, err := os.ReadFile(log)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if string(jobs) != c.jobs {
			t.Errorf("%s: the wrapper ran the jobs %q, want %q\n%s", c.name, jobs, c.jobs, out)
		}
	}
}
