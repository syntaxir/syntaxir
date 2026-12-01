//go:build darwin || linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test binary plays both parts: with MEMGUARD_TEST_MAIN=1 it is memguard, and with
// MEMGUARD_TEST_HOG=MB it is a test binary that allocates MB mebibytes at 512 MiB a second and
// then holds them for MEMGUARD_TEST_HOLD (default 0), printing GOMEMLIMIT first.
func TestMain(m *testing.M) {
	if os.Getenv("MEMGUARD_TEST_MAIN") == "1" {
		os.Unsetenv("MEMGUARD_TEST_MAIN")
		main()
		return
	}
	if mb := os.Getenv("MEMGUARD_TEST_HOG"); mb != "" {
		hog(mb)
		return
	}
	os.Exit(m.Run())
}

var kept [][]byte

func hog(mb string) {
	n, _ := strconv.Atoi(mb)
	fmt.Printf("GOMEMLIMIT=%s\n", os.Getenv("GOMEMLIMIT"))
	for i := 0; i < n/8; i++ {
		b := make([]byte, 8<<20)
		for j := 0; j < len(b); j += 4096 {
			b[j] = 1
		}
		kept = append(kept, b)
		time.Sleep(time.Second / 64)
	}
	if d, err := time.ParseDuration(os.Getenv("MEMGUARD_TEST_HOLD")); err == nil {
		time.Sleep(d)
	}
	os.Exit(0)
}

type run struct {
	out    string
	status int
	took   time.Duration
}

// memguard runs this binary as memguard with ARGS, budget GB and the ledger in dir.
func memguard(t *testing.T, dir string, budget string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "GOMEMLIMIT=")
	}), append([]string{"MEMGUARD_TEST_MAIN=1", "SXIR_MEM_DIR=" + dir, "SXIR_MEM_BUDGET_GB=" + budget, "SXIR_MEM_JOB=t"}, env...)...)
	return cmd
}

func finish(t *testing.T, cmd *exec.Cmd, out *bytes.Buffer, begin time.Time) run {
	t.Helper()
	err := cmd.Wait()
	r := run{out: out.String(), took: time.Since(begin)}
	if e := (*exec.ExitError)(nil); errors.As(err, &e) {
		r.status = e.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return r
}

// execHog runs a hog of mb MiB under memguard exec and waits for it.
func execHog(t *testing.T, dir, budget string, mb int, env ...string) run {
	t.Helper()
	self, _ := os.Executable()
	cmd := memguard(t, dir, budget, append(env, "MEMGUARD_TEST_HOG="+strconv.Itoa(mb)), "exec", self)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return finish(t, cmd, &out, begin)
}

// A binary whose footprint passes the budget is stopped with the reason, on its standard error and
// in events.log, and exits 1; the overshoot past the budget stays within what the hog allocates
// in a few polls.
func TestExecStopsABinaryOverTheBudget(t *testing.T) {
	dir := t.TempDir()
	r := execHog(t, dir, "0.25", 512)
	if r.status != 1 || !strings.Contains(r.out, "memory budget exceeded") || !strings.Contains(r.out, "SIGQUIT") {
		t.Fatalf("status %d, want 1 with the reason and the stacks:\n%s", r.status, r.out)
	}
	ev, _ := os.ReadFile(filepath.Join(dir, "events.log"))
	if !strings.Contains(string(ev), "job=t ") || !strings.Contains(string(ev), "memory budget exceeded") {
		t.Errorf("events.log: %q", ev)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "bins")); len(left) != 0 {
		t.Errorf("the ledger keeps %d entries after the binary ended", len(left))
	}
	var peak float64
	fmt.Sscanf(r.out[strings.Index(r.out, "exceeded: ")+len("exceeded: "):], "%g", &peak)
	if peak > 0.25+0.125 {
		t.Errorf("stopped at %.2f GB, more than 128 MiB past the 0.25 GB budget at 512 MiB/s", peak)
	}
}

