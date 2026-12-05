package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The admission of a reservation (hack/memguard-lib.sh mg_res_try) against the live holders: the threads are
// given out from the free ones, memory and threads are checked together, dead and reused holders are removed,
// and a barrier counts only while its job is alive and is the same one.

// liveJob starts a process that lives until the test ends and returns its pid and start time, as mg_lstart
// reads them.
func liveJob(t *testing.T) (string, string) {
	t.Helper()
	cmd := exec.Command("sleep", "600")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := strconv.Itoa(cmd.Process.Pid)
	out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
	if err != nil {
		t.Fatal(err)
	}
	return pid, strings.TrimSpace(string(out))
}

// deadJob returns the pid of a process that has ended.
func deadJob(t *testing.T) string {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return strconv.Itoa(cmd.Process.Pid)
}

// admitParams are the planned values of a job for mg_res_try.
type admitParams struct {
	class                    string // mg_plan_class: heavy, light, alone or exclusive
	res                      string // bytes
	budget                   string // bytes
	max, total               string // threads: the class maximum and the CPU budget
	barrierPid, barrierStart string
}

// admit runs mg_res_try for a job with the given plan in the ledger mem, from a fresh shell, and returns the
// output: "admitted cpu=N" or "refused: <reason>".
func admit(t *testing.T, mem string, p admitParams) string {
	t.Helper()
	needTools(t)
	script := `set -u
source "$1"
mg_tag=probe mg_plan_class=$P_CLASS mg_res_bytes=$P_RES mg_res_budget=$P_BUDGET mg_cpu_max=$P_MAX mg_cpu_total=$P_TOTAL
if mg_res_try; then echo "admitted cpu=$mg_cpu"; else echo "refused: $mg_res_why"; fi`
	env := append(inheritedEnv(), "SXIR_MEM_DIR="+mem, "P_CLASS="+p.class, "P_RES="+p.res, "P_BUDGET="+p.budget,
		"P_MAX="+p.max, "P_TOTAL="+p.total)
	out, err := runIn(t, ".", env, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatalf("mg_res_try: %v: %s", err, out)
	}
	return strings.TrimSpace(out)
}

// hold writes a reservation of a live job with the given threads (reserve/holders/<pid>).
func hold(t *testing.T, mem, pid, start, bytes, threads, class string) {
	t.Helper()
	d := filepath.Join(mem, "reserve", "holders")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(d, pid), pid+" "+bytes+" "+threads+" held "+class+" "+start+"\n", 0o644)
}

const gbytes = 1 << 30

