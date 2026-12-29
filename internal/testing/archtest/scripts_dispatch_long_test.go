//go:build sxir_long

package archtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// The run queue between its jobs and its dispatcher: a job writes a pending record and waits for its release
// (hack/memguard-lib.sh mg_q_wait), and the dispatcher reads, waits and releases through queue-status.sh,
// queue-watch.sh and release.sh.

// readFile returns the contents of a file, or "" when it is not there.
func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// TestQueuedJobWaitsForItsRelease checks that a job of either script starts only once it is released, although the
// machine is empty, that it holds no reservation while it waits, and that it leaves nothing in the queue.
func TestQueuedJobWaitsForItsRelease(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, c := range []struct {
		name, tag string
		args      []string
	}{
		{"testslot", "testslot", []string{scriptPath(t, "testslot.sh")}},
		{"benchlock shared", "s", []string{scriptPath(t, "benchlock.sh"), "s"}},
		{"benchlock exclusive", "x", []string{scriptPath(t, "benchlock.sh"), "x"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			mem := filepath.Join(state, "mem")
			env := queueEnv(t, state)
			if c.tag == "s" {
				env = append(env, "BENCHLOCK_CLASS=shared")
			}
			ran := filepath.Join(state, "ran")
			job := startScript(t, env, append(slices.Clone(c.args), "touch", ran)...)
			seq := waitPending(t, mem, 1)[0]
			time.Sleep(time.Second)
			if _, err := os.Stat(ran); err == nil {
				t.Fatal("the job ran without a release")
			}
			if held := reservations(t, mem); len(held) != 0 {
				t.Errorf("a waiting job holds reservations: %v", held)
			}
			rec := readFile(t, filepath.Join(mem, "queue", "pending", seq))
			for _, want := range []string{"seq=" + seq, "pid=" + strconv.Itoa(job.Process.Pid), "tag=" + c.tag, "cmd=touch " + ran} {
				if !slices.Contains(strings.Split(rec, "\n"), want) {
					t.Errorf("the pending record lacks the line %q:\n%s", want, rec)
				}
			}
			out := mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), "--why", "it is next", strings.TrimLeft(seq, "0"))
			if !strings.Contains(out, "released "+seq+" "+c.tag) {
				t.Errorf("release.sh: %s", out)
			}
			if code := waitExit(t, job); code != 0 {
				t.Errorf("the released job exited %d", code)
			}
			if _, err := os.Stat(ran); err != nil {
				t.Errorf("the released job did not run: %v", err)
			}
			for _, d := range []string{"pending", "running", "release", "refused"} {
				if left, _ := filepath.Glob(filepath.Join(mem, "queue", d, "[0-9]*")); len(left) != 0 {
					t.Errorf("the ended job leaves %v", left)
				}
			}
			if log := readFile(t, filepath.Join(state, "leader", "dispatch-log.md")); !strings.Contains(log, "release "+seq+" "+c.tag+": it is next\n") {
				t.Errorf("the dispatch log lacks the release and its reason: %q", log)
			}
		})
	}
}

// TestRefusedReleaseNeedsANewOne checks that a release which a safety check refuses is used up: the job stays pending
// with the reason and does not start by itself once there is room, only after another release.
func TestRefusedReleaseNeedsANewOne(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	pid, start := liveJob(t)
	hold(t, mem, pid, start, "0", "14", "heavy")
	ran := filepath.Join(state, "ran")
	job := startScript(t, env, scriptPath(t, "testslot.sh"), "touch", ran)
	seq := waitPending(t, mem, 1)[0]
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
	waitRefusal(t, mem, "the reservations hold 14 of the 14 CPU threads")
	if out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh")); !regexp.MustCompile(`refused \d+s ago: the reservations hold 14 of the 14`).MatchString(out) {
		t.Errorf("queue-status.sh does not show the refusal:\n%s", out)
	}
	if err := os.Remove(filepath.Join(reserveDir(mem), "holders", pid)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("the job started on the release that was refused")
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the job exited %d after its second release", code)
	}
}

