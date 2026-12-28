package archtest

import (
	"bytes"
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

// trimCache is a fake build cache and queue state for cache-trim.py, whose entries hold 1 MiB each.
type trimCache struct {
	t            *testing.T
	cache, state string
}

func newTrimCache(t *testing.T) *trimCache {
	t.Helper()
	c := &trimCache{t, t.TempDir(), t.TempDir()}
	write(t, filepath.Join(c.cache, "README"), "This directory holds cached build artifacts from the Go build system.\n", 0o644)
	return c
}

// entryName is the file name of the entry of id, two hexadecimal digits: the go command names an entry by
// 64 of them, whose first two name its directory, and by -a or -d.
func entryName(id string) string { return id + strings.Repeat("0", 62) + "-d" }

func (c *trimCache) path(id string) string { return filepath.Join(c.cache, id, entryName(id)) }

// add writes an entry that was last used age ago.
func (c *trimCache) add(id string, age time.Duration) {
	c.t.Helper()
	path := c.path(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	write(c.t, path, strings.Repeat("x", 1<<20), 0o644)
	c.age(path, age)
}

func (c *trimCache) age(path string, age time.Duration) {
	c.t.Helper()
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		c.t.Fatal(err)
	}
}

// record writes a file of the queue state, with its mtime age ago.
func (c *trimCache) record(name, content string, age time.Duration) {
	c.t.Helper()
	path := filepath.Join(c.state, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		c.t.Fatal(err)
	}
	write(c.t, path, content, 0o644)
	c.age(path, age)
}

// running writes the record of a running job of the queue, admitted age ago.
func (c *trimCache) running(seq, pid string, age time.Duration) {
	c.t.Helper()
	c.record("mem/queue/running/"+seq, "seq="+seq+"\npid="+pid+"\nadmitted="+strconv.FormatInt(time.Now().Add(-age).Unix(), 10)+"\n", 0)
}

// env is the environment of a trim of c: the ledger of its state, not the one of the job that runs the tests.
func (c *trimCache) env() []string {
	return append(repoEnv(), "SXIR_MEM_DIR="+filepath.Join(c.state, "mem"))
}

// trim runs script with a cap of mib MiB, after the hour since the last run, and returns the entries
// left, sorted.
func (c *trimCache) trim(script string, mib int) []string {
	c.t.Helper()
	if err := os.Remove(filepath.Join(c.cache, "sxir-trim.stamp")); err != nil && !os.IsNotExist(err) {
		c.t.Fatal(err)
	}
	return c.run(script, mib)
}

func (c *trimCache) run(script string, mib int) []string {
	c.t.Helper()
	env := append(c.env(), "SXIR_CACHE_CAP_GB="+strconv.FormatFloat(float64(mib)/1024, 'f', -1, 64))
	mustRun(c.t, c.cache, env, "python3", "-I", script, "--state", c.state, "--cache", c.cache)
	found, err := filepath.Glob(filepath.Join(c.cache, "??", "*-d"))
	if err != nil {
		c.t.Fatal(err)
	}
	for i, p := range found {
		found[i] = filepath.Base(p)[:2]
	}
	slices.Sort(found)
	return found
}

func (c *trimCache) log() string {
	b, _ := os.ReadFile(filepath.Join(c.state, "cache-trim.log"))
	return string(b)
}

func wantEntries(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("entries left %q, want %q", got, want)
	}
}

// TestCacheTrimCap checks that the oldest entries go until the cache is within the cap, and that the
// log says what was removed.
func TestCacheTrimCap(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	c := newTrimCache(t)
	for i := range 5 {
		c.add(fmt.Sprintf("%02d", i), time.Duration(10+i)*time.Hour)
	}
	wantEntries(t, c.trim(script, 100), "00", "01", "02", "03", "04")
	if c.log() != "" {
		t.Errorf("a run that removed nothing logged %q", c.log())
	}
	wantEntries(t, c.trim(script, 3), "00", "01", "02")
	if !strings.Contains(c.log(), "removed 2 entries") {
		t.Errorf("log %q does not say that 2 entries were removed", c.log())
	}
}

