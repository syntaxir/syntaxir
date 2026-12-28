package archtest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// The admission of a reservation (hack/memguard-lib.sh mg_res_admit) against the live holders: the threads are
// given out from the free ones, memory and threads are checked together, and dead and reused holders are removed.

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
	return pid, startTime(t, pid)
}

// startTime returns the start time of a process as the scripts record it, in the C locale and the machine's
// own time zone.
func startTime(t *testing.T, pid string) string {
	t.Helper()
	cmd := exec.Command("ps", "-o", "lstart=", "-p", pid)
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "TZ=") }), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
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

// admitParams are the planned values of a job for mg_res_admit.
type admitParams struct {
	class      string   // mg_plan_class: heavy, light, alone or exclusive
	res        string   // bytes
	budget     string   // bytes
	max, total string   // threads: the class maximum and the CPU budget
	env        []string // extra environment, KEY=VALUE
}

// admit runs mg_res_admit for a job with the given plan in the ledger mem, from a fresh shell, and returns the
// output: "admitted cpu=N" or "refused: <reason>".
func admit(t *testing.T, mem string, p admitParams) string {
	t.Helper()
	needTools(t)
	out := admitOut(mem, p)
	if strings.HasPrefix(out, "error: ") {
		t.Fatal(out)
	}
	return out
}

// admitScript tries the reservation of one job, planned by the P_ variables of admitEnv. An admitted job holds its
// reservation until the file P_HOLD exists, when that is set.
const admitScript = `set -u
source "$1"
mg_time_limit=${P_TLIM:-600} mg_tag=probe mg_plan_class=$P_CLASS mg_res_bytes=$P_RES mg_res_budget=$P_BUDGET mg_cpu_max=$P_MAX mg_cpu_total=$P_TOTAL mg_cpu_at_plan=${P_AT_PLAN:-} mg_cpu_cap=${P_CAP:-}
if mg_res_admit; then
  echo "admitted cpu=$mg_cpu"
  while [ -n "${P_HOLD:-}" ] && [ ! -e "$P_HOLD" ]; do sleep 0.05; done
else
  echo "refused: $mg_res_why"
fi`

// admitEnv is the environment of admitScript.
func admitEnv(mem string, p admitParams) []string {
	env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_AGENT_STATE=") || strings.HasPrefix(kv, "SXIR_TRAIN=")
	})
	env = append(env, "SXIR_MEM_DIR="+mem, noDiskFloor, "P_CLASS="+p.class, "P_RES="+p.res, "P_BUDGET="+p.budget,
		"P_MAX="+p.max, "P_TOTAL="+p.total)
	return append(env, p.env...)
}