// TestStandingReleaseStartsLightJobsOnly checks that the standing release starts light jobs on arrival and no other job,
// and that light jobs wait again once it is off.
func TestStandingReleaseStartsLightJobsOnly(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), "--standing", "light", "on")
	if code := waitExit(t, startScript(t, env, scriptPath(t, "testslot.sh"), "true")); code != 0 {
		t.Errorf("the light job exited %d under the standing release", code)
	}
	heavy := startScript(t, append(slices.Clone(env), "SXIR_MEM_CLASS=heavy"), scriptPath(t, "testslot.sh"), "true")
	seq := waitPending(t, mem, 1)[0]
	time.Sleep(time.Second)
	if !slices.Contains(pendingJobs(mem), seq) {
		t.Error("the standing release of light jobs started a heavy one")
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), "--standing", "light", "off", "--why", "drain")
	light := startScript(t, env, scriptPath(t, "testslot.sh"), "true")
	waitPending(t, mem, 2)
	time.Sleep(time.Second)
	if n := len(pendingJobs(mem)); n != 2 {
		t.Errorf("%d jobs are pending with the standing release off, want 2", n)
	}
	// One after the other: a heavy job without history reserves the whole budget, so beside it the light one is refused.
	for _, c := range []*exec.Cmd{heavy, light} {
		mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), pendingJobs(mem)[0])
		if code := waitExit(t, c); code != 0 {
			t.Errorf("a released job exited %d", code)
		}
	}
	if log := readFile(t, filepath.Join(state, "leader", "dispatch-log.md")); !strings.Contains(log, "standing release of light jobs off: drain\n") {
		t.Errorf("the dispatch log lacks the end of the standing release: %q", log)
	}
}

// TestReleaseRefusesWhatIsNotPending checks that release.sh releases none of the jobs named when one of them is not
// pending, that it rejects a call it does not know, and that it logs a decision that releases nothing.
func TestReleaseRefusesWhatIsNotPending(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	release := scriptPath(t, "release.sh")
	job := startScript(t, env, scriptPath(t, "testslot.sh"), "true")
	seq := waitPending(t, mem, 1)[0]
	out, err := runIn(t, ".", env, "bash", release, seq, "77")
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 || !strings.Contains(out, "not pending: 000000000077; nothing was released") {
		t.Errorf("release.sh with an unknown job: %v: %s", err, out)
	}
	for _, args := range [][]string{{}, {"x"}, {"--standing", "heavy", "on"}, {"--standing", "light", "maybe"}, {"--log", ""}, {"--log", "a", seq}, {"--why"},
		{"--threads", seq}, {"--threads", "0", seq}, {"--threads", "x", seq}, {"--threads", "4"}, {"--threads", "4", "--log", "a"}} {
		if out, err := runIn(t, ".", env, "bash", append([]string{release}, args...)...); err == nil || !strings.Contains(out, "usage:") {
			t.Errorf("release.sh %q: %v: %s", args, err, out)
		}
	}
	time.Sleep(500 * time.Millisecond)
	if !slices.Contains(pendingJobs(mem), seq) {
		t.Error("a refused call of release.sh released the job")
	}
	mustRun(t, ".", env, "bash", release, "--log", "skip "+seq+":\nits commit is superseded")
	if log := readFile(t, filepath.Join(state, "leader", "dispatch-log.md")); !strings.HasSuffix(log, " skip "+seq+": its commit is superseded\n") || strings.Count(log, "\n") != 1 {
		t.Errorf("the dispatch log %q, want the one decision on one line", log)
	}
	mustRun(t, ".", env, "bash", release, seq)
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the job exited %d", code)
	}
}

