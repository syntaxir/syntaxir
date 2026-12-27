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
	"time"
)

// The CPU share of a job: a command's share of threads is planned from the threads its runs kept busy
// (hack/memguard.sh plan, the history's cpu line written by hack/memguard-lib.sh mg_finish), so that jobs that
// keep few threads busy run side by side.

// cpuHistory returns the history of key with a peak, the heavy class and the given cpu runs.
func cpuHistory(key, runs string) map[string]string {
	c := "1073741824 " + key + "\nclass heavy\n"
	if runs != "" {
		c += "cpu " + runs + "\n"
	}
	return map[string]string{historyName(key): c}
}

// TestMemguardPlanSizesTheThreadsFromTheRuns checks cpumax: the 90th percentile (nearest rank) of the threads
// that the command's runs kept busy, in hundredths, as the least share that keeps it and a tenth of a thread more below 9/10 busy (int((x+10)/90)+1), at least 2 and at
// most the class maximum; a run that kept 9/10 of its share busy or more counts as the class maximum; malformed
// runs are skipped; a command without runs, and an alone job whatever its runs, plans its class maximum.
func TestMemguardPlanSizesTheThreadsFromTheRuns(t *testing.T) {
	const key = "go test ./internal/cpu"
	ten := strings.TrimSpace(strings.Repeat("100/12 ", 9) + "1100/12")
	cases := []struct {
		name, class, runs, want string
	}{
		{"no runs: the heavy maximum", "heavy", "", "12"},
		{"no runs: the light maximum", "light", "", "4"},
		{"one run of 1.5 threads: 2", "heavy", "150/12", "2"},
		{"one run of 6.35 threads: 8", "heavy", "635/12", "8"},
		{"one run of exactly 6 threads: 7, which it keeps below 9/10 busy", "heavy", "600/12", "7"},
		{"one run of 8.4 threads: 10", "heavy", "840/12", "10"},
		{"one run of 0.2 threads: at least 2", "heavy", "20/12", "2"},
		{"three runs: the 90th percentile is the largest", "heavy", "150/12 90/12 300/12", "4"},
		{"ten runs: the 9th is the 90th percentile", "heavy", ten, "2"},
		{"a run that its share held: the class maximum", "heavy", "190/2", "12"},
		{"a run below 9/10 of its share", "heavy", "170/2", "3"},
		{"a run of 1.69 threads: 2", "heavy", "169/12", "2"},
		{"a run of 1.86 threads: 3", "heavy", "186/12", "3"},
		{"light runs above the light maximum: the maximum", "light", "600/12", "4"},
		{"malformed runs are skipped", "heavy", "x/12 150/0 300/12", "4"},
		{"only malformed runs: the maximum", "heavy", "x/y", "12"},
		{"alone ignores the runs", "alone", "100/12", "14"},
	}
	for _, c := range cases {
		got := reservePlanWith(t, key, c.class, cpuHistory(key, c.runs))
		if got["cpumax"] != c.want {
			t.Errorf("%s: cpumax=%s, want %s", c.name, got["cpumax"], c.want)
		}
	}
}

