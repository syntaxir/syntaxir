package archtest

import (
	"fmt"
	"os"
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
	env := append(repoEnv(), "SXIR_CACHE_CAP_GB="+strconv.FormatFloat(float64(mib)/1024, 'f', -1, 64))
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
	const limit = "keep_from = now - KEEP_USED - MTIME_STEP"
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
	for name, records := range map[string]map[string]string{
		"a test slot":     {"slots/1/pid": me},
		"a benchlock job": {"runs/tag." + me: "state=running seq=1 class=shared"},
	} {
		t.Run(name, func(t *testing.T) {
			c := entries()
			for file, content := range records {
				c.record(file, content, 20*time.Hour)
			}
			// A younger job beside it: the oldest one counts.
			c.record("slots/2/pid", me, 8*time.Hour)
			wantEntries(t, c.trim(script, 1), "aa", "bb")
			if !strings.Contains(c.log(), "over the cap") {
				t.Errorf("log %q does not say that the cache stays over the cap", c.log())
			}
			if err := os.RemoveAll(filepath.Join(c.state, "slots", "2")); err != nil {
				t.Fatal(err)
			}
			if got := c.trim(without, 1); slices.Contains(got, "aa") {
				t.Errorf("without the limit of the running jobs %q is left: the check above does not see the limit", got)
			}
		})
	}
	t.Run("no running job", func(t *testing.T) {
		c := entries()
		c.record("slots/1/pid", "999999999", 20*time.Hour)
		c.record("runs/dead.999999999", "state=running seq=1 class=shared", 20*time.Hour)
		c.record("runs/queued."+me, "state=queued seq=2 class=shared", 20*time.Hour)
		wantEntries(t, c.trim(script, 1), "bb")
	})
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
	env := append(repoEnv(), "SXIR_CACHE_CAP_GB=1e-9")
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
	return mustRun(c.t, c.cache, append(repoEnv(), "PYTHONDONTWRITEBYTECODE=1"), "python3", "-I", "-c", code, script, c.cache, c.state)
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
	env := append(repoEnv(), "SXIR_CACHE_CAP_GB=1e-9")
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