// TestReleaseLimitsTheThreadsOfAJob checks release.sh --threads: the job runs with that many threads and not with the
// free ones, the release and its limit are shown and logged, and a limit that does not suit one of the jobs releases none.
func TestReleaseLimitsTheThreadsOfAJob(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(queueEnv(t, state), "SXIR_MEM_CLASS=heavy")
	release := scriptPath(t, "release.sh")
	got := filepath.Join(state, "threads")
	job := startScript(t, env, scriptPath(t, "testslot.sh"), "sh", "-c", `echo "$SXIR_CPU_BUDGET" > "$1"`, "sh", got)
	seq := waitPending(t, mem, 1)[0]
	timed := startScript(t, env, scriptPath(t, "benchlock.sh"), "x", "true")
	timedSeq := waitPending(t, mem, 2)[1]
	// The record of a job whose library knows no limit.
	const old = "000000000090"
	pid, start := liveJob(t)
	write(t, filepath.Join(mem, "queue", "pending", old), fmt.Sprintf("seq=%s\npid=%s\nstart=%s\nclass=heavy\ncpu_min=2\ncpu_max=12\n", old, pid, start), 0o644)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--threads", "1", seq}, seq + " needs at least 2 threads; nothing was released"},
		{[]string{"--threads", "1", seq, timedSeq}, "release.sh: --threads 1: " + seq + " needs at least 2 threads; nothing was released\nrelease.sh: --threads 1: " + timedSeq + " runs alone (exclusive) and takes no limit of threads; nothing was released\n"},
		{[]string{"--threads", "3", old}, old + " runs an older hack/memguard-lib.sh, which reads no limit of threads; nothing was released"},
		{[]string{"--threads", "3", seq, timedSeq}, timedSeq + " runs alone (exclusive) and takes no limit of threads; nothing was released"},
	} {
		out, err := runIn(t, ".", env, "bash", append([]string{release}, c.args...)...)
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != 1 || !strings.Contains(out, c.want) {
			t.Errorf("release.sh %q: %v: %s", c.args, err, out)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(mem, "queue", "release", "*")); len(left) != 0 {
		t.Fatalf("a refused call of release.sh left %v", left)
	}
	mustRun(t, ".", env, "bash", release, "--why", "small", "--threads", "3", seq)
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the released job exited %d", code)
	}
	if n := strings.TrimSpace(readFile(t, got)); n != "3" {
		t.Errorf("the job ran with %q threads, want the 3 of its release", n)
	}
	if log := readFile(t, filepath.Join(state, "leader", "dispatch-log.md")); !strings.Contains(log, "release "+seq+" testslot with at most 3 threads: small\n") {
		t.Errorf("the dispatch log lacks the limit: %q", log)
	}
	mustRun(t, ".", env, "bash", release, timedSeq)
	if code := waitExit(t, timed); code != 0 {
		t.Errorf("the timed job exited %d", code)
	}
}

// TestQueueStatusShowsTheUsualRun checks what queue-status.sh says of a pending job's command: the medians of the runs
// in its history, or that it has none, and the limit of a release that the job has not read yet.
func TestQueueStatusShowsTheUsualRun(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	pid, start := liveJob(t)
	for seq, key := range map[string]string{"000000000001": "go test ./a", "000000000002": "go test ./b"} {
		write(t, filepath.Join(mem, "queue", "pending", seq), fmt.Sprintf("seq=%s\npid=%s\nstart=%s\ntag=j\nclass=heavy\nbytes=0\ncpu_min=2\ncpu_max=12\nkey=%s\nqueued=%d\n", seq, pid, start, key, time.Now().Unix()), 0o644)
	}
	write(t, filepath.Join(mem, "queue", "release", "000000000001"), "3\n", 0o644)
	write(t, filepath.Join(mem, "reserve", "history", historyName("go test ./a")), "100 go test ./a\nclass heavy\npeak 100/heavy\ncpu 150/12 230/4 900/12\nwall 60 80 4000\n", 0o644)
	out, _ := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
	for _, want := range []string{`000000000001 .*, 2-12 threads, usually 1m20s with 2\.3 threads busy, waited .*released with at most 3 threads`, `000000000002 .*, 2-12 threads, no earlier run, waited `} {
		if !regexp.MustCompile(want).MatchString(out) {
			t.Errorf("queue-status.sh lacks %q:\n%s", want, out)
		}
	}
}