// Within the budget, the binary runs to its end with its own status, and GOMEMLIMIT is the budget's
// share (SXIR_MEM_PROCS), or unset with SXIR_MEM_SOFT=0.
func TestExecRunsWithinTheBudget(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 64, "SXIR_MEM_PROCS=4")
	if r.status != 0 || !strings.Contains(r.out, "GOMEMLIMIT="+strconv.Itoa(1<<30/4)+"\n") {
		t.Fatalf("status %d, output %q; want 0 and GOMEMLIMIT of a quarter GiB", r.status, r.out)
	}
	r = execHog(t, t.TempDir(), "1", 8, "SXIR_MEM_SOFT=0")
	if r.status != 0 || !strings.Contains(r.out, "GOMEMLIMIT=\n") {
		t.Fatalf("SXIR_MEM_SOFT=0: status %d, output %q; want 0 and no GOMEMLIMIT", r.status, r.out)
	}
}

// With SXIR_MEM_REPORT=1 a binary that ends reports its peak, which the kernel keeps exactly, so
// a short hog's allocation shows however it falls between polls.
func TestExecReportsThePeak(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 128, "SXIR_MEM_REPORT=1", "SXIR_MEM_POLL_MS=60000")
	i := strings.Index(r.out, ": peak ")
	if r.status != 0 || i < 0 {
		t.Fatalf("status %d, output %q; want 0 and a peak report", r.status, r.out)
	}
	var peak float64
	fmt.Sscanf(r.out[i+len(": peak "):], "%g", &peak)
	if peak < 0.12 {
		t.Errorf("reported peak %.3f GB below the 128 MiB the hog touched", peak)
	}
}

// fakeEntry records an entry of kind with footprint fp, owned by this test process, as a fresh
// entry (it was written now and polls once a minute) or as a stale one (written long ago: a hung
// owner).
func fakeEntry(t *testing.T, dir, kind string, fp uint64, stale bool) string {
	t.Helper()
	e := entry{kind: kind, owner: os.Getpid(), ostart: startTime(os.Getpid()), fp: fp, at: time.Now().UnixMilli(), poll: 60000, job: "other", label: "fake"}
	if stale {
		e.at, e.poll = 1, 100
	}
	return writeEntry(t, dir, e)
}