// TestCacheTrimKeepsRecentUses checks that no cap removes an entry used in the last 6 hours, whose
// mtime may be an hour older than its use, and that dropping that limit would.
func TestCacheTrimKeepsRecentUses(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	c := newTrimCache(t)
	add := func() {
		c.add("aa", time.Minute)
		c.add("bb", 6*time.Hour+30*time.Minute)
		c.add("cc", 8*time.Hour)
	}
	add()
	wantEntries(t, c.trim(script, 1), "aa", "bb")
	if !strings.Contains(c.log(), "over the cap") {
		t.Errorf("log %q does not say that the cache stays over the cap", c.log())
	}

	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	const limit = "keep_from = now - (0 if short else KEEP_USED) - MTIME_STEP"
	if !strings.Contains(string(b), limit) {
		t.Fatalf("the script has no %q to drop", limit)
	}
	mutant := filepath.Join(t.TempDir(), "cache-trim.py")
	write(t, mutant, strings.Replace(string(b), limit, "keep_from = now", 1), 0o755)
	add()
	if got := c.trim(mutant, 1); slices.Contains(got, "bb") {
		t.Errorf("without the limit of the last 6 hours %q is left: the check above does not see the limit", got)
	}
}

// mutant is a copy of script with old, which it holds once, replaced by new.
func mutant(t *testing.T, script, old, new string) string {
	t.Helper()
	b, err := os.ReadFile(script)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), old); n != 1 {
		t.Fatalf("the script has %q %d times, want once", old, n)
	}
	path := filepath.Join(t.TempDir(), "cache-trim.py")
	write(t, path, strings.Replace(string(b), old, new, 1), 0o755)
	return path
}

// TestCacheTrimKeepsWhatRunningJobsUse checks that an entry used since the oldest running job of the
// queue started stays, however long the job has run, and that without that limit it would go. A record of
// a job that no longer runs, or one that is queued, keeps nothing.
func TestCacheTrimKeepsWhatRunningJobsUse(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	without := mutant(t, script, "job = oldest_job(state)", "job = None")
	me := strconv.Itoa(os.Getpid())
	// The cap takes one entry of the two. Both are older than the limit of the last 6 hours, and aa is
	// the older one.
	entries := func() *trimCache {
		c := newTrimCache(t)
		c.add("aa", 19*time.Hour)
		c.add("bb", 8*time.Hour)
		return c
	}
	t.Run("running jobs", func(t *testing.T) {
		c := entries()
		c.running("000000000001", me, 20*time.Hour)
		// A younger job beside it: the oldest one counts.
		c.running("000000000002", me, 8*time.Hour)
		wantEntries(t, c.trim(script, 1), "aa", "bb")
		if !strings.Contains(c.log(), "over the cap") {
			t.Errorf("log %q does not say that the cache stays over the cap", c.log())
		}
		if got := c.trim(without, 1); slices.Contains(got, "aa") {
			t.Errorf("without the limit of the running jobs %q is left: the check above does not see the limit", got)
		}
	})
	t.Run("a holder of a reservation without a record in the queue", func(t *testing.T) {
		c := entries()
		c.record("mem/reserve/times/"+me, strconv.FormatInt(time.Now().Add(-20*time.Hour).Unix(), 10)+" 0 start\n", 0)
		wantEntries(t, c.trim(script, 1), "aa", "bb")
	})
	t.Run("no running job", func(t *testing.T) {
		c := entries()
		c.record("mem/reserve/times/999999999", strconv.FormatInt(time.Now().Add(-20*time.Hour).Unix(), 10)+" 0 start\n", 0)
		c.running("000000000001", "999999999", 20*time.Hour)
		c.record("mem/queue/pending/000000000002", "pid="+me+"\n", 20*time.Hour)
		wantEntries(t, c.trim(script, 1), "bb")
	})
}

