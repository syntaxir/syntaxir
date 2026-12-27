//go:build sxir_long

package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The time limits of the queue scripts (hack/memguard-lib.sh mg_deadline_begin): every job has a limit on the time
// it runs, its reruns included and its queue waits left out, and a job past it exits 77 and is never rerun.

// deadlineArgs is the command line of script for the command cmd (bash -c), with a tag for benchlock.sh.
func deadlineArgs(t *testing.T, script, cmd string) []string {
	args := []string{scriptPath(t, script)}
	if script == "benchlock.sh" {
		args = append(args, "d")
	}
	return append(args, "bash", "-c", cmd)
}

// exitCode is the exit status of a finished command, or -1 when it did not exit.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

var timeLimitLine = regexp.MustCompile(`FAILED: time limit (\S+) exceeded after (\d+)s of running \((\d+) attempts\); \S+`)

// lastLine is the last line of out that is not empty.
func lastLine(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	return lines[len(lines)-1]
}

// A job that runs past its time limit (SXIR_TIME_LIMIT) is stopped by its watch: QUIT first to its test binaries
// alone (the programs that memguard's -exec link runs), so that each prints its stacks while go test still runs,
// then TERM. It exits 77 with the reason as its last line and in events.log, is not rerun, and its stopped run adds
// no wall time to the history.
func TestQueueScriptsStopAJobAtItsTimeLimit(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	// The job runs a "test binary" through the -exec link, as go test does (GOFLAGS holds "-exec=LINK -p=N"); the
	// job's own shell stands in for go test.
	const cmd = `trap 'echo outer-quit' QUIT; echo run; link=${GOFLAGS##*-exec=}; link=${link%% *}; ` +
		`"$link" bash -c "trap 'echo got-quit; exit 3' QUIT; sleep 60 & wait"; sleep 60 & wait`
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1", "SXIR_TIME_LIMIT=3")
		begin := time.Now()
		out, err := runIn(t, ".", env, "bash", deadlineArgs(t, script, cmd)...)
		took := time.Since(begin)
		if code := exitCode(err); code != 77 {
			t.Fatalf("%s: exit %d (%v), want 77:\n%s", script, code, err, out)
		}
		if took > 20*time.Second {
			t.Errorf("%s: the job took %s past a limit of 3s", script, took)
		}
		m := timeLimitLine.FindStringSubmatch(lastLine(out))
		if m == nil || m[1] != "3s" || m[3] != "1" {
			t.Errorf("%s: the last line is %q, want the time limit of 3s after 1 attempt:\n%s", script, lastLine(out), out)
		}
		if !strings.Contains(out, "got-quit") {
			t.Errorf("%s: the test binary got no QUIT before it was stopped:\n%s", script, out)
		}
		if strings.Contains(out, "outer-quit") {
			t.Errorf("%s: a process of the job besides its test binary got QUIT:\n%s", script, out)
		}
		if n := len(regexp.MustCompile(`(?m)^run$`).FindAllString(out, -1)); n != 1 {
			t.Errorf("%s: the command ran %d times, want once (a job past its limit is never rerun):\n%s", script, n, out)
		}
		ev, _ := os.ReadFile(filepath.Join(mem, "events.log"))
		if !strings.Contains(string(ev), "FAILED: time limit 3s exceeded") {
			t.Errorf("%s: events.log does not record the time limit:\n%s", script, ev)
		}
		// Each signal of the stop is logged with its target: QUIT to the test binary alone, then TERM.
		sl, _ := os.ReadFile(filepath.Join(mem, "signals.log"))
		if !regexp.MustCompile(`sent SIGQUIT to pid \d+ \(a test binary of group \d+\): watch stop: time limit exceeded`).Match(sl) ||
			!regexp.MustCompile(`sent SIGTERM to pid \d+ \(a process of the job, group \d+\): watch stop: time limit exceeded`).Match(sl) {
			t.Errorf("%s: signals.log does not record the QUIT and TERM of the stop:\n%s", script, sl)
		}
		sum := sha1.Sum([]byte("bash -c " + cmd))
		if b, err := os.ReadFile(filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40])); err == nil && strings.Contains(string(b), "\nwall ") {
			t.Errorf("%s: the stopped run noted its wall time: %q", script, b)
		}
		if left := reservations(t, mem); len(left) != 0 {
			t.Errorf("%s: reservations stay after the job: %v", script, left)
		}
	}
}