func writeEntry(t *testing.T, dir string, e entry) string {
	t.Helper()
	p := filepath.Join(dir, "bins", strconv.Itoa(e.owner))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(e.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A binary starts only when the ledger leaves room for its reserve: it waits, says so, and starts
// once the room is there.
func TestExecWaitsForRoom(t *testing.T) {
	dir := t.TempDir()
	p := fakeEntry(t, dir, kindBin, 1<<30, false)
	self, _ := os.Executable()
	cmd := memguard(t, dir, "1", []string{"MEMGUARD_TEST_HOG=8"}, "exec", self, "-test.timeout=1m0s")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second)
	if s := out.String(); !strings.Contains(s, "waits for memory") || strings.Contains(s, "GOMEMLIMIT") {
		t.Fatalf("with the budget held by another binary: %q; want it to wait without starting", s)
	}
	os.Remove(p)
	r := finish(t, cmd, &out, begin)
	if r.status != 0 || !strings.Contains(r.out, "GOMEMLIMIT") || !strings.Contains(r.out, "-test.timeout is shorter") {
		t.Fatalf("after the room freed: status %d, output %q; want it to run with a shorter -test.timeout", r.status, r.out)
	}
}

func TestShortenTimeout(t *testing.T) {
	got, err := shortenTimeout([]string{"-test.v", "-test.timeout=10m0s"}, 90*time.Second)
	if err != nil || !slices.Equal(got, []string{"-test.v", "-test.timeout=8m30s"}) {
		t.Errorf("10m less 90s: %v, %v", got, err)
	}
	if got, err := shortenTimeout([]string{"-test.timeout=0s"}, time.Hour); err != nil || got[0] != "-test.timeout=0s" {
		t.Errorf("no timeout: %v, %v", got, err)
	}
	if _, err := shortenTimeout([]string{"-test.timeout=1m0s"}, time.Minute); err == nil || !strings.Contains(err.Error(), "-test.timeout") {
		t.Errorf("a wait as long as the timeout: %v, want an error naming the timeout", err)
	}
}

// Over the budget in sum, the largest entry that can act is stopped: a hog larger than the other
// binary is stopped, one smaller than it runs on (the larger one's guard stops that one), and one
// smaller than a hung guard's binary is stopped, since the hung guard cannot act.
func TestExecStopsTheLargest(t *testing.T) {
	dir := t.TempDir()
	fakeEntry(t, dir, kindBin, 200<<20, false)
	r := execHog(t, dir, "0.5", 448)
	if r.status != 1 || !strings.Contains(r.out, "the largest") {
		t.Fatalf("a hog larger than the other binary: status %d, want 1 as the largest:\n%s", r.status, r.out)
	}
	dir = t.TempDir()
	fakeEntry(t, dir, kindBin, 400<<20, false)
	r = execHog(t, dir, "0.5", 160)
	if r.status != 0 {
		t.Fatalf("a hog smaller than the other binary: status %d, want it to run on:\n%s", r.status, r.out)
	}
	dir = t.TempDir()
	fakeEntry(t, dir, kindBin, 400<<20, true)
	r = execHog(t, dir, "0.5", 256)
	if r.status != 1 || !strings.Contains(r.out, "the largest") {
		t.Fatalf("a hog smaller than a hung guard's binary: status %d, want 1 as the largest that can act:\n%s", r.status, r.out)
	}
}

// The rest of a job counts: a job entry and a binary together over the budget stop the binary when
// it is the larger, and a job entry alone keeps a second binary waiting only while a binary runs.
func TestExecCountsTheJobs(t *testing.T) {
	dir := t.TempDir()
	fakeEntry(t, dir, kindJob, 200<<20, false)
	r := execHog(t, dir, "0.5", 448)
	if r.status != 1 || !strings.Contains(r.out, "the guarded work of the machine") {
		t.Fatalf("a hog beside a job's 200 MiB in a 512 MiB budget: status %d, want 1:\n%s", r.status, r.out)
	}
	dir = t.TempDir()
	fakeEntry(t, dir, kindJob, 600<<20, false)
	r = execHog(t, dir, "0.5", 8)
	if r.status != 0 || strings.Contains(r.out, "waits for memory") {
		t.Fatalf("a small hog beside a job over the budget and no other binary: status %d, want it admitted:\n%s", r.status, r.out)
	}
}

// The binary's non-Go descendants count with it.
func TestExecCountsNonGoChildren(t *testing.T) {
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl is not installed")
	}
	cmd := memguard(t, t.TempDir(), "0.25", nil, "exec", "sh", "-c", `perl -e '$x = "a" x (400 << 20); sleep 30' & wait`)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, cmd, &out, begin)
	if r.status != 1 || !strings.Contains(r.out, "this test binary and its children") {
		t.Fatalf("a shell whose perl child holds 400 MiB under a 256 MiB budget: status %d:\n%s", r.status, r.out)
	}
	if r.took > 15*time.Second {
		t.Errorf("stopped after %v", r.took)
	}
}

// memguard fails closed: a guard that cannot read its own footprint does not start the binary, and
// one that cannot read its binary's footprint stops it.
func TestExecFailsClosedOnMeasurement(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 8, "SXIR_MEMGUARD_FAULT=footprint:0")
	if r.status != 125 || strings.Contains(r.out, "GOMEMLIMIT") || !strings.Contains(r.out, "does not run unguarded") {
		t.Fatalf("no footprint at the start: status %d, want 125 without running the binary:\n%s", r.status, r.out)
	}
	dir := t.TempDir()
	r = execHog(t, dir, "1", 8, "SXIR_MEMGUARD_FAULT=footprint:10", "MEMGUARD_TEST_HOLD=30s")
	if r.status != 1 || !strings.Contains(r.out, "cannot measure its test binary") {
		t.Fatalf("no footprint while it runs: status %d, want 1 with the reason:\n%s", r.status, r.out)
	}
	if r.took > 15*time.Second {
		t.Errorf("stopped after %v", r.took)
	}
	if ev, _ := os.ReadFile(filepath.Join(dir, "events.log")); !strings.Contains(string(ev), "cannot measure") {
		t.Errorf("events.log: %q", ev)
	}
}