// TestSignalledWaiterLeavesTheQueue checks that a pending job ended by a signal exits with 143 and leaves no record.
func TestSignalledWaiterLeavesTheQueue(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	for _, args := range [][]string{{scriptPath(t, "testslot.sh"), "true"}, {scriptPath(t, "benchlock.sh"), "x", "true"}} {
		state := t.TempDir()
		mem := filepath.Join(state, "mem")
		job := startScript(t, queueEnv(t, state), args...)
		waitPending(t, mem, 1)
		if err := job.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if code := waitExit(t, job); code != 143 {
			t.Errorf("%s: exit %d, want 143", filepath.Base(args[0]), code)
		}
		noQueueRecord(t, mem, job.Process.Pid)
	}
}

// TestQueueWatchReportsEachEvent checks the lines that wake the dispatcher, that an event between two watches is not
// lost, that nothing is reported twice, and that a second watch is turned away.
func TestQueueWatchReportsEachEvent(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(queueEnv(t, state), "SXIR_WATCH_POLL=0.1")
	watch := func(seconds string) string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, ".", env, "bash", scriptPath(t, "queue-watch.sh"), seconds))
	}
	ran := filepath.Join(state, "end")
	job := startScript(t, env, scriptPath(t, "benchlock.sh"), "a", "bash", "-c", `until [ -e "$1" ]; do sleep 0.05; done`, "_", ran)
	first := waitPending(t, mem, 1)[0]
	if got := watch("20"); got != "new "+first+" a" {
		t.Errorf("the first watch of a queue, with a job pending: %q", got)
	}
	if got := watch("0"); got != "quiet" {
		t.Errorf("the second watch reports it again: %q", got)
	}
	other := startScript(t, env, scriptPath(t, "benchlock.sh"), "b", "true")
	second := waitPending(t, mem, 2)[1]
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), first)
	for begin := time.Now(); slices.Contains(pendingJobs(mem), first); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the released job stays pending")
		}
	}
	got := strings.Split(watch("20"), "\n")
	slices.Sort(got)
	if want := []string{"new " + second + " b", "started " + first + " a"}; !slices.Equal(got, want) {
		t.Errorf("after a release and an arrival: %q, want %q", got, want)
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), second)
	if got := watch("20"); !strings.HasPrefix(got, "refused "+second+" ") {
		t.Errorf("a refused release: %q", got)
	}
	if err := os.WriteFile(ran, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the job exited %d", code)
	}
	if got := watch("20"); got != "ended "+first+" a" {
		t.Errorf("a job ended: %q", got)
	}
	if err := other.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitExit(t, other)
	if got := watch("20"); got != "gone "+second+" b" {
		t.Errorf("a pending job left: %q", got)
	}
	// The first of the two marks the dispatcher present once it has the lock: a second one started earlier could take
	// the lock itself, and turn the first away.
	present := filepath.Join(mem, "queue", "dispatcher")
	if err := os.Remove(present); err != nil {
		t.Fatal(err)
	}
	w := startScript(t, env, scriptPath(t, "queue-watch.sh"), "60")
	for begin := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(present); err == nil {
			break
		}
		if time.Since(begin) > 20*time.Second {
			t.Fatal("the first watch does not start")
		}
	}
	var ee *exec.ExitError
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-watch.sh"), "0")
	if !errors.As(err, &ee) || ee.ExitCode() != 3 || !strings.Contains(out, "another watch runs") {
		t.Errorf("a second watch: %v: %s", err, out)
	}
	_ = w.Process.Signal(syscall.SIGTERM)
	waitExit(t, w)
}