// TestReserveGivesTheThreadsThatAreFree checks the CPU share: a job gets its class maximum when that many
// threads are free, the free threads when fewer are, and it is refused below 2 free threads.
func TestReserveGivesTheThreadsThatAreFree(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	cases := []struct {
		name, held, want string
		max              string
	}{
		{"no holder: the class maximum", "", "admitted cpu=12", "12"},
		{"12 threads free of 14 after 2 held: the maximum is 12", "2", "admitted cpu=12", "12"},
		{"12 held: the 2 free threads", "12", "admitted cpu=2", "12"},
		{"13 held: one thread free is refused", "13", "refused:", "12"},
		{"light maximum of 4 with 10 held: 4 free is the maximum", "10", "admitted cpu=4", "4"},
		{"light maximum of 4 with 12 held: 2 free", "12", "admitted cpu=2", "4"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if c.held != "" {
			hold(t, mem, pid, start, strconv.Itoa(1*gbytes), c.held, "heavy")
		}
		p := base
		p.max = c.max
		if strings.HasPrefix(c.name, "light") {
			p.class = "light"
		}
		got := admit(t, mem, p)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestReserveWaitsForMemoryAndTakesTheBarrier checks that a job that fits in threads but not in memory waits,
// and that a job that waits first in line takes the barrier, which another job then obeys.
func TestReserveWaitsForMemoryAndTakesTheBarrier(t *testing.T) {
	mem := t.TempDir()
	pid, start := liveJob(t)
	hold(t, mem, pid, start, strconv.Itoa(31*gbytes), "2", "heavy")
	p := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	if got := admit(t, mem, p); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "GB budget") {
		t.Fatalf("a job over the memory budget: got %q", got)
	}
	b, err := os.ReadFile(filepath.Join(mem, "reserve", "barrier"))
	// The barrier is "<pid> <start>": the refused job's own pid, which is not the holder's.
	if err != nil || len(strings.Fields(string(b))) < 2 || strings.Fields(string(b))[0] == pid {
		t.Fatalf("the refused job takes the barrier: %q, %v", b, err)
	}
	// The barrier belongs to a live waiter (the refused job's shell has ended, so its barrier is stale); another
	// job with room for memory must wait behind that barrier.
	waiter, wstart := liveJob(t)
	write(t, filepath.Join(mem, "reserve", "barrier"), waiter+" "+wstart+"\n", 0o644)
	small := admitParams{class: "light", res: strconv.Itoa(gbytes / 2), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
	if got := admit(t, mem, small); !strings.HasPrefix(got, "refused:") || !strings.Contains(got, "first in line") {
		t.Errorf("a job behind the barrier: got %q", got)
	}
	// An exclusive job ignores the barrier but needs the whole budget, which is taken here.
	excl := admitParams{class: "exclusive", res: strconv.Itoa(32 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "14", total: "14"}
	if got := admit(t, mem, excl); !strings.HasPrefix(got, "refused:") {
		t.Errorf("an exclusive job over the held memory: got %q", got)
	}
}

// TestReserveRemovesDeadAndReusedHolders checks that a holder whose process ended, or whose pid now belongs to
// a process that started at another time, does not hold memory or threads.
func TestReserveRemovesDeadAndReusedHolders(t *testing.T) {
	pid, _ := liveJob(t)
	cases := []struct {
		name, holderPid, holderStart string
	}{
		{"dead holder", deadJob(t), "Mon Jan  1 00:00:00 2001"},
		{"pid reused by a process that started at another time", pid, "Mon Jan  1 00:00:00 2001"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		hold(t, mem, c.holderPid, c.holderStart, strconv.Itoa(32*gbytes), "14", "heavy")
		p := admitParams{class: "heavy", res: strconv.Itoa(32 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
		if got := admit(t, mem, p); !strings.HasPrefix(got, "admitted cpu=12") {
			t.Errorf("%s: the job after it: got %q, want the whole budget and 12 threads", c.name, got)
		}
		if _, err := os.Stat(filepath.Join(mem, "reserve", "holders", c.holderPid)); !os.IsNotExist(err) {
			t.Errorf("%s: its holder file stays: %v", c.name, err)
		}
	}
}

// TestReserveRemovesStaleBarriers checks that a barrier of a dead job, or of a process that started at another
// time, is removed rather than making the queue wait for a job that is gone.
func TestReserveRemovesStaleBarriers(t *testing.T) {
	pid, _ := liveJob(t)
	cases := []struct {
		name, barrierPid, barrierStart string
	}{
		{"barrier of a dead job", deadJob(t), "x"},
		{"barrier of a reused pid", pid, "Mon Jan  1 00:00:00 2001"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if err := os.MkdirAll(filepath.Join(mem, "reserve"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(mem, "reserve", "barrier"), c.barrierPid+" "+c.barrierStart+"\n", 0o644)
		p := admitParams{class: "light", res: strconv.Itoa(gbytes), budget: strconv.Itoa(32 * gbytes), max: "4", total: "14"}
		if got := admit(t, mem, p); !strings.HasPrefix(got, "admitted cpu=4") {
			t.Errorf("%s: got %q, want admitted", c.name, got)
		}
		if _, err := os.Stat(filepath.Join(mem, "reserve", "barrier")); !os.IsNotExist(err) {
			t.Errorf("%s: the barrier stays: %v", c.name, err)
		}
	}
}

// TestRefuseDecidesFromTheWordsBeforeQueuing checks mg_refuse_env_words: a go command that names GOMAXPROCS
// or -p is refused, whatever the load; a go command with -parallel, and any other program, such as mkdir -p,
// passes unread.
func TestRefuseDecidesFromTheWordsBeforeQueuing(t *testing.T) {
	needTools(t)
	cases := []struct {
		name string
		argv []string
		pass bool
	}{
		{"mkdir -p passes", []string{"mkdir", "-p", "/x"}, true},
		{"go test -parallel passes", []string{"go", "test", "-parallel", "8", "./x"}, true},
		{"go test -p is refused", []string{"go", "test", "-p", "2", "./x"}, false},
		{"go test -p=2 is refused", []string{"go", "test", "-p=2", "./x"}, false},
		{"env GOMAXPROCS before go is refused", []string{"env", "GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"nice and env before go, GOMAXPROCS refused", []string{"nice", "-n", "15", "env", "GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"GOMAXPROCS assignment before go is refused", []string{"GOMAXPROCS=4", "go", "test", "./x"}, false},
		{"a shell string is not inspected", []string{"zsh", "-f", "-c", "go test -p 2 ./x"}, true},
		{"-p after -args belongs to the test binary", []string{"go", "test", "./x", "-args", "-p", "3"}, true},
		{"GOFLAGS word before go is refused", []string{"GOFLAGS=-x", "go", "test", "./x"}, false},
		{"env GOFLAGS before go is refused", []string{"env", "GOFLAGS=-x", "go", "test", "./x"}, false},
	}
	for _, c := range cases {
		script := `source "$1"; shift; mg_refuse_env_words "$@" && echo passed`
		args := append([]string{"-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")}, c.argv...)
		out, err := runIn(t, ".", inheritedEnv(), "bash", args...)
		passed := err == nil && strings.Contains(out, "passed")
		if passed != c.pass {
			t.Errorf("%s: passed=%v (err %v): %s", c.name, passed, err, out)
		}
		if !c.pass && (err == nil || err.(*exec.ExitError).ExitCode() != 2) {
			t.Errorf("%s: want exit 2, got %v", c.name, err)
		}
	}
}

// TestQueueScriptsRefuseBeforeQueuing checks that the queue scripts refuse a go command that names GOMAXPROCS
// or -p with exit 2 and a reason, and that they run a command with other words, such as mkdir -p.
func TestQueueScriptsRefuseBeforeQueuing(t *testing.T) {
	needTools(t)
	cases := []struct {
		name   string
		script string
		args   []string
		want   string
	}{
		{"testslot GOMAXPROCS word", "testslot.sh", []string{"env", "GOMAXPROCS=4", "go", "test"}, "GOMAXPROCS"},
		{"benchlock GOMAXPROCS word", "benchlock.sh", []string{"m", "env", "GOMAXPROCS=4", "go", "test"}, "GOMAXPROCS"},
		{"testslot go -p", "testslot.sh", []string{"go", "test", "-p", "2"}, "-p"},
		{"benchlock go -p", "benchlock.sh", []string{"m", "go", "test", "-p", "2"}, "-p"},
		{"benchlock empty owner tag", "benchlock.sh", []string{"", "bash", "-c", "true"}, "tag is empty"},
	}
	for _, c := range cases {
		state := t.TempDir()
		env := append(scriptEnv(t, state), "TESTSLOT_N=1", "BENCHLOCK_CLASS=shared")
		args := append([]string{scriptPath(t, c.script)}, c.args...)
		out, err := runIn(t, ".", env, "bash", args...)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s: want a refusal naming %q, got err=%v: %s", c.name, c.want, err, out)
		}
		if err != nil && err.(*exec.ExitError).ExitCode() != 2 {
			t.Errorf("%s: want exit 2, got %v", c.name, err)
		}
	}
	// mkdir -p is not a go command: the queue runs it.
	state := t.TempDir()
	dir := filepath.Join(t.TempDir(), "made", "deep")
	env := append(scriptEnv(t, state), "TESTSLOT_N=1")
	if out, err := runIn(t, ".", env, "bash", scriptPath(t, "testslot.sh"), "mkdir", "-p", dir); err != nil {
		t.Fatalf("testslot.sh mkdir -p: %v: %s", err, out)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("testslot.sh did not run mkdir -p: %v", err)
	}
}