// A job that its reservation stopped reruns with the run time it has left: the rerun is stopped once both runs
// together reach the limit, not after a limit of its own, and counts as the second attempt. The command's
// environment carries none of it (SXIR_TIME_RERUN is the wrapper's alone).
func TestQueueScriptsCarryTheRunTimeAcrossARerun(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	// Each attempt sleeps 5 s before it passes the first reservation (rerunSeedPeak), so that the first run takes
	// about 6 s of the limit of 12 s: carried, the time left stops the rerun 6 s in; renewed, it would at 12 s.
	const cmd = `echo "run carry=${SXIR_TIME_RERUN:-none}"; sleep 5; perl -e '$x = "a" x 300_000_000; sleep 1'; sleep 60`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40]), fmt.Sprintf("%d %s\ncpu 100/14\n", rerunSeedPeak, key), 0o644)
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=2", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1", "SXIR_TIME_LIMIT=12")
		begin := time.Now()
		out, err := runIn(t, ".", env, "bash", deadlineArgs(t, script, cmd)...)
		took := time.Since(begin)
		if code := exitCode(err); code != 77 {
			t.Fatalf("%s: exit %d (%v), want 77:\n%s", script, code, err, out)
		}
		rerunReported(t, script, "shared", out)
		if took > 17*time.Second {
			t.Errorf("%s: the rerun was stopped after %s: it did not carry the time left of the limit (12 s)", script, took)
		}
		m := timeLimitLine.FindStringSubmatch(lastLine(out))
		if m == nil || m[1] != "12s" || m[3] != "2" || atoi(m[2]) < 11 || atoi(m[2]) > 14 {
			t.Errorf("%s: the last line is %q, want the time limit of 12s after about 12s of running and 2 attempts:\n%s", script, lastLine(out), out)
		}
		if runs := regexp.MustCompile(`run carry=\S+`).FindAllString(out, -1); len(runs) != 2 || runs[0] != "run carry=none" || runs[1] != "run carry=none" {
			t.Errorf("%s: the runs saw %q, want two runs without SXIR_TIME_RERUN", script, runs)
		}
	}
}

// The time a rerun waits in the queue does not count toward its limit: a rerun that waits for a holder longer than
// its whole limit still runs, and passes.
func TestQueueScriptsDoNotCountARerunsQueueWait(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const cmd = `echo run; perl -e '$x = "a" x 300_000_000; sleep 1'`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		if err := os.MkdirAll(filepath.Join(reserveDir(mem), "holders"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(reserveDir(mem), "history"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40]), fmt.Sprintf("%d %s\ncpu 100/14\n", rerunSeedPeak, key), 0o644)
		// A holder of 1.4 GiB of the budget of 2 GiB for 14 s: the first run's reservation fits beside it, and the
		// rerun's, sized for the peak that stopped the first run, does not, so the rerun waits for the holder to end.
		holder := exec.Command("sleep", "14")
		if err := holder.Start(); err != nil {
			t.Fatal(err)
		}
		// Reaped as soon as it ends: a zombie would still answer kill -0, and its record would hold the budget.
		reaped := make(chan struct{})
		go func() { holder.Wait(); close(reaped) }()
		t.Cleanup(func() { holder.Process.Kill(); <-reaped })
		lstart, err := exec.Command("ps", "-o", "lstart=", "-p", fmt.Sprint(holder.Process.Pid)).Output()
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(reserveDir(mem), "holders", fmt.Sprint(holder.Process.Pid)),
			fmt.Sprintf("%d %d 2 fake heavy %s\n", holder.Process.Pid, 1503238553, strings.TrimSpace(string(lstart))), 0o644)
		env := append(scriptEnv(t, state), "SXIR_MEM_BUDGET_GB=2", "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1", "SXIR_TIME_LIMIT=8")
		begin := time.Now()
		out, err := runIn(t, ".", env, "bash", deadlineArgs(t, script, cmd)...)
		took := time.Since(begin)
		if err != nil {
			t.Fatalf("%s: the rerun failed after %s: %v\n%s", script, took, err, out)
		}
		rerunReported(t, script, "", out)
		if took < 12*time.Second {
			t.Errorf("%s: the job ended after %s: the rerun did not wait for the holder, so the test proves nothing:\n%s", script, took, out)
		}
		holder.Process.Kill()
		<-reaped
	}
}

