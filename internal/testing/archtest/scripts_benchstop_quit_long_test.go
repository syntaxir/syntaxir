//go:build sxir_long

package archtest

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// benchstop.sh -q sends QUIT to the running test binaries of a job of the caller's own (the programs that memguard's
// -exec link runs), logged in signals.log with the target and the caller, and to nothing else: the job goes on, and
// its other processes get no QUIT. From another worktree it is refused, and a tag with no live job sends nothing.
func TestBenchstopQuitAsksAJobsBinariesForStacks(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		state := t.TempDir()
		mem := t.TempDir()
		ready := filepath.Join(t.TempDir(), "ready")
		env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1")
		// The job's shell stands in for go test, and runs one "test binary" through the -exec link.
		cmd := `trap 'echo outer-quit' QUIT; link=${GOFLAGS##*-exec=}; link=${link%% *}; ` +
			fmt.Sprintf(`"$link" bash -c "trap 'echo got-quit; kill \$!; exit 3' QUIT; : > %s; sleep 60 & wait"; echo binary-exit-$?`, ready)
		job := exec.Command("bash", deadlineArgs(t, script, cmd)...)
		job.Env = env
		var out bytes.Buffer
		job.Stdout, job.Stderr = &out, &out
		if err := job.Start(); err != nil {
			t.Fatal(err)
		}
		guard := time.AfterFunc(90*time.Second, func() {
			t.Errorf("%s: the job still ran 90 s after it started; killing it", script)
			_ = job.Process.Kill()
		})
		waitPath(t, script+": the job's test binary", ready, job)
		tag := "d"
		if script == "testslot.sh" {
			tag = "testslot." + strconv.Itoa(job.Process.Pid)
		}
		signals := func() string {
			b, _ := os.ReadFile(filepath.Join(mem, "signals.log"))
			return string(b)
		}

		elsewhere := t.TempDir()
		if o, err := runIn(t, elsewhere, env, "bash", scriptPath(t, "benchstop.sh"), "-q", tag); exitCode(err) != 3 || !strings.Contains(o, "--any") {
			t.Errorf("%s: benchstop.sh -q of another worktree's job: %v, want exit 3 naming --any:\n%s", script, err, o)
		}
		if s := signals(); s != "" {
			t.Errorf("%s: the refused benchstop.sh -q sent signals:\n%s", script, s)
		}
		if o, err := runIn(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "-q", "nosuch"); exitCode(err) != 1 {
			t.Errorf("%s: benchstop.sh -q of a tag with no job: %v, want exit 1:\n%s", script, err, o)
		}

		o := mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), "-q", tag)
		if !strings.Contains(o, "sent SIGQUIT to pid") {
			t.Errorf("%s: benchstop.sh -q printed no signal:\n%s", script, o)
		}
		code := waitExit(t, job)
		guard.Stop()
		got := out.String()
		if code != 0 || !strings.Contains(got, "got-quit") || !strings.Contains(got, "binary-exit-3") {
			t.Errorf("%s: exit %d, want the job to go on after its binary got QUIT:\n%s", script, code, got)
		}
		if strings.Contains(got, "outer-quit") {
			t.Errorf("%s: a process of the job besides its test binary got QUIT:\n%s", script, got)
		}
		re := regexp.MustCompile(`job=` + regexp.QuoteMeta(tag) + `\.\S+ sent SIGQUIT to pid \d+ \(test binary bash@\S+\): benchstop\.sh -q ` +
			regexp.QuoteMeta(tag) + ` from `)
		if s := signals(); len(re.FindAllString(s, -1)) != 1 || strings.Count(s, "\n") != 1 {
			t.Errorf("%s: signals.log, want the one QUIT of benchstop.sh -q:\n%s", script, s)
		}
	}
}

// benchstop.sh logs each TERM it sends, with its target and the caller.
func TestBenchstopLogsItsSignals(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := t.TempDir()
	env := append(scriptEnv(t, state), "SXIR_MEM_DIR="+mem, "BENCHLOCK_CLASS=shared", "TESTSLOT_N=1", "BENCHSTOP_WAIT=20")
	ready := filepath.Join(t.TempDir(), "ready")
	for _, script := range []string{"testslot.sh", "benchlock.sh"} {
		job := exec.Command("bash", deadlineArgs(t, script, fmt.Sprintf(`: > %s.%s; sleep 60 & wait`, ready, script))...)
		job.Env = env
		if err := job.Start(); err != nil {
			t.Fatal(err)
		}
		waitPath(t, script+": the job", ready+"."+script, job)
		tag, target := "d", `group \d+ \(the process group of the job d\)`
		if script == "testslot.sh" {
			tag = "testslot." + strconv.Itoa(job.Process.Pid)
			target = fmt.Sprintf(`pid %d \(the testslot\.sh of the job\)`, job.Process.Pid)
		}
		mustRun(t, ".", env, "bash", scriptPath(t, "benchstop.sh"), tag)
		if code := waitExit(t, job); code == 0 {
			t.Errorf("%s: the stopped job exited 0", script)
		}
		b, _ := os.ReadFile(filepath.Join(mem, "signals.log"))
		re := regexp.MustCompile(`job=` + regexp.QuoteMeta(tag) + ` sent SIGTERM to ` + target + `: benchstop\.sh ` + regexp.QuoteMeta(tag) + ` from `)
		if !re.Match(b) {
			t.Errorf("%s: signals.log has no TERM of benchstop.sh to %s:\n%s", script, target, b)
		}
	}
}