// TestMemguardPlanTakesTheStepsLatestRun checks the threads of a gate step keyed by its packages
// ("gate:<step>@<digest>") over a set without runs of its own: the plan sizes them from the latest run of the same
// step over any set, the last run on the cpu line of the step's history written last, and not from another step's
// history, however recent; a set with runs of its own plans from them; a key of no set plans the class maximum.
func TestMemguardPlanTakesTheStepsLatestRun(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "SXIR_TIME_")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
		"SXIR_MEM_LIGHT_RESERVE_GB=0")
	now := time.Now()
	for i, h := range []struct{ key, runs string }{
		{"gate:test-long@older", "100/12"},
		{"gate:test-long@newer", "300/12 450/12"},
		{"gate:test", "1100/12"},
	} {
		f := filepath.Join(mem, "reserve", "history", historyName(h.key))
		write(t, f, "1073741824 "+h.key+"\nclass heavy\ncpu "+h.runs+"\n", 0o644)
		at := now.Add(time.Duration(i-3) * time.Minute)
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	plan := func(key string) string {
		t.Helper()
		out, err := runIn(t, ".", base, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, "heavy")
		if err != nil {
			t.Fatalf("memguard.sh plan %q: %v: %s", key, err, out)
		}
		for _, kv := range strings.Fields(out) {
			if k, v, ok := strings.Cut(kv, "="); ok && k == "cpumax" {
				return v
			}
		}
		t.Fatalf("memguard.sh plan %q printed no cpumax: %s", key, out)
		return ""
	}
	for _, c := range []struct{ name, key, want string }{
		{"a new set of a step: the step's latest run, 4.5 threads", "gate:test-long@new", "6"},
		{"a set with runs of its own", "gate:test-long@older", "2"},
		{"a step of fixed packages without history: the class maximum", "gate:vet", "12"},
		{"a new set of a step without any history: the class maximum", "gate:test-all@new", "12"},
	} {
		if got := plan(c.key); got != c.want {
			t.Errorf("%s: cpumax=%s, want %s", c.name, got, c.want)
		}
	}
	// Behind thousands of older histories, more names than a pipe holds, the step's latest run is still found where
	// the reading stops early.
	old := now.Add(-time.Hour)
	for i := range 3000 {
		key := fmt.Sprintf("go test ./filler/%d", i)
		f := filepath.Join(mem, "reserve", "history", historyName(key))
		write(t, f, "1073741824 "+key+"\nclass heavy\ncpu 900/12\n", 0o644)
		if err := os.Chtimes(f, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if got := plan("gate:test-long@new"); got != "6" {
		t.Errorf("behind 3000 older histories: cpumax=%s, want 6", got)
	}
	if got := plan("gate:test-all@new"); got != "12" {
		t.Errorf("a step without history behind 3000 histories: cpumax=%s, want 12", got)
	}
}

// TestMemguardPlanIsAFixedPoint checks that the plan of a command is stable: runs that keep as many threads busy
// as the last ones, each with the share planned from them, plan the same share again, rather than counting as
// held by their share and planning the class maximum.
func TestMemguardPlanIsAFixedPoint(t *testing.T) {
	const key = "go test ./internal/cpu"
	for _, busy := range []int{20, 150, 169, 170, 171, 179, 180, 181, 186, 540, 600, 635, 840, 980} {
		plan := reservePlanWith(t, key, "heavy", cpuHistory(key, fmt.Sprintf("%d/12", busy)))["cpumax"]
		again := reservePlanWith(t, key, "heavy", cpuHistory(key, strings.TrimSpace(strings.Repeat(fmt.Sprintf("%d/%s ", busy, plan), 10))))["cpumax"]
		if again != plan {
			t.Errorf("runs of %d hundredths of a thread: planned %s, and runs with that share plan %s", busy, plan, again)
		}
		// A run a tenth of a thread busier, with that share, is not held by it: it plans at most one thread more,
		// not the class maximum.
		c, _ := strconv.Atoi(plan)
		next, _ := strconv.Atoi(reservePlanWith(t, key, "heavy", cpuHistory(key, fmt.Sprintf("%d/%d", busy+10, c)))["cpumax"])
		if next > c+1 {
			t.Errorf("a run of %d hundredths with the share %d planned from %d: plans %d, past one thread more", busy+10, c, busy, next)
		}
	}
}

// TestReserveAdmitsHistorySizedJobsTogether checks what the planned share buys: a heavy command whose runs kept
// 1.5 threads busy plans 2 threads, so six of its jobs are admitted together within the 12 threads of a CPU budget
// of 14 that heavy jobs may hold (2 are the reserve of the light jobs), where jobs planned at the class maximum of
// 12 admit only one.
func TestReserveAdmitsHistorySizedJobsTogether(t *testing.T) {
	const key = "go test -run TestOne ./internal/cpu"
	admitted := func(runs string) int {
		t.Helper()
		plan := reservePlanWith(t, key, "heavy", cpuHistory(key, runs))
		mem := t.TempDir()
		p := admitParams{class: "heavy", res: plan["res"], budget: plan["budget"], max: plan["cpumax"], total: plan["total"]}
		n := 0
		for ; n < 20; n++ {
			got := admit(t, mem, p)
			if !strings.HasPrefix(got, "admitted cpu=") {
				break
			}
			// The admitted job's shell has ended; a live job holds its threads in its place.
			pid, start := liveJob(t)
			hold(t, mem, pid, start, plan["res"], strings.TrimPrefix(got, "admitted cpu="), "heavy")
		}
		return n
	}
	if n := admitted("150/12 150/12 150/12"); n != 6 {
		t.Errorf("jobs planned from runs of 1.5 threads: %d admitted together, want 6", n)
	}
	if n := admitted(""); n != 1 {
		t.Errorf("jobs without runs: %d admitted together, want 1", n)
	}
}

// TestMemguardEnvRestoreKeepsTheCallersValues checks mg_env_restore: it sets the variables of a job's wiring
// back to their values when hack/memguard-lib.sh was first sourced in the shell, unsetting those that were
// unset, and sourcing the file again after a wiring does not take the wired values as the caller's.
func TestMemguardEnvRestoreKeepsTheCallersValues(t *testing.T) {
	needTools(t)
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMAXPROCS=")
	})
	base = append(base, "SXIR_CPU_BUDGET=14", "GOFLAGS=-count=1")
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	for _, c := range []struct{ name, script string }{
		{"sourced once", `source "$1"`},
		{"sourced again after the wiring", `source "$1"; export SXIR_CPU_BUDGET=2 GOMAXPROCS=2 GOFLAGS="-exec=x -p=1"; source "$1"`},
	} {
		script := c.script + `; export SXIR_CPU_BUDGET=2 GOMAXPROCS=2 GOFLAGS="-exec=x -p=1" SXIR_MEM_CAP_GB=1; mg_env_restore; ` +
			`echo "cpu=${SXIR_CPU_BUDGET-unset} gomaxprocs=${GOMAXPROCS-unset} goflags=${GOFLAGS-unset} cap=${SXIR_MEM_CAP_GB-unset}"; ` +
			`bash -c 'echo "child cpu=${SXIR_CPU_BUDGET-unset} gomaxprocs=${GOMAXPROCS-unset}"'`
		out, err := runIn(t, ".", base, "bash", "-c", script, "bash", lib)
		if err != nil {
			t.Fatalf("%s: %v: %s", c.name, err, out)
		}
		if want := "cpu=14 gomaxprocs=unset goflags=-count=1 cap=unset\nchild cpu=14 gomaxprocs=unset\n"; out != want {
			t.Errorf("%s: %q, want %q", c.name, out, want)
		}
	}
}