// TestCacheTrimMakesRoomOnAShortDisk checks that a run on a disk with less free than twice the floor goes below the
// cap, by the bytes missing, that it takes entries of the last 6 hours but none that a running job may use, and that
// it runs again after 10 minutes.
func TestCacheTrimMakesRoomOnAShortDisk(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	// short trims c, 3 MiB under a cap of 1 GiB, on a disk that is mib MiB short.
	short := func(c *trimCache, mib int) {
		c.t.Helper()
		code := `import importlib.util, sys
script, cache, state, mib = sys.argv[1:]
spec = importlib.util.spec_from_file_location("trim", script)
t = importlib.util.module_from_spec(spec)
spec.loader.exec_module(t)
class Disk:
    f_frsize = 1
    f_bavail = 2 * t.GIB - (int(mib) << 20)
t.os.statvfs = lambda path: Disk
t.trim(cache, state, t.GIB, t.GIB)
`
		mustRun(c.t, c.cache, append(c.env(), "PYTHONDONTWRITEBYTECODE=1"), "python3", "-I", "-c", code, script, c.cache, c.state, strconv.Itoa(mib))
	}
	left := func(c *trimCache) []string {
		found, err := filepath.Glob(filepath.Join(c.cache, "??", "*-d"))
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range found {
			found[i] = filepath.Base(p)[:2]
		}
		slices.Sort(found)
		return found
	}
	entries := func() *trimCache {
		c := newTrimCache(t)
		c.add("aa", 5*time.Hour)
		c.add("bb", 4*time.Hour)
		c.add("cc", 3*time.Hour)
		return c
	}

	c := entries()
	short(c, 0)
	wantEntries(t, left(c), "aa", "bb", "cc")
	stamp := filepath.Join(c.cache, "sxir-trim.stamp")
	short(c, 1)
	wantEntries(t, left(c), "aa", "bb", "cc") // it ran just now
	c.age(stamp, 11*time.Minute)
	short(c, 0)
	wantEntries(t, left(c), "aa", "bb", "cc")
	short(c, 1)
	wantEntries(t, left(c), "bb", "cc")
	if !strings.Contains(c.log(), "the disk is 0.0 GiB short") {
		t.Errorf("log %q does not say that the disk is short", c.log())
	}

	c = entries()
	c.running("000000000001", strconv.Itoa(os.Getpid()), 210*time.Minute) // it may use what was used since 4.5 hours ago
	short(c, 100)
	wantEntries(t, left(c), "bb", "cc")
}