// memguard fails closed: a guard that cannot write the ledger stops its binary.
func TestExecFailsClosedOnTheLedger(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only directory")
	}
	dir := t.TempDir()
	self, _ := os.Executable()
	cmd := memguard(t, dir, "1", []string{"MEMGUARD_TEST_HOG=8", "MEMGUARD_TEST_HOLD=30s"}, "exec", self)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	bins := filepath.Join(dir, "bins")
	if err := os.Chmod(bins, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(bins, 0o755)
	r := finish(t, cmd, &out, begin)
	if r.status != 1 || !strings.Contains(r.out, "the memory ledger failed") {
		t.Fatalf("a read-only ledger: status %d, want 1 with the reason:\n%s", r.status, r.out)
	}
}

// The ledger drops an entry whose owner is gone or whose pid names a later process, and a broken
// entry, which it logs.
func TestLedgerDropsDeadEntries(t *testing.T) {
	dir := t.TempDir()
	reused := writeEntry(t, dir, entry{kind: kindBin, owner: os.Getpid(), ostart: startTime(os.Getpid()) + 1, at: 1, label: "reused"})
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	gone := writeEntry(t, dir, entry{kind: kindBin, owner: dead.Process.Pid, ostart: 1, child: dead.Process.Pid, cstart: 1, label: "gone"})
	broken := filepath.Join(dir, "bins", "1")
	if err := os.WriteFile(broken, []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := execHog(t, dir, "1", 8); r.status != 0 {
		t.Fatalf("status %d:\n%s", r.status, r.out)
	}
	for _, p := range []string{reused, gone, broken} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still in the ledger", filepath.Base(p))
		}
	}
	if ev, _ := os.ReadFile(filepath.Join(dir, "events.log")); !strings.Contains(string(ev), "broken ledger entry") {
		t.Errorf("events.log: %q", ev)
	}
}

// A guard that is killed leaves its binary counted: the entry stays, measured by the others, until
// the binary ends, and when that binary is the largest of a sum over the budget another guard stops it.
func TestExecCountsAKilledGuardsBinary(t *testing.T) {
	dir := t.TempDir()
	self, _ := os.Executable()
	a := memguard(t, dir, "0.5", []string{"MEMGUARD_TEST_HOG=320", "MEMGUARD_TEST_HOLD=60s"}, "exec", self)
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	entryOf := func(owner int) (entry, bool) {
		b, err := os.ReadFile(filepath.Join(dir, "bins", strconv.Itoa(owner)))
		if err != nil {
			return entry{}, false
		}
		e, err := parseEntry(string(b))
		return e, err == nil
	}
	var e entry
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if got, ok := entryOf(a.Process.Pid); ok && got.fp >= 300<<20 {
			e = got
			break
		}
		if time.Since(begin) > 15*time.Second {
			a.Process.Kill()
			t.Fatal("the guard never measured its hog")
		}
	}
	a.Process.Kill()
	a.Wait()
	defer syscall.Kill(e.child, syscall.SIGKILL)
	if startTime(e.child) != e.cstart {
		t.Fatal("the hog ended with its guard")
	}
	r := execHog(t, dir, "0.5", 256)
	if r.status != 0 {
		t.Fatalf("the second guard: status %d, want it to run on and stop the larger orphan:\n%s", r.status, r.out)
	}
	for begin := time.Now(); startTime(e.child) == e.cstart; time.Sleep(50 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatal("the orphaned hog still runs")
		}
	}
	ev, _ := os.ReadFile(filepath.Join(dir, "events.log"))
	if !strings.Contains(string(ev), "of a guard that is gone") {
		t.Errorf("events.log: %q", ev)
	}
	if r := execHog(t, dir, "0.5", 8); r.status != 0 {
		t.Fatalf("status %d:\n%s", r.status, r.out)
	}
	if _, ok := entryOf(a.Process.Pid); ok {
		t.Error("the killed guard's entry is still in the ledger after its binary ended")
	}
}

// A binary started inside a guarded binary is counted with its parent: it runs directly, with its
// status, and has no entry of its own.
func TestExecNestedRunsDirectly(t *testing.T) {
	dir := t.TempDir()
	r := execHog(t, dir, "0.01", 8, activeEnv+"=1")
	if r.status != 0 || strings.Contains(r.out, "memguard") {
		t.Fatalf("nested: status %d, output %q; want it to run unguarded", r.status, r.out)
	}
}