// TestMemguardHistoryKeepsTheLastRuns checks the cpu line of the history: mg_history_cpu appends a run to an
// existing history, keeps the last 10, and writes nothing for a command without history or for a bad run;
// mg_history_note keeps the line in its place when it raises the peak.
func TestMemguardHistoryKeepsTheLastRuns(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_MEM") })
	base = append(base, "SXIR_MEM_DIR="+mem)
	read := func(key string) string {
		b, _ := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName(key)))
		return string(b)
	}
	run := func(script string) {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", `source "$1"; `+script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")); err != nil {
			t.Fatalf("%s: %v: %s", script, err, out)
		}
	}
	run(`mg_history_cpu "key a" 100 4`)
	if got := read("key a"); got != "" {
		t.Errorf("a run without a history wrote %q", got)
	}
	run(`mg_history_note "key a" 100 heavy; mg_history_cpu "key a" 150 4; mg_history_cpu "key a" x 4; mg_history_cpu "key a" 150 0`)
	if got, want := read("key a"), "100 key a\nclass heavy\npeak 100/heavy\ncpu 150/4\n"; got != want {
		t.Errorf("one run: %q, want %q", got, want)
	}
	run(`mg_history_note "key a" 200 heavy`)
	if got, want := read("key a"), "200 key a\nclass heavy\npeak 100/heavy 200/heavy\ncpu 150/4\n"; got != want {
		t.Errorf("a higher peak: %q, want %q", got, want)
	}
	run(`for i in 1 2 3 4 5 6 7 8 9 10 11; do mg_history_cpu "key a" "$i" 12; done`)
	if got, want := read("key a"), "200 key a\nclass heavy\npeak 100/heavy 200/heavy\ncpu 2/12 3/12 4/12 5/12 6/12 7/12 8/12 9/12 10/12 11/12\n"; got != want {
		t.Errorf("twelve runs: %q, want the last 10 in %q", got, want)
	}
	if m, _ := filepath.Glob(filepath.Join(mem, "reserve", "history", "*.*")); len(m) != 0 {
		t.Errorf("temporary history files stay: %v", m)
	}
}