// TestCacheTrimRemovesOnlyCacheEntries checks that nothing goes from a directory that is not a build
// cache, and that in a cache only files named as entries do, none of them behind a symbolic link.
func TestCacheTrimRemovesOnlyCacheEntries(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	c := newTrimCache(t)
	outside := t.TempDir()
	kept := []string{
		filepath.Join(outside, entryName("cd")),
		filepath.Join(outside, entryName("ef")),
		filepath.Join(c.cache, "ab", "project-d"),
		filepath.Join(c.cache, "ab", entryName("12")), // of another directory
		filepath.Join(c.cache, "project", entryName("ab")),
	}
	for _, p := range kept {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, p, strings.Repeat("x", 1<<20), 0o644)
		c.age(p, 30*time.Hour)
	}
	c.add("ab", 30*time.Hour)
	if err := os.Symlink(outside, filepath.Join(c.cache, "cd")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(c.cache, "ef"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, entryName("ef")), c.path("ef")); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		for _, p := range kept {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("%s is gone: %v", p, err)
			}
		}
	}
	// A cap of one byte.
	env := append(c.env(), "SXIR_CACHE_CAP_GB=1e-9")
	args := []string{"-I", script, "--state", c.state, "--cache", c.cache}
	mustRun(t, c.cache, env, "python3", args...)
	check()
	if _, err := os.Stat(c.path("ab")); !os.IsNotExist(err) {
		t.Errorf("the entry of the cache is left (%v); log %q", err, c.log())
	}

	c.add("ab", 30*time.Hour)
	for _, name := range []string{"README", "sxir-trim.stamp", "sxir-trim.lock"} {
		if err := os.Remove(filepath.Join(c.cache, name)); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runIn(t, c.cache, env, "python3", args...)
	if !isExit(err, 1) || !strings.Contains(out, "not a Go build cache") {
		t.Errorf("a directory without the README of a cache: %v %q, want a refusal", err, out)
	}
	check()
	if _, err := os.Stat(c.path("ab")); err != nil {
		t.Errorf("an entry is gone from a directory that is not a cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c.cache, "sxir-trim.lock")); !os.IsNotExist(err) {
		t.Errorf("a refused directory was written to (%v)", err)
	}
}

// trimDriver imports cache-trim.py, changes what a run meets as the Python in body does, and trims the
// cache to one byte.
func (c *trimCache) trimDriver(script, body string) string {
	c.t.Helper()
	code := `import importlib.util, os, sys
script, cache, state = sys.argv[1:]
spec = importlib.util.spec_from_file_location("trim", script)
t = importlib.util.module_from_spec(spec)
spec.loader.exec_module(t)
def timed_run_begins():
    os.makedirs(os.path.join(state, "benchlock"), exist_ok=True)
    with open(os.path.join(state, "benchlock", "owner"), "w") as f:
        f.write("tag %d" % os.getpid())
` + body + `
t.trim(cache, state, 1)
`
	return mustRun(c.t, c.cache, append(c.env(), "PYTHONDONTWRITEBYTECODE=1"), "python3", "-I", "-c", code, script, c.cache, c.state)
}

// TestCacheTrimKeepsAnEntryUsedAfterTheScan checks that an entry that a build uses between the scan and
// its removal stays.
func TestCacheTrimKeepsAnEntryUsedAfterTheScan(t *testing.T) {
	c := newTrimCache(t)
	c.add("aa", 30*time.Hour)
	c.add("bb", 20*time.Hour)
	c.trimDriver(scriptPath(t, "cache-trim.py"), `
scan = t.entries
def used_after_the_scan(*args):
    found = scan(*args)
    os.utime(os.path.join(cache, "aa", "aa" + "0" * 62 + "-d"))
    return found
t.entries = used_after_the_scan
`)
	wantEntries(t, c.run(scriptPath(t, "cache-trim.py"), 1<<20), "aa")
}

// TestCacheTrimStopsForATimedRun checks that a timed run that begins during the scan, or between two
// removals, stops the run, which leaves the hour open for a later one.
func TestCacheTrimStopsForATimedRun(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	for name, body := range map[string]string{
		"during the scan": `
scandir = os.scandir
def scan(path):
    timed_run_begins()
    return scandir(path)
t.os.scandir = scan
found = t.entries(cache, state)
assert found is None, "the scan went on: %r" % (found,)
`,
		"between removals": `
remove = t.remove
def remove_then_timed_run(*args):
    removed = remove(*args)
    timed_run_begins()
    return removed
t.remove = remove_then_timed_run
`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newTrimCache(t)
			c.add("aa", 30*time.Hour)
			c.add("bb", 20*time.Hour)
			c.trimDriver(script, body)
			if _, err := os.Stat(filepath.Join(c.cache, "sxir-trim.stamp")); !os.IsNotExist(err) {
				t.Errorf("a stopped run counts as the run of the hour (%v)", err)
			}
			if _, err := os.Stat(c.path("bb")); err != nil {
				t.Errorf("an entry went during a timed run: %v", err)
			}
			if name == "between removals" && !strings.Contains(c.log(), "removed 1 entries") {
				t.Errorf("log %q does not say what was removed before the stop", c.log())
			}
		})
	}
}

// TestCacheTrimGoesOnPastAnEntryItCannotRemove checks that an entry that cannot be removed is logged, the
// others go and the run says what it did.
func TestCacheTrimGoesOnPastAnEntryItCannotRemove(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root removes a file from a directory it cannot write")
	}
	c := newTrimCache(t)
	stuck := c.path("aa") // an executable entry, a directory
	if err := os.MkdirAll(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(stuck, "prog"), "x", 0o755)
	if err := os.Chmod(stuck, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o755) })
	c.age(stuck, 30*time.Hour)
	c.add("bb", 20*time.Hour)
	env := append(c.env(), "SXIR_CACHE_CAP_GB=1e-9")
	mustRun(t, c.cache, env, "python3", "-I", scriptPath(t, "cache-trim.py"), "--state", c.state, "--cache", c.cache)
	if _, err := os.Stat(c.path("bb")); !os.IsNotExist(err) {
		t.Errorf("the entry after the stuck one is left (%v)", err)
	}
	for _, want := range []string{"cannot remove " + stuck, "removed 1 entries", "1 entries could not be removed"} {
		if !strings.Contains(c.log(), want) {
			t.Errorf("log %q does not say %q", c.log(), want)
		}
	}
}