// TestQueueStatusShowsTheDispatcher checks the presence of the dispatcher in queue-status.sh: a queue whose dispatcher
// was not seen for 5 minutes is a problem only while jobs wait. The JSON holds the same queue.
func TestQueueStatusShowsTheDispatcher(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	status := func(args ...string) (string, error) {
		t.Helper()
		return runIn(t, ".", env, "bash", append([]string{scriptPath(t, "queue-status.sh")}, args...)...)
	}
	if out, err := status(); err != nil || !strings.Contains(out, "dispatcher: absent (never seen)") {
		t.Errorf("an empty queue without a dispatcher: %v\n%s", err, out)
	}
	job := startScript(t, env, scriptPath(t, "benchlock.sh"), "a", "true")
	seq := waitPending(t, mem, 1)[0]
	mustRun(t, ".", env, "bash", scriptPath(t, "queue-watch.sh"), "0")
	if out, err := status(); err != nil || !strings.Contains(out, "dispatcher: present") {
		t.Errorf("a queue with a dispatcher: %v\n%s", err, out)
	}
	old := time.Now().Add(-6 * time.Minute)
	if err := os.Chtimes(filepath.Join(mem, "queue", "dispatcher"), old, old); err != nil {
		t.Fatal(err)
	}
	if out, err := status(); err == nil || !strings.Contains(out, "DISPATCHER ABSENT") || !regexp.MustCompile(`dispatcher: absent \(seen 6m\d\ds ago\)`).MatchString(out) {
		t.Errorf("a job waits and the dispatcher was last seen 6 minutes ago: %v\n%s", err, out)
	}
	out, _ := status("--json")
	var q struct {
		Pending []struct{ Seq, Tag string } `json:"pending"`
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil || len(q.Pending) != 1 || q.Pending[0].Seq != seq || q.Pending[0].Tag != "a" {
		t.Errorf("queue-status.sh --json: %v, %+v\n%s", err, q, out)
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the job exited %d", code)
	}
}

// TestWaitingJobSaysThatNobodyReleasesIt checks the notice of a job that waits while the dispatcher is absent, in its
// own output and, for a timed job, in queue-status.sh with the command that releases it. A job that waits under a
// dispatcher says nothing of the kind.
func TestWaitingJobSaysThatNobodyReleasesIt(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	const notice = "NOBODY RELEASES THIS "
	for _, c := range []struct {
		name, class string
		seen        time.Duration // the age of the dispatcher's last sign, 0 for none
		window      bool
		want        string // the notice of the job, or empty for none
		status      string // the line of queue-status.sh on a timed job, or empty for none
	}{
		{"a timed job, no dispatcher", "exclusive", 0, false, "TIMED JOB (%s): the dispatcher is absent (never seen); ", "and the dispatcher is absent: "},
		{"a timed job, a dispatcher gone", "exclusive", 20*time.Minute + 30*time.Second, false, "TIMED JOB (%s): the dispatcher is absent (last seen 20 minutes ago); ", "and the dispatcher is absent: "},
		{"a timed job in a window, a dispatcher gone", "exclusive", 20 * time.Minute, true, "TIMED JOB (%s): ", "and the window is open and nothing runs: "},
		{"a timed job in a window, a dispatcher present", "exclusive", time.Second, true, "", "and the window is open and nothing runs: "},
		{"a timed job, a dispatcher present", "exclusive", time.Second, false, "", ""},
		{"a shared job, no dispatcher", "shared", 0, false, "job (%s): the dispatcher is absent (never seen); tell the leader, who starts one\n", ""},
		{"a shared job, a dispatcher present", "shared", time.Second, false, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			state := t.TempDir()
			mem := filepath.Join(state, "mem")
			env := append(queueEnv(t, state), "BENCHLOCK_CLASS="+c.class)
			if c.window {
				write(t, filepath.Join(state, "window"), "id=w owner=o start=1 until="+strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)+" reason=test\n", 0o644)
			}
			if c.seen != 0 {
				sign := filepath.Join(mem, "queue", "dispatcher")
				write(t, sign, "", 0o644)
				at := time.Now().Add(-c.seen)
				if err := os.Chtimes(sign, at, at); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(state, "log")
			job := startScript(t, env, "-c", `exec "$@" 2> "$0"`, log, scriptPath(t, "benchlock.sh"), "a", "true")
			seq := waitPending(t, mem, 1)[0]
			said := "waits for its release"
			if c.want != "" {
				said = notice
			}
			for begin := time.Now(); !strings.Contains(readFile(t, log), said) && time.Since(begin) < time.Minute; {
				time.Sleep(20 * time.Millisecond)
			}
			time.Sleep(time.Second) // no other notice follows
			got := readFile(t, log)
			if c.want == "" && strings.Contains(got, notice) {
				t.Errorf("the job says that nobody releases it:\n%s", got)
			}
			if c.want != "" && (strings.Count(got, notice) != 1 || !strings.Contains(got, notice+fmt.Sprintf(c.want, seq))) {
				t.Errorf("the job's output lacks one notice %q:\n%s", fmt.Sprintf(c.want, seq), got)
			}
			release := "release.sh --why TEXT " + seq
			if c.want != "" && strings.Contains(got, release) != (c.class == "exclusive") {
				t.Errorf("the command of the release belongs to a timed job only:\n%s", got)
			}
			out, err := runIn(t, ".", env, "bash", scriptPath(t, "queue-status.sh"))
			if c.status == "" && strings.Contains(out, "TIMED JOB WAITS") {
				t.Errorf("queue-status.sh reports a timed job:\n%s", out)
			}
			if c.status != "" && (err == nil || !strings.Contains(out, "TIMED JOB WAITS: "+seq+" a has no release after ") || !strings.Contains(out, c.status+release)) {
				t.Errorf("queue-status.sh does not report the timed job: %v\n%s", err, out)
			}
			mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
			if code := waitExit(t, job); code != 0 {
				t.Errorf("the job exited %d", code)
			}
		})
	}
}