// TestTestSlotRecordsTheThreadsOfARun runs a job that keeps one thread busy for two seconds through testslot.sh
// and checks the run it adds to its command's history: the hundredths of a thread that the job used, with the share it
// had (light: 4 threads of the budget of 14). The job prints the hundredths it got itself (its CPU time over its wall
// time), which are about 100 on an idle machine but fewer when other work holds the CPUs, and the history must agree.
func TestTestSlotRecordsTheThreadsOfARun(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	env := append(scriptEnv(t, state), "TESTSLOT_N=1")
	c := exec.Command("bash", scriptPath(t, "testslot.sh"), "perl", "-MTime::HiRes=time", "-e",
		`my $s = time; my $x = 0; $x++ while time < $s + 2; my @c = times; printf "own %d\n", 100 * ($c[0] + $c[1]) / (time - $s)`)
	c.Env = env
	out, err := c.Output()
	if err != nil {
		t.Fatalf("testslot.sh: %v: %s", err, out)
	}
	var own int
	for l := range strings.Lines(string(out)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "own "); ok {
			own, _ = strconv.Atoi(v)
		}
	}
	if own <= 0 {
		t.Fatalf("the job did not print the hundredths of a thread it got: %q", out)
	}
	files, _ := filepath.Glob(filepath.Join(state, "mem", "reserve", "history", "*"))
	if len(files) != 1 {
		t.Fatalf("histories %v, want the one of the command", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var runs []string
	for l := range strings.Lines(string(b)) {
		if f := strings.Fields(l); len(f) > 0 && f[0] == "cpu" {
			runs = f[1:]
		}
	}
	if len(runs) != 1 {
		t.Fatalf("the history is %q, want one cpu run", b)
	}
	used, share, _ := strings.Cut(runs[0], "/")
	u, err := strconv.Atoi(used)
	if err != nil || u < own-40 || u > own+40 || share != "4" {
		t.Errorf("the run is %q, want about %d/4 (one busy thread of a light share, which got %d hundredths)", runs[0], own, own)
	}
}

// TestCPUCountIsADecimalCount checks that the scripts that size the machine (hack/memguard.sh, and lib.sh's
// sxir_cpu_count, which queue-status.sh and the shared slots read) take SXIR_CPU_COUNT only as a decimal count of at
// least 1 without a leading zero, which shell arithmetic would read as octal, and refuse any other value rather than
// size the machine from a fallback.
func TestCPUCountIsADecimalCount(t *testing.T) {
	needTools(t)
	state := t.TempDir()
	memguard := filepath.Join(moduleRoot, "hack", "memguard.sh")
	for _, c := range []struct {
		value string
		ok    bool
	}{
		{"18", true}, {"1", true}, {"010", false}, {"0", false}, {"x", false}, {"-4", false}, {"1.5", false},
	} {
		env := append(scriptEnv(t, state), "SXIR_CPU_COUNT="+c.value, "SXIR_MEM_DIR="+t.TempDir())
		for _, cmd := range [][]string{
			{memguard, "plan", "go test ./internal/cpu", "heavy"},
			{scriptPath(t, "queue-status.sh")},
			{"-c", `source "$1"; sxir_shared_slots`, "_", scriptPath(t, "lib.sh")},
		} {
			out, err := runIn(t, ".", env, "bash", cmd...)
			if (err == nil) != c.ok {
				t.Errorf("%s with SXIR_CPU_COUNT=%s: err=%v, want ok=%v\n%s", filepath.Base(cmd[0]), c.value, err, c.ok, out)
			} else if !c.ok && !strings.Contains(out, "SXIR_CPU_COUNT must be a decimal integer of at least 1") {
				t.Errorf("%s with SXIR_CPU_COUNT=%s does not name the setting: %s", filepath.Base(cmd[0]), c.value, out)
			}
		}
	}
	// Unset, the count is the system's, which getconf gives on macOS and on Linux.
	host := append(scriptEnv(t, state), "PATH="+hostPath, "SXIR_CPU_COUNT=")
	// bash looks getconf up on the PATH of host; the test binary would look it up on its own.
	want := mustRun(t, ".", host, "bash", "-c", "getconf _NPROCESSORS_ONLN")
	for _, cmd := range [][]string{
		{"-c", `source "$1"; sxir_cpu_count`, "_", scriptPath(t, "lib.sh")},
		{"-c", `eval "$(sed -n '/^mg_cpu_count()/,/^}/p' "$1")"; mg_cpu_count`, "_", memguard},
	} {
		if out, err := runIn(t, ".", host, "bash", cmd...); err != nil || out != want {
			t.Errorf("%s: the count of the host: %q, %v, want %q", filepath.Base(cmd[len(cmd)-1]), out, err, want)
		}
	}
}
