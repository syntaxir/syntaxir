//go:build darwin || linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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
		// MEMGUARD_TEST_NO_RSS=1 stands for a machine under memory pressure, whose ended binaries show a peak
		// resident size far below their footprint: none at all.
		if os.Getenv("MEMGUARD_TEST_NO_RSS") == "1" {
			residentPeak = func(*os.ProcessState) uint64 { return 0 }
		}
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

// checkLimit checks the GOMEMLIMIT that the hog printed for a share of share bytes of the planned peak
// (plannedPeak): the share less the binary's image (its file's size) and the go command's footprint, which
// is this test process, at most 512 MiB here (binaryLimit).
func checkLimit(t *testing.T, out string, share uint64) {
	t.Helper()
	m := regexp.MustCompile(`GOMEMLIMIT=(\d+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("the binary printed no GOMEMLIMIT:\n%s", out)
	}
	limit, _ := strconv.ParseUint(m[1], 10, 64)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(self)
	if err != nil {
		t.Fatal(err)
	}
	if limit > share-uint64(fi.Size()) || share-uint64(fi.Size())-limit > 512<<20 {
		t.Errorf("GOMEMLIMIT %d is not the share %d less the image %d and the go command (at most 512 MiB)", limit, share, fi.Size())
	}
}

// Within the budget, the binary runs to its end with its own status, and GOMEMLIMIT is the budget's
// share (SXIR_MEM_PROCS), or unset with SXIR_MEM_SOFT=0.
func TestExecRunsWithinTheBudget(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 64, "SXIR_MEM_PROCS=4")
	if r.status != 0 {
		t.Fatalf("status %d, want 0:\n%s", r.status, r.out)
	}
	checkLimit(t, r.out, plannedPeak(1<<30)/4)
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

// The peak that exec reports for a binary that ends between polls is its footprint, read before the binary is
// reaped, and not only its peak resident size, which leaves out the pages that the system compressed or swapped
// out: with no resident size at all (MEMGUARD_TEST_NO_RSS), the report still shows the 128 MiB the hog touched.
func TestExecReportsThePeakFootprintNotTheResidentSize(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only darwin keeps an ended binary's lifetime peak footprint until it is reaped")
	}
	r := execHog(t, t.TempDir(), "1", 128, "SXIR_MEM_REPORT=1", "SXIR_MEM_POLL_MS=60000", "MEMGUARD_TEST_NO_RSS=1")
	i := strings.Index(r.out, ": peak ")
	if r.status != 0 || i < 0 {
		t.Fatalf("status %d, output %q; want 0 and a peak report", r.status, r.out)
	}
	var peak float64
	fmt.Sscanf(r.out[i+len(": peak "):], "%g", &peak)
	if peak < 0.12 {
		t.Errorf("reported peak %.3f GB below the 128 MiB the hog touched, with no resident size to read", peak)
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
	w := memguard(t, dir, "0.25", nil, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(os.Getpid()))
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
	w := memguard(t, dir, "0.5", nil, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(os.Getpid()))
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
	w := memguard(t, dir, "1", []string{"SXIR_MEMGUARD_FAULT=footprint:3"}, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(os.Getpid()))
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

// A binary that is killed in the middle of a go build leaves nothing in the temporary directory:
// its TMPDIR, which holds the build cache and the go command's work directory, is a directory of
// its own that the guard removes when the binary ends.
func TestExecRemovesTheTempDirOfAKilledBinary(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	base := t.TempDir()
	seen := filepath.Join(t.TempDir(), "tmpdir")
	script := `echo "$TMPDIR" > "$0"
GOCACHE="$TMPDIR/sxir-gocache-1" GOFLAGS=-p=1 go build -a -o /dev/null fmt &
n=0
until [ -n "$(find "$TMPDIR/sxir-gocache-1" -type f 2>/dev/null | head -n 1)" ] || [ "$n" -ge 1200 ]; do sleep 0.05; n=$((n + 1)); done
kill -KILL $! $$`
	cmd := memguard(t, t.TempDir(), "8", []string{"TMPDIR=" + base}, "exec", "sh", "-c", script, seen)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, cmd, &out, time.Now())
	if r.status != 128+int(syscall.SIGKILL) {
		t.Fatalf("the killed binary: status %d, want %d:\n%s", r.status, 128+int(syscall.SIGKILL), r.out)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	dir := strings.TrimSpace(string(b))
	if filepath.Dir(dir) != base || !strings.HasPrefix(filepath.Base(dir), tmpPrefix) {
		t.Errorf("the binary's TMPDIR is %s, want a directory of its own in %s", dir, base)
	}
	// The go command's compilers may outlive it for a moment; give them time to fail.
	time.Sleep(500 * time.Millisecond)
	if ents, _ := os.ReadDir(base); len(ents) != 0 {
		var names []string
		for _, e := range ents {
			names = append(names, e.Name())
		}
		t.Errorf("the killed binary left %v in the temporary directory", names)
	}
}

// The temporary directories of guards that are gone are removed when a guard starts; those of a
// running guard, and those without an owner, stay.
func TestExecReapsStaleTempDirs(t *testing.T) {
	base := t.TempDir()
	gone := exec.Command("sleep", "30")
	if err := gone.Start(); err != nil {
		t.Fatal(err)
	}
	goneStart := startTime(gone.Process.Pid)
	gone.Process.Kill()
	gone.Wait()
	mk := func(name, owner string) string {
		d := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Join(d, "sxir-gocache-1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if owner != "" {
			if err := os.WriteFile(filepath.Join(d, ownerFile), []byte(owner), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	stale := mk(tmpPrefix+strconv.Itoa(gone.Process.Pid), fmt.Sprintf("%d %d\n", gone.Process.Pid, goneStart))
	reused := mk(tmpPrefix+"reused", fmt.Sprintf("%d %d\n", os.Getpid(), startTime(os.Getpid())+1))
	live := mk(tmpPrefix+"live", fmt.Sprintf("%d %d\n", os.Getpid(), startTime(os.Getpid())))
	unowned := mk(tmpPrefix+"unowned", "")
	cmd := memguard(t, t.TempDir(), "8", []string{"TMPDIR=" + base}, "exec", "true")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, c := range []struct {
		dir  string
		want bool
	}{{stale, false}, {reused, false}, {live, true}, {unowned, true}} {
		if _, err := os.Stat(c.dir); (err == nil) != c.want {
			t.Errorf("%s: present %v, want %v", filepath.Base(c.dir), err == nil, c.want)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(base, tmpPrefix+"[0-9]*")); len(m) != 0 {
		t.Errorf("left behind: %v", m)
	}
}

// A watch whose wrapper is killed stops the job, which would otherwise run on with no one to report
// to, and ends.
func TestWatchStopsTheJobOfAKilledWrapper(t *testing.T) {
	dir := t.TempDir()
	job := exec.Command("sleep", "60")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	defer job.Process.Kill()
	ended := make(chan error, 1)
	go func() { ended <- job.Wait() }()
	report := filepath.Join(dir, "report")
	self, _ := os.Executable()
	// The wrapper starts the watch and waits; the watch's pid goes to a file.
	wpid := filepath.Join(dir, "watch.pid")
	wrapper := exec.Command("sh", "-c", `"$0" watch "$1" "$2" $$ & echo $! > "$3"; wait`, self, strconv.Itoa(job.Process.Pid), report, wpid)
	wrapper.Env = memguard(t, dir, "8", []string{"SXIR_MEM_WATCH_MS=100"}).Env
	if err := wrapper.Start(); err != nil {
		t.Fatal(err)
	}
	var watch int
	for begin := time.Now(); watch == 0; time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(wpid); err == nil {
			watch, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if time.Since(begin) > 10*time.Second {
			wrapper.Process.Kill()
			t.Fatal("the watch did not start")
		}
	}
	time.Sleep(300 * time.Millisecond)
	wrapper.Process.Kill()
	wrapper.Wait()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the job still runs 10 s after its wrapper was killed")
	}
	for begin := time.Now(); syscall.Kill(watch, 0) == nil; time.Sleep(50 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			syscall.Kill(watch, syscall.SIGKILL)
			t.Fatal("the watch still runs after it stopped the job")
		}
	}
	if why, _ := os.ReadFile(report); !strings.Contains(string(why), "wrapper") {
		t.Errorf("report %q, want the reason that the wrapper is gone", why)
	}
}

// A watch whose wrapper is gone before it starts stops the job at once.
func TestWatchStopsTheJobOfAGoneWrapper(t *testing.T) {
	dir := t.TempDir()
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	job := exec.Command("sleep", "60")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	defer job.Process.Kill()
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "8", []string{"SXIR_MEM_WATCH_MS=100"}, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(gone.Process.Pid))
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	begin := time.Now()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	r := finish(t, w, &out, begin)
	job.Wait()
	if why, _ := os.ReadFile(report); r.status != 0 || !strings.Contains(string(why), "wrapper") || r.took > 10*time.Second {
		t.Fatalf("watch: status %d after %v, output %q, report %q", r.status, r.took, r.out, why)
	}
}

// A binary that passes the job's reservation (SXIR_MEM_CAP_GB) is stopped although the machine's
// budget holds it: the stop names the reservation, so that a wrapper can run its job alone.
func TestExecStopsABinaryOverItsReservation(t *testing.T) {
	dir := t.TempDir()
	r := execHog(t, dir, "1", 512, "SXIR_MEM_CAP_GB=0.25")
	if r.status != 1 || !strings.Contains(r.out, "memory reservation exceeded") || strings.Contains(r.out, "memory budget exceeded") {
		t.Fatalf("status %d, want 1 with the reservation reason:\n%s", r.status, r.out)
	}
	ev, _ := os.ReadFile(filepath.Join(dir, "events.log"))
	if !strings.Contains(string(ev), "memory reservation exceeded") {
		t.Errorf("events.log: %q", ev)
	}
}

// A share of the reservation that leaves no room for the binary itself is a reservation stop, not a plain failure:
// the wrapper reruns the job with more, so that a reservation planned too small grows instead of failing each run.
func TestExecStopsABinaryWhoseShareHasNoRoom(t *testing.T) {
	dir := t.TempDir()
	r := execHog(t, dir, "1", 8, "SXIR_MEM_CAP_GB=0.25", "SXIR_MEM_PROCS=64")
	if r.status != 1 || !strings.Contains(r.out, "memory reservation exceeded") || !strings.Contains(r.out, "does not leave room") {
		t.Fatalf("status %d, want 1 with the reservation reason and the missing room:\n%s", r.status, r.out)
	}
	ev, _ := os.ReadFile(filepath.Join(dir, "events.log"))
	if !strings.Contains(string(ev), "memory reservation exceeded") {
		t.Errorf("events.log does not hold the reservation stop, so the wrapper would not rerun: %q", ev)
	}
}

// Within its reservation a binary runs to its end, and GOMEMLIMIT is the reservation's share.
func TestExecRunsWithinItsReservation(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 64, "SXIR_MEM_CAP_GB=0.25", "SXIR_MEM_PROCS=2")
	if r.status != 0 {
		t.Fatalf("status %d, want 0:\n%s", r.status, r.out)
	}
	checkLimit(t, r.out, plannedPeak(1<<30/4)/2)
}

// The watch stops a job whose processes pass its reservation, when the machine has room, with the
// reservation as the reason.
func TestWatchStopsTheJobOverItsReservation(t *testing.T) {
	dir := t.TempDir()
	self, _ := os.Executable()
	job := exec.Command("sh", "-c", `"$0" & "$0"; wait`, self)
	job.Env = append(os.Environ(), "MEMGUARD_TEST_HOG=256", "MEMGUARD_TEST_HOLD=30s")
	job.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "report")
	w := memguard(t, dir, "4", []string{"SXIR_MEM_CAP_GB=0.25"}, "watch", strconv.Itoa(job.Process.Pid), report, strconv.Itoa(os.Getpid()))
	var out bytes.Buffer
	w.Stdout, w.Stderr = &out, &out
	begin := time.Now()
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	finish(t, w, &out, begin)
	job.Wait()
	why, _ := os.ReadFile(report)
	if !strings.Contains(string(why), "memory reservation exceeded") {
		t.Fatalf("watch report %q, want the reservation reason", why)
	}
}

// A reservation above the budget is refused: the guard never runs a job with more than the machine has.
func TestExecRefusesAReservationAboveTheBudget(t *testing.T) {
	r := execHog(t, t.TempDir(), "1", 8, "SXIR_MEM_CAP_GB=2")
	if r.status != 125 || !strings.Contains(r.out, "SXIR_MEM_CAP_GB") {
		t.Fatalf("status %d, want 125 naming SXIR_MEM_CAP_GB:\n%s", r.status, r.out)
	}
}

// softLimit takes the image and the go command out of the share, and fails when they do not fit in it.
func TestSoftLimit(t *testing.T) {
	const gib = 1 << 30
	if l, err := softLimit(gib, 20<<20, 50<<20); err != nil || l != gib-70<<20 {
		t.Errorf("softLimit(1 GiB, 20 MiB, 50 MiB) = %d, %v; want 1 GiB less 70 MiB", l, err)
	}
	if l, err := softLimit(gib, 0, 0); err != nil || l != gib {
		t.Errorf("softLimit without image or go command = %d, %v; want the share", l, err)
	}
	for _, c := range [][2]uint64{{gib, 0}, {0, gib}, {512 << 20, 512 << 20}, {gib - 10<<20, 10 << 20}} {
		if _, err := softLimit(gib, c[0], c[1]); err == nil {
			t.Errorf("softLimit(1 GiB, %d, %d) returned no error; the share leaves no room", c[0], c[1])
		}
	}
}

// plannedPeak inverts the margin of hack/memguard.sh plan, whose line it reads, and keeps at least half of a
// small reservation.
func TestPlannedPeak(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "memguard.sh"))
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("function margin(p) { return int(p * %d / %d) + %d * 2 ^ 20 }", marginNum, marginDen, marginAdd>>20)
	if !strings.Contains(string(b), want) {
		t.Errorf("hack/memguard.sh does not plan the margin %q that plannedPeak inverts", want)
	}
	const gib = 1 << 30
	for _, peak := range []uint64{4 * gib, 18 * gib, 33*gib + 12345} {
		res := peak*marginNum/marginDen + marginAdd
		if got := plannedPeak(res); got > peak || peak-got > marginNum {
			t.Errorf("plannedPeak of the reservation of a %d-byte peak = %d", peak, got)
		}
	}
	if got := plannedPeak(256 << 20); got != 128<<20 {
		t.Errorf("plannedPeak(256 MiB) = %d, want half of it", got)
	}
}