// TestNoticeOfAnAbsentDispatcherRepeats checks when a waiting job looks for the dispatcher and speaks: at once, again
// after 10 minutes, and anew when a dispatcher came and went.
func TestNoticeOfAnAbsentDispatcherRepeats(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	mem := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mem, "queue"), 0o755); err != nil {
		t.Fatal(err)
	}
	const script = `set -euo pipefail
source "$1"
mg_plan_class=heavy mg_q_seq=000000000001
at() { SECONDS=$1; echo "$1 $(mg_q_unattended 2>&1 | grep -c NOBODY || true)"; SECONDS=$1; mg_q_unattended 2> /dev/null; }
at 0; at 30; at 61; at 590; at 660
touch "$SXIR_MEM_DIR/queue/dispatcher"; at 1300
touch -t 202001010000 "$SXIR_MEM_DIR/queue/dispatcher"; at 1330; at 1361; at 1500`
	out := mustRun(t, ".", append(inheritedEnv(), "SXIR_MEM_DIR="+mem), "bash", "-c", script, "bash", lib)
	if want := "0 1\n30 0\n61 0\n590 0\n660 1\n1300 0\n1330 0\n1361 1\n1500 0\n"; out != want {
		t.Errorf("the notices at each second:\n%s\nwant\n%s", out, want)
	}
}

// TestRefusedJobSaysThatNobodyReleasesIt checks the notice of a job that a safety check refused after its release: it
// waits for another release like a new job.
func TestRefusedJobSaysThatNobodyReleasesIt(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := queueEnv(t, state)
	pid, start := liveJob(t)
	hold(t, mem, pid, start, "0", "14", "heavy")
	sign := filepath.Join(mem, "queue", "dispatcher")
	write(t, sign, "", 0o644)
	log := filepath.Join(state, "log")
	job := startScript(t, env, "-c", `exec "$@" 2> "$0"`, log, scriptPath(t, "testslot.sh"), "true")
	seq := waitPending(t, mem, 1)[0]
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
	waitRefusal(t, mem, "the reservations hold 14 of the 14 CPU threads")
	old := time.Now().Add(-6 * time.Minute)
	if err := os.Chtimes(sign, old, old); err != nil {
		t.Fatal(err)
	}
	// The job looks for the dispatcher once a minute.
	for begin := time.Now(); !strings.Contains(readFile(t, log), "NOBODY RELEASES THIS job ("+seq+")"); time.Sleep(100 * time.Millisecond) {
		if time.Since(begin) > 3*time.Minute {
			t.Fatalf("the refused job does not say that nobody releases it:\n%s", readFile(t, log))
		}
	}
	_ = job.Process.Signal(syscall.SIGTERM)
	if code := waitExit(t, job); code != 143 {
		t.Errorf("the stopped job exited %d, want 143", code)
	}
}