// admitOut is admit without a test: an error comes back as "error: <...>".
func admitOut(mem string, p admitParams) string {
	lib, err := filepath.Abs(filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		return "error: " + err.Error()
	}
	cmd := childexec.Command("bash", "-c", admitScript, "bash", lib)
	cmd.Env = admitEnv(mem, p)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("error: mg_res_admit: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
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
// The class makes no difference: the reserve of the light jobs bounds the plan of a heavy job, not its admission.
func TestReserveGivesTheThreadsThatAreFree(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: "12", total: "14"}
	cases := []struct {
		name, held, want string
		max              string
	}{
		{"no holder: the class maximum", "", "admitted cpu=12", "12"},
		{"2 held: the 12 free threads", "2", "admitted cpu=12", "12"},
		{"10 held: the 4 free threads", "10", "admitted cpu=4", "12"},
		{"12 held: the 2 free threads", "12", "admitted cpu=2", "12"},
		{"13 held: one thread free is refused", "13", "refused: the reservations hold 13 of the 14 CPU threads, leaving 1, and this job needs at least 2", "12"},
		{"light maximum of 4 with 10 held: 4 free is the maximum", "10", "admitted cpu=4", "4"},
		{"light maximum of 4 with 12 held: the 2 free threads", "12", "admitted cpu=2", "4"},
		{"light maximum of 4 with 13 held: one thread free is refused", "13", "refused:", "4"},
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

// TestReserveAdmitsAtPlanOnlyWithThePlannedThreads checks a job planned with SXIR_CPU_AT_PLAN=1 (mg_cpu_at_plan, each
// step of a gate under a step wrapper): it is admitted only with every thread of its plan, and waits, saying why,
// while fewer are free, where a job without it takes the free threads.
func TestReserveAdmitsAtPlanOnlyWithThePlannedThreads(t *testing.T) {
	pid, start := liveJob(t)
	base := admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), total: "14", env: []string{"P_AT_PLAN=1"}}
	cases := []struct {
		name, held, max, want string
	}{
		{"no holder: the plan", "", "12", "admitted cpu=12"},
		{"2 held: 12 free are the plan", "2", "12", "admitted cpu=12"},
		{"3 held: 11 free of a plan of 12 waits", "3", "12", "refused: the reservations hold 3 of the 14 CPU threads, leaving 11, and this job needs at least 12, the threads of its plan (SXIR_CPU_AT_PLAN=1)"},
		{"3 held: 11 free hold a plan of 10", "3", "10", "admitted cpu=10"},
		{"11 held: 3 free of a plan of 4 waits", "11", "4", "refused:"},
		{"10 held: 4 free are a plan of 4", "10", "4", "admitted cpu=4"},
		{"12 held: 2 free are a plan of 2", "12", "2", "admitted cpu=2"},
		{"13 held: 1 free of a plan of 2 waits", "13", "2", "refused:"},
	}
	for _, c := range cases {
		mem := t.TempDir()
		if c.held != "" {
			hold(t, mem, pid, start, strconv.Itoa(1*gbytes), c.held, "heavy")
		}
		p := base
		p.max = c.max
		got := admit(t, mem, p)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// Without SXIR_CPU_AT_PLAN the same job starts with the 11 free threads.
	mem := t.TempDir()
	hold(t, mem, pid, start, strconv.Itoa(1*gbytes), "3", "heavy")
	p := base
	p.max, p.env = "12", nil
	if got := admit(t, mem, p); got != "admitted cpu=11" {
		t.Errorf("a job without SXIR_CPU_AT_PLAN with 11 threads free of 12 planned: got %q, want admitted cpu=11", got)
	}
}

// TestReserveKeepsToTheThreadsOfTheRelease checks the limit of a release (release.sh --threads, mg_cpu_cap): it bounds
// the share from above only, and a limit below the least threads of the job refuses it.
func TestReserveKeepsToTheThreadsOfTheRelease(t *testing.T) {
	pid, start := liveJob(t)
	for _, c := range []struct {
		name, held, max, limit, want string
		env                          []string
	}{
		{name: "below the plan and the free threads", max: "12", limit: "3", want: "admitted cpu=3"},
		{name: "above the plan", max: "4", limit: "6", want: "admitted cpu=4"},
		{name: "above the free threads", held: "12", max: "12", limit: "6", want: "admitted cpu=2"},
		{name: "too few free threads", held: "13", max: "12", limit: "6", want: "refused: the reservations hold 13 of the 14 CPU threads, leaving 1, and this job needs at least 2"},
		{name: "below the least threads", max: "12", limit: "1", want: "refused: its release gives it at most 1 CPU threads, and this job needs at least 2"},
		{name: "below the plan of a job that needs it", max: "6", limit: "4", env: []string{"P_AT_PLAN=1"}, want: "refused: its release gives it at most 4 CPU threads, and this job needs at least 6"},
	} {
		mem := t.TempDir()
		if c.held != "" {
			hold(t, mem, pid, start, strconv.Itoa(gbytes), c.held, "heavy")
		}
		got := admit(t, mem, admitParams{class: "heavy", res: strconv.Itoa(4 * gbytes), budget: strconv.Itoa(32 * gbytes), max: c.max, total: "14", env: append(c.env, "P_CAP="+c.limit)})
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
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
		env := append(scriptEnv(t, state), "BENCHLOCK_CLASS=shared")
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
	env := scriptEnv(t, state)
	if out, err := runIn(t, ".", env, "bash", scriptPath(t, "testslot.sh"), "mkdir", "-p", dir); err != nil {
		t.Fatalf("testslot.sh mkdir -p: %v: %s", err, out)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("testslot.sh did not run mkdir -p: %v", err)
	}
}

// TestRerunAfterAReservationStop checks how a job that its reservation stopped reruns (hack/memguard-lib.sh
// mg_rerun_how): shared, reserving the peak with the margin of a known command, while that is less than the
// whole budget, from the larger of the history's peak and the bytes it passed; and alone when the reservation
// of that peak reaches the whole budget.
func TestRerunAfterAReservationStop(t *testing.T) {
	needTools(t)
	const gib = 1 << 30
	const key = "go test ./internal/x"
	known := planMargin
	cases := []struct {
		name          string
		history       int // the peak in the history (of completed runs; the stop is not noted), 0 for none
		passed        int // the reservation the job passed
		class         string
		wantClass     string
		wantBytes     int
		wantSaysAlone bool
	}{
		{"a peak well below the budget", 6 * gib, 4 * gib, "heavy", "shared", known(6 * gib), false},
		{"the bytes passed above the history", 1 * gib, 4 * gib, "heavy", "shared", known(4 * gib), false},
		{"a light job", 2 * gib, 1 * gib, "light", "shared", known(2 * gib), false},
		{"just below the budget", 24 * gib, 20 * gib, "heavy", "shared", known(24 * gib), false},
		{"a peak whose margin reaches the budget", 25 * gib, 20 * gib, "heavy", "alone", 32 * gib, true},
		{"a peak above the budget", 40 * gib, 20 * gib, "heavy", "alone", 32 * gib, true},
		// With a memory reserve of the light jobs of 4 GiB, a heavy job reserves at most 28 GiB shared: a peak whose
		// margin reaches that reruns alone; a light job may still reserve up to the whole budget shared.
		{"reserve: a peak below the heavy most", 20 * gib, 16 * gib, "heavy", "shared", known(20 * gib), false},
		{"reserve: a peak whose margin reaches the heavy most", 24 * gib, 20 * gib, "heavy", "alone", 28 * gib, true},
		{"reserve: a light job above the heavy most", 22 * gib, 20 * gib, "light", "shared", known(22 * gib), false},
	}
	script := `set -u
source "$1"
mg_job=probe mg_key=$P_KEY mg_plan_class=$P_CLASS mg_res_bytes=$P_PASSED mg_res_budget=$P_BUDGET mg_cpu_total=14 mg_cap_gb=x
mg_rerun_how
echo "class=$mg_rerun_class bytes=$mg_rerun_bytes"`
	for _, c := range cases {
		mem := t.TempDir()
		if c.history != 0 {
			write(t, filepath.Join(mem, "reserve", "history", historyName(key)), fmt.Sprintf("%d %s\n", c.history, key), 0o644)
		}
		env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv)
		})
		reserve := "0"
		if strings.HasPrefix(c.name, "reserve: ") {
			reserve = "4"
		}
		env = append(env, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
			"SXIR_MEM_LIGHT_RESERVE_GB="+reserve,
			"P_KEY="+key, "P_CLASS="+c.class, fmt.Sprintf("P_PASSED=%d", c.passed), fmt.Sprintf("P_BUDGET=%d", 32*gib))
		out, err := runIn(t, ".", env, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
		if err != nil {
			t.Fatalf("%s: mg_rerun_how: %v: %s", c.name, err, out)
		}
		want := fmt.Sprintf("class=%s bytes=%d", c.wantClass, c.wantBytes)
		if !strings.Contains(out, want) {
			t.Errorf("%s: got %q, want %q", c.name, out, want)
		}
		if says := strings.Contains(out, "reruns alone"); says != c.wantSaysAlone || !c.wantSaysAlone && !strings.Contains(out, "reruns shared") {
			t.Errorf("%s: the message does not say how the job reruns: %s", c.name, out)
		}
	}
}