// A rerun with no time left (SXIR_TIME_RERUN, as a wrapper passes it) fails with 77 without running its command,
// counts its attempt, and gives its admission back.
func TestQueueScriptsFailARerunWithNoTimeLeft(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		marker := filepath.Join(t.TempDir(), "ran")
		env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1", "SXIR_TIME_RERUN=0 5 2 20")
		out, err := runIn(t, ".", env, "bash", deadlineArgs(t, script, "touch "+marker)...)
		if code := exitCode(err); code != 77 {
			t.Fatalf("%s: exit %d (%v), want 77:\n%s", script, code, err, out)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("%s: the command ran with no time left", script)
		}
		m := timeLimitLine.FindStringSubmatch(lastLine(out))
		if m == nil || m[1] != "5s" || m[3] != "3" || atoi(m[2]) < 20 || atoi(m[2]) > 21 {
			t.Errorf("%s: the last line is %q, want the time limit of 5s after 20s of running and 3 attempts:\n%s", script, lastLine(out), out)
		}
		if left := reservations(t, mem); len(left) != 0 {
			t.Errorf("%s: reservations stay after the job: %v", script, left)
		}
		// The queue is free again: a job queued after it runs.
		env = append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1")
		if out, err := runIn(t, ".", env, "bash", deadlineArgs(t, script, "touch "+marker)...); err != nil {
			t.Errorf("%s: the next job: %v\n%s", script, err, out)
		}
	}
}

// A run that ends by itself adds its wall time, in whole seconds, to the wall line of its command's history (the
// last 10 runs), from which the plan takes the command's next time limit, and a new peak keeps the runs before.
// With SXIR_TIME_REPORT set, each run adds its run time to that file as well (the gate's summary reads it), and
// the command does not see the variable.
func TestQueueScriptsRecordTheWallTimeOfARun(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const cmd = `sleep 1; echo "report=${SXIR_TIME_REPORT:-none}"`
	key := "bash -c " + cmd
	sum := sha1.Sum([]byte(key))
	state := t.TempDir()
	mem := t.TempDir()
	report := filepath.Join(t.TempDir(), "ran")
	hist := filepath.Join(reserveDir(mem), "history", hex.EncodeToString(sum[:])[:40])
	// A peak of one byte: the run's peak replaces it, and the line of earlier runs stays.
	write(t, hist, fmt.Sprintf("1 %s\nclass light\nwall 7\n", key), 0o644)
	env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "TESTSLOT_N=1", "SXIR_TIME_REPORT="+report)
	out, err := runIn(t, ".", env, "bash", deadlineArgs(t, "testslot.sh", cmd)...)
	if err != nil {
		t.Fatalf("testslot.sh: %v\n%s", err, out)
	}
	if !strings.Contains(out, "report=none") {
		t.Errorf("the command saw SXIR_TIME_REPORT:\n%s", out)
	}
	b, _ := os.ReadFile(hist)
	if peak, ok := historyPeak(b); !ok || peak <= 1 {
		t.Errorf("the run's peak did not replace the history's: %q", b)
	}
	m := regexp.MustCompile(`(?m)^wall 7 (\d+)$`).FindStringSubmatch(string(b))
	if m == nil || atoi(m[1]) < 1 || atoi(m[1]) > 9 {
		t.Errorf("the history's wall line is not the earlier run and this one of 1 to 9 s: %q", b)
	}
	r, _ := os.ReadFile(report)
	if f := strings.Fields(string(r)); len(f) != 1 || m == nil || f[0] != m[1] {
		t.Errorf("the report holds %q, want the run time of the one run (%v)", r, m)
	}
}