// The watch stops the job's process group when the group passes the budget, with the reason in the
// report, and writes the peak.
func TestWatchStopsTheGroup(t *testing.T) {
	dir := t.TempDir()
	self, _ := os.Executable()
	job := exec.Command("sh", "-c", `"$0" & "$0"; wait`, self)
	job.Env = append(os.Environ(), "MEMGUARD_TEST_HOG=256", "MEMGUARD_TEST_HOLD=30s")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "0.25", nil, "watch", strconv.Itoa(job.Process.Pid), report)
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	begin := time.Now()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, w, &out, begin)
	job.Wait()
	why, _ := os.ReadFile(report)
	peak, _ := os.ReadFile(report + ".peak")
	if r.status != 0 || !strings.Contains(string(why), "memory budget exceeded") || len(peak) == 0 {
		t.Fatalf("watch: status %d, output %q, report %q, peak %q", r.status, r.out, why, peak)
	}
	if r.took > 20*time.Second {
		t.Errorf("the watch took %v to stop a job that passes the budget in a second", r.took)
	}
}

// The watch counts the job's part in the machine's sum: beside a hung guard's binary that it cannot
// stop, its job is the largest that can act, and it stops the job.
func TestWatchStopsTheLargestJob(t *testing.T) {
	dir := t.TempDir()
	fakeEntry(t, dir, kindBin, 300<<20, true)
	self, _ := os.Executable()
	job := exec.Command(self)
	job.Env = append(os.Environ(), "MEMGUARD_TEST_HOG=256", "MEMGUARD_TEST_HOLD=30s")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	defer job.Process.Kill()
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "0.5", nil, "watch", strconv.Itoa(job.Process.Pid), report)
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	begin := time.Now()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, w, &out, begin)
	job.Wait()
	why, _ := os.ReadFile(report)
	if r.status != 0 || !strings.Contains(string(why), "the largest") {
		t.Fatalf("watch: status %d, output %q, report %q", r.status, r.out, why)
	}
}

// The watch fails closed: when it cannot measure, it stops the job with the reason.
func TestWatchFailsClosed(t *testing.T) {
	dir := t.TempDir()
	job := exec.Command("sleep", "30")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	defer job.Process.Kill()
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "1", []string{"SXIR_MEMGUARD_FAULT=footprint:3"}, "watch", strconv.Itoa(job.Process.Pid), report)
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	begin := time.Now()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, w, &out, begin)
	job.Wait()
	why, _ := os.ReadFile(report)
	if r.status != 0 || !strings.Contains(string(why), "fail closed") || r.took > 15*time.Second {
		t.Fatalf("watch: status %d after %v, output %q, report %q", r.status, r.took, r.out, why)
	}
}

func TestTree(t *testing.T) {
	ps := []proc{{pid: 1, ppid: 0, pgid: 1}, {pid: 10, ppid: 1, pgid: 10}, {pid: 11, ppid: 10, pgid: 10},
		{pid: 12, ppid: 11, pgid: 12}, {pid: 20, ppid: 1, pgid: 10}, {pid: 30, ppid: 1, pgid: 30}}
	got := tree(ps, 10, 0)
	slices.Sort(got)
	if !slices.Equal(got, []int{10, 11, 12}) {
		t.Errorf("descendants of 10: %v", got)
	}
	got = tree(ps, 0, 10)
	slices.Sort(got)
	if !slices.Equal(got, []int{10, 11, 12, 20}) {
		t.Errorf("group 10 and its descendants: %v", got)
	}
}

// TestChildEnv checks that a test binary's go commands build and run one package at a time within the
// binary's share of the CPU budget, its GOMAXPROCS.
func TestChildEnv(t *testing.T) {
	got := childEnv([]string{"A=1", "GOFLAGS=-exec=/x/memguard-1-exec -p=3 -tags=t", "GOMAXPROCS=4", "SXIR_CPU_BUDGET=14"})
	want := []string{"A=1", "GOFLAGS=-exec=/x/memguard-1-exec -p=1 -tags=t", "GOMAXPROCS=4", "SXIR_CPU_BUDGET=4"}
	if !slices.Equal(got, want) {
		t.Errorf("childEnv = %q, want %q", got, want)
	}
}
