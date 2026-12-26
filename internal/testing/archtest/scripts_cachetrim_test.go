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
	return &trimCache{t, t.TempDir(), t.TempDir()}
}

// add writes an entry that was last used age ago.
func (c *trimCache) add(name string, age time.Duration) {
	c.t.Helper()
	path := filepath.Join(c.cache, name[:2], name+"-d")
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
		found[i] = strings.TrimSuffix(filepath.Base(p), "-d")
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

// TestCacheTrimKeepsWhatRunningJobsUse checks that an entry used since the oldest running job of the
// queue started stays, however long the job has run.
func TestCacheTrimKeepsWhatRunningJobsUse(t *testing.T) {
	script := scriptPath(t, "cache-trim.py")
	me := strconv.Itoa(os.Getpid())
	for name, record := range map[string]struct{ file, content string }{
		"a test slot":     {"slots/1/pid", me},
		"a benchlock job": {"runs/tag." + me, "state=running seq=1 class=shared"},
	} {
		c := newTrimCache(t)
		add := func() {
			c.add("aa", 19*time.Hour)
			c.add("bb", 30*time.Hour)
		}
		add()
		c.record(record.file, record.content, 20*time.Hour)
		t.Log(name)
		wantEntries(t, c.trim(script, 1), "aa")
	}
	c := newTrimCache(t)
	c.add("aa", 19*time.Hour)
	c.add("bb", 30*time.Hour)
	c.record("slots/1/pid", "999999999", 20*time.Hour)
	c.record("runs/queued."+me, "state=queued seq=1 class=shared", 20*time.Hour)
	wantEntries(t, c.trim(script, 1), "aa")
	c.add("bb", 30*time.Hour)
	wantEntries(t, c.trim(script, 1), "aa")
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
// command, here a fake one.
func TestTestSlotStartsTheCacheTrim(t *testing.T) {
	c := newTrimCache(t)
	c.add("aa", 9*time.Hour)
	c.add("bb", 10*time.Hour)
	env := append(scriptEnv(t, c.state), "GOCACHE="+c.cache, "SXIR_CACHE_CAP_GB="+strconv.FormatFloat(1.0/1024, 'f', -1, 64))
	mustRun(t, c.state, env, "bash", scriptPath(t, "testslot.sh"), "true")
	for begin := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(c.cache, "sxir-trim.stamp")); err == nil {
			break
		}
		if time.Since(begin) > 30*time.Second {
			t.Fatalf("no trim ran; log %q", c.log())
		}
	}
	if _, err := os.Stat(filepath.Join(c.cache, "bb", "bb-d")); !os.IsNotExist(err) {
		t.Errorf("the older entry is left (%v); log %q", err, c.log())
	}
}