// TestWaiterRestoresItsRecord checks that a pending job whose record was removed writes it again, so that it can be
// seen and released, and that a dispatcher in another time zone and locale takes no live job for a dead one.
func TestWaiterRestoresItsRecord(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	mem := filepath.Join(state, "mem")
	env := append(queueEnv(t, state), "TZ=Asia/Tokyo")
	job := startScript(t, env, scriptPath(t, "testslot.sh"), "true")
	seq := waitPending(t, mem, 1)[0]
	record := filepath.Join(mem, "queue", "pending", seq)
	want := readFile(t, record)
	for _, set := range [][]string{{"TZ=UTC"}, {"TZ=America/New_York", "LC_ALL=ja_JP.UTF-8"}} {
		out := mustRun(t, ".", append(slices.Clone(env), set...), "bash", scriptPath(t, "queue-watch.sh"), "0")
		if strings.Contains(out, "gone") || readFile(t, record) == "" {
			t.Errorf("a watch with %q took the live job for a dead one: %s", set, out)
		}
	}
	if err := os.Remove(record); err != nil {
		t.Fatal(err)
	}
	if got := waitPending(t, mem, 1); got[0] != seq || readFile(t, record) != want {
		t.Errorf("the record written again is %s %q, want %s %q", got[0], readFile(t, record), seq, want)
	}
	mustRun(t, ".", env, "bash", scriptPath(t, "release.sh"), seq)
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the job exited %d", code)
	}
}

// TestTimedJobTakesOverTheLockOfADeadOne checks that a timed job starts although the last one was killed and left
// benchlock/owner, its reservation and its records behind.
func TestTimedJobTakesOverTheLockOfADeadOne(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	state := t.TempDir()
	env := scriptEnv(t, state)
	crashHolder(t, env, state, "exclusive", "dead")
	owner := filepath.Join(state, "benchlock", "owner")
	if got := readFile(t, owner); !strings.HasPrefix(got, "dead ") {
		t.Fatalf("the killed job left the owner %q", got)
	}
	out, err := runIn(t, ".", env, "bash", scriptPath(t, "benchlock.sh"), "next", "cat", owner)
	if err != nil || !strings.Contains(out, "next ") {
		t.Errorf("the next timed job: %v: %s", err, out)
	}
}

// TestGuardedRunWithoutAgentStateHasNoQueue checks a guarded run on a machine without SXIR_AGENT_STATE (a CI runner):
// it registers nothing, waits for no release, and only the safety rules hold it back.
func TestGuardedRunWithoutAgentStateHasNoQueue(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, scriptsDeps...)
	needTools(t)
	mem := t.TempDir()
	env := slices.DeleteFunc(queueEnv(t, t.TempDir()), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_AGENT_STATE=") })
	env = append(env, "SXIR_MEM_DIR="+mem)
	pid, start := liveJob(t)
	hold(t, mem, pid, start, "0", "14", "heavy")
	ran := filepath.Join(t.TempDir(), "ran")
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatal(err)
	}
	job := startScript(t, env, "-c", `set -euo pipefail; source "$1"; mg_run probe touch "$2"`, "bash", lib, ran)
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(ran); err == nil {
		t.Error("the run started beside a job that holds every thread")
	}
	if left, _ := filepath.Glob(filepath.Join(mem, "queue", "*", "[0-9]*")); len(left) != 0 {
		t.Errorf("the run registered in a queue: %v", left)
	}
	if err := os.Remove(filepath.Join(reserveDir(mem), "holders", pid)); err != nil {
		t.Fatal(err)
	}
	if code := waitExit(t, job); code != 0 {
		t.Errorf("the run exited %d", code)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("the run never started: %v", err)
	}
}