// TestCacheTrimRunsAloneHourlyAndNotBesideATimedRun checks the lock, the hour between runs, and that a
// timed run or a measurement window keeps it off.
func TestCacheTrimRunsAloneHourlyAndNotBesideATimedRun(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	c := newTrimCache(t)
	c.add("aa", 9*time.Hour)
	c.add("bb", 10*time.Hour)

	lock, err := os.OpenFile(filepath.Join(c.cache, "sxir-trim.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	wantEntries(t, c.trim(script, 1), "aa", "bb")
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}

	c.record("benchlock/owner", "tag "+strconv.Itoa(os.Getpid()), 0)
	wantEntries(t, c.trim(script, 1), "aa", "bb")
	if err := os.Remove(filepath.Join(c.state, "benchlock", "owner")); err != nil {
		t.Fatal(err)
	}
	c.record("window", fmt.Sprintf("id=w owner=o until=%d reason=r\n", time.Now().Add(time.Hour).Unix()), 0)
	wantEntries(t, c.trim(script, 1), "aa", "bb")
	if err := os.Remove(filepath.Join(c.state, "window")); err != nil {
		t.Fatal(err)
	}

	wantEntries(t, c.trim(script, 1), "aa")
	c.add("bb", 10*time.Hour)
	wantEntries(t, c.run(script, 1), "aa", "bb")
}

// TestAShortDiskStartsNoJob checks that a job released while the disk has less free than SXIR_DISK_FLOOR_GB does not
// start, says why, starts the trim of the build cache and repeats it after its one release was refused, and starts when it
// is released with room; and that queue-status.sh and queue-watch.sh report it.
func TestAShortDiskStartsNoJob(t *testing.T) {
	c := newTrimCache(t)
	// A df that reports 59 GiB free until the file room exists, and 60 GiB then.
	bin, room := t.TempDir(), filepath.Join(t.TempDir(), "room")
	write(t, filepath.Join(bin, "df"), `#!/bin/sh
free=$((60 * 1048576 - 1)); [ ! -e "`+room+`" ] || free=$((60 * 1048576))
echo "Filesystem 1024-blocks Used Available Capacity Mounted on"
echo "/dev/disk1 971298980 1 $free 99% /a mount point"
`, 0o755)
	env := append(queueEnv(t, c.state), "GOCACHE="+c.cache, "SXIR_CACHE_CAP_GB=1", "SXIR_DISK_FLOOR_GB=060",
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	why := "the disk of " + filepath.Join(c.state, "mem") + " has 59 GiB free, less than the 60 GiB that a job needs to start (SXIR_DISK_FLOOR_GB)"
	ran := filepath.Join(t.TempDir(), "ran")
	job := exec.Command("bash", scriptPath(t, "testslot.sh"), "touch", ran)
	var out bytes.Buffer
	job.Env, job.Dir, job.Stdout, job.Stderr = env, c.state, &out, &out
	if err := job.Start(); err != nil {
		t.Fatal(err)
	}
	wait := func(what string, done func() bool) {
		t.Helper()
		for begin := time.Now(); !done(); time.Sleep(50 * time.Millisecond) {
			if time.Since(begin) > 60*time.Second {
				t.Fatalf("no %s within a minute", what)
			}
		}
	}
	mem := filepath.Join(c.state, "mem")
	seq := waitPending(t, mem, 1)[0]
	if got := mustRun(t, c.state, env, scriptPath(t, "queue-watch.sh"), "20"); !strings.Contains(got, "disk short: "+why) {
		t.Errorf("queue-watch.sh does not report the short disk: %q", got)
	}
	mustRun(t, c.state, env, scriptPath(t, "release.sh"), seq)
	wait("refusal", func() bool {
		found, _ := filepath.Glob(filepath.Join(c.state, "mem", "queue", "refused", "[0-9]*"))
		if len(found) == 0 {
			return false
		}
		b, _ := os.ReadFile(found[0])
		return strings.Contains(string(b), why)
	})
	status, err := runIn(t, c.state, env, scriptPath(t, "queue-status.sh"))
	if !isExit(err, 1) || !strings.Contains(status, "DISK: no job starts: "+why) {
		t.Errorf("queue-status.sh: %v, want exit 1 and the reason in\n%s", err, status)
	}
	// Of the trims that run, one comes from the start of testslot.sh and one from the refusal: the third is a repetition.
	for range 3 {
		stamp := filepath.Join(c.cache, "sxir-trim.stamp")
		wait("trim", func() bool {
			_, err := os.Stat(stamp)
			return err == nil
		})
		if err := os.Remove(stamp); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the job ran on a short disk")
	}
	write(t, room, "", 0o644)
	if got := mustRun(t, c.state, env, scriptPath(t, "queue-watch.sh"), "20"); !strings.Contains(got, "disk ok") {
		t.Errorf("queue-watch.sh does not report the room: %q", got)
	}
	mustRun(t, c.state, env, scriptPath(t, "release.sh"), seq)
	if err := job.Wait(); err != nil {
		t.Fatalf("the job after there was room: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("the job did not run: %v", err)
	}
}

// TestDiskFloorOfAnAdmission checks the rule of mg_res_disk: the floor, a df that cannot be read, and that a machine
// without a queue has no floor.
func TestDiskFloorOfAnAdmission(t *testing.T) {
	for name, c := range map[string]struct{ df, state, floor, want string }{
		"below the floor":     {"echo h; echo d 1 1 1048575 9% /", "s", "1", "refused: the disk of "},
		"at the floor":        {"echo h; echo d 1 1 1048576 9% /", "s", "1", "admitted"},
		"the smallest counts": {"echo h; echo d 1 1 9999999 9% /; echo e 1 1 5 9% /", "s", "1", "refused: the disk of "},
		"a leading zero":      {"echo h; echo d 1 1 9437183 9% /", "s", "09", "refused: the disk of "},
		"unreadable":          {"exit 1", "s", "1", "refused: the free disk space cannot be read"},
		"rule off":            {"exit 1", "s", "0", "admitted"},
		"no queue":            {"exit 1", "", "1", "admitted"},
	} {
		t.Run(name, func(t *testing.T) {
			bin, state := t.TempDir(), ""
			write(t, filepath.Join(bin, "df"), "#!/bin/sh\n"+c.df+"\n", 0o755)
			if c.state != "" {
				state = t.TempDir()
			}
			got := admit(t, t.TempDir(), admitParams{class: "light", res: "1", budget: "2", max: "2", total: "2", env: []string{
				"SXIR_AGENT_STATE=" + state, "SXIR_DISK_FLOOR_GB=" + c.floor, "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}})
			if !strings.HasPrefix(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestTestSlotStartsTheCacheTrim checks that a queued job starts the trim of the build cache of its go
// command, here a fake one, also when its caller runs at the lowest priority already, as a job inside a
// job does.
func TestTestSlotStartsTheCacheTrim(t *testing.T) {
	for name, caller := range map[string][]string{
		"caller":                        {"bash"},
		"caller at the lowest priority": {"nice", "-n", "20", "bash"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newTrimCache(t)
			c.add("aa", 9*time.Hour)
			c.add("bb", 10*time.Hour)
			env := append(scriptEnv(t, c.state), "GOCACHE="+c.cache, "SXIR_CACHE_CAP_GB="+strconv.FormatFloat(1.0/1024, 'f', -1, 64))
			args := append(slices.Clone(caller[1:]), scriptPath(t, "testslot.sh"), "true")
			mustRun(t, c.state, env, caller[0], args...)
			for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
				if _, err := os.Stat(filepath.Join(c.cache, "sxir-trim.stamp")); err == nil {
					break
				}
				if time.Since(begin) > 30*time.Second {
					t.Fatalf("no trim ran; log %q", c.log())
				}
			}
			if _, err := os.Stat(c.path("bb")); !os.IsNotExist(err) {
				t.Errorf("the older entry is left (%v); log %q", err, c.log())
			}
		})
	}
}
