package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The memory reservations of the queue scripts (hack/memguard.sh plan, hack/memguard-lib.sh mg_key and
// mg_history_note): a command reserves its history with a margin, or the whole budget (heavy), or the light
// reservation, and the history keeps the largest peak of the command's last 8 runs.

// reservePlan runs hack/memguard.sh plan for a command with the given history (peak bytes, or none) and
// declared reservation (SXIR_MEM_RESERVE_GB in GiB, or none), and returns the res and budget values it prints.
func reservePlan(t *testing.T, key, class, history, declared string) map[string]string {
	t.Helper()
	var files map[string]string
	if history != "" {
		files = map[string]string{historyName(key): history + " " + key + "\n"}
	}
	var env []string
	if declared != "" {
		env = append(env, "SXIR_MEM_RESERVE_GB="+declared)
	}
	return reservePlanWith(t, key, class, files, env...)
}

// planMargin is the reservation that hack/memguard.sh plan gives a planned peak (known, typical or rerun): 21/16 of
// it (a quarter, and 5% more) plus 256 MiB, before the floor and the budget cap.
func planMargin(peak int) int { return peak*21/16 + 256<<20 }

// historyName is the name of the history file of a command key (hack/memguard-lib.sh mg_history_note).
func historyName(key string) string {
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])[:40]
}

// reservePlanWith runs hack/memguard.sh plan for a command with the given history files (name to content)
// and extra environment (KEY=VALUE), and returns the values it prints.
func reservePlanWith(t *testing.T, key, class string, history map[string]string, env ...string) map[string]string {
	t.Helper()
	out, err := reservePlanRun(t, key, class, history, env...)
	if err != nil {
		t.Fatalf("memguard.sh plan %s %s: %v: %s", key, class, err, out)
	}
	got := map[string]string{}
	for _, kv := range strings.Fields(out) {
		if k, v, ok := strings.Cut(kv, "="); ok {
			got[k] = v
		}
	}
	return got
}

// reservePlanErr runs hack/memguard.sh plan for a command without history and returns its output and error.
func reservePlanErr(t *testing.T, key, class string, env ...string) (string, error) {
	t.Helper()
	return reservePlanRun(t, key, class, nil, env...)
}

func reservePlanRun(t *testing.T, key, class string, history map[string]string, env ...string) (string, error) {
	t.Helper()
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU") || strings.HasPrefix(kv, "SXIR_TIME_")
	})
	// The memory reserve of the light jobs is off unless a test sets it (TestMemguardPlanKeepsTheLightMemoryReserve).
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
		"SXIR_MEM_LIGHT_RESERVE_GB=0")
	base = append(base, env...)
	for name, content := range history {
		write(t, filepath.Join(mem, "reserve", "history", name), content, 0o644)
	}
	return runIn(t, ".", base, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, class)
}

// TestMemguardPlanReservesTheHistory checks the reservation policy: a command with a history reserves its
// peak with a margin (planMargin: 21/16 and 256 MiB), capped at the budget; a command without one, in an empty history,
// reserves the whole budget when heavy and SXIR_MEM_LIGHT_GB when light; an alone job reserves the whole budget
// whatever the history.
func TestMemguardPlanReservesTheHistory(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./internal/x"
	budget := fmt.Sprint(32 * gib)
	cases := []struct {
		name, class, history, res string
	}{
		{"heavy without history", "heavy", "", budget},
		{"light without history", "light", "", fmt.Sprint(4 * gib)},
		{"alone with history", "alone", fmt.Sprint(1 << 20), budget},
		{"heavy with a small history", "heavy", fmt.Sprint(1 << 30), fmt.Sprint(planMargin(1 << 30))},
		{"light with a history", "light", fmt.Sprint(1 << 20), fmt.Sprint(planMargin(1 << 20))},
		{"history above the budget", "heavy", fmt.Sprint(40 * gib), budget},
	}
	for _, c := range cases {
		got := reservePlan(t, key, c.class, c.history, "")
		if got["res"] != c.res || got["budget"] != budget {
			t.Errorf("%s: res=%s budget=%s, want res=%s budget=%s", c.name, got["res"], got["budget"], c.res, budget)
		}
	}
}

// TestMemguardPlanDefaultBudget pins the default memory budget of the machine's tests: without
// SXIR_MEM_BUDGET_GB, the plan reads a budget of 44 GiB, and a heavy command without history reserves all of it.
func TestMemguardPlanDefaultBudget(t *testing.T) {
	const gib = 1 << 30
	got := reservePlanWith(t, "go test ./internal/x", "heavy", nil, "SXIR_MEM_BUDGET_GB=")
	if want := fmt.Sprint(44 * gib); got["budget"] != want || got["res"] != want {
		t.Errorf("budget=%s res=%s, want both %s", got["budget"], got["res"], want)
	}
}

// TestMemguardPlanDeclared checks a declared reservation (SXIR_MEM_RESERVE_GB): it replaces the history and
// the class default of a job that is not alone, at most the budget, and an alone job still reserves the
// whole budget.
func TestMemguardPlanDeclared(t *testing.T) {
	const gib = 1 << 30
	const key = "hack/gate.sh engine"
	budget := fmt.Sprint(32 * gib)
	cases := []struct {
		name, class, history, declared, res string
	}{
		{"heavy without history", "heavy", "", "15", fmt.Sprint(15 * gib)},
		{"heavy with a larger history", "heavy", fmt.Sprint(30 * gib), "15", fmt.Sprint(15 * gib)},
		{"heavy with a smaller history", "heavy", fmt.Sprint(1 * gib), "15", fmt.Sprint(15 * gib)},
		{"a fraction of a GiB", "light", "", "1.5", fmt.Sprint(3 * gib / 2)},
		{"above the budget", "heavy", "", "40", budget},
		{"alone", "alone", "", "15", budget},
	}
	for _, c := range cases {
		got := reservePlan(t, key, c.class, c.history, c.declared)
		if got["res"] != c.res {
			t.Errorf("%s: res=%s, want %s", c.name, got["res"], c.res)
		}
	}
}

// TestMemguardPlanRerun checks the plan of a rerun after a reservation stop (SXIR_MEM_RERUN=<bytes passed>):
// it reserves as a known command from the larger of the history's peak and the bytes it passed, and at least
// twice the bytes it passed, in place of a declared reservation and of the class default, at most the budget,
// and an alone job still reserves the whole budget. The stop cuts a run off at its reservation, so the peak it
// records is only a bound from below: a job stopped at 10.6 GiB reruns shared with 21.2 GiB, and stopped
// there, with the whole budget, which mg_rerun_how runs alone. A value that is not a positive number of bytes
// is refused.
func TestMemguardPlanRerun(t *testing.T) {
	const gib = 1 << 30
	const key = "hack/gate.sh engine"
	budget := fmt.Sprint(32 * gib)
	known := func(peak int) string { return fmt.Sprint(planMargin(peak)) }
	const passed1 = 10*gib + 6*gib/10 // the first reservation a job passed: 10.6 GiB
	const passed2 = 2 * passed1       // the reservation of its rerun, which it passed too
	cases := []struct {
		name, class, history, declared string
		rerun                          int
		res                            string
	}{
		{"heavy, history above the bytes passed", "heavy", fmt.Sprint(6 * gib), "", 4 * gib, known(6 * gib)},
		{"heavy, history below the bytes passed", "heavy", fmt.Sprint(1 * gib), "", 4 * gib, fmt.Sprint(8 * gib)},
		{"heavy without history", "heavy", "", "", 4 * gib, fmt.Sprint(8 * gib)},
		{"light without history", "light", "", "", 4 * gib, fmt.Sprint(8 * gib)},
		{"first rerun: twice the reservation passed", "heavy", fmt.Sprint(passed1 + gib/20), "", passed1, fmt.Sprint(passed2)},
		{"second rerun: twice reaches the budget", "heavy", fmt.Sprint(passed2 + gib/20), "", passed2, budget},
		{"declared is replaced", "heavy", fmt.Sprint(5 * gib), "2", 2 * gib, known(5 * gib)},
		{"capped at the budget", "heavy", fmt.Sprint(30 * gib), "", 20 * gib, budget},
		{"alone", "alone", fmt.Sprint(1 * gib), "", 4 * gib, budget},
	}
	for _, c := range cases {
		var files map[string]string
		if c.history != "" {
			files = map[string]string{historyName(key): c.history + " " + key + "\n"}
		}
		env := []string{fmt.Sprintf("SXIR_MEM_RERUN=%d", c.rerun)}
		if c.declared != "" {
			env = append(env, "SXIR_MEM_RESERVE_GB="+c.declared)
		}
		got := reservePlanWith(t, key, c.class, files, env...)
		if got["res"] != c.res || got["budget"] != budget {
			t.Errorf("%s: res=%s budget=%s, want res=%s budget=%s", c.name, got["res"], got["budget"], c.res, budget)
		}
	}
	for _, bad := range []string{"0", "012", "1.5", "x"} {
		mem := t.TempDir()
		env := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
			return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU")
		})
		env = append(env, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32",
			"SXIR_MEM_RERUN="+bad)
		out, err := runIn(t, ".", env, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, "heavy")
		if err == nil || !strings.Contains(out, "SXIR_MEM_RERUN") {
			t.Errorf("SXIR_MEM_RERUN=%s: want a refusal naming it, got err=%v: %s", bad, err, out)
		}
	}
}

// TestMemguardPlanDefaultsToTheTypicalPeak checks the reservation of a heavy command without history: the
// SXIR_MEM_DEFAULT_PCT percentile (nearest rank, default 90) of the peaks of the heavy commands of its kind (a
// gate, a key that runs hack/gate.sh, or any other command) with the margin, at least
// SXIR_MEM_DEFAULT_FLOOR_GB (default 4 GiB) and at most the budget; the whole budget when the history holds
// fewer than SXIR_MEM_DEFAULT_SAMPLES (default 5) such peaks. Histories of light or timed commands, histories
// without a class and history files being written ("<name>.<pid>") do not count. A light command plans the same
// percentile of the light peaks of its kind, at least SXIR_MEM_LIGHT_GB (default 4 GiB), and SXIR_MEM_LIGHT_GB
// with fewer than SXIR_MEM_DEFAULT_SAMPLES of them.
func TestMemguardPlanDefaultsToTheTypicalPeak(t *testing.T) {
	const gib = 1 << 30
	const mib = 1 << 20
	const key = "go test ./internal/new"
	const gateKey = "hack/gate.sh --base OUT code"
	budget := fmt.Sprint(32 * gib)
	margin := func(peak int) string { return fmt.Sprint(planMargin(peak)) }
	// classed returns history files of commands of the given kind ("gate" or "other") and class (none for a
	// history without a class line) with the given peaks; the keys are named by prefix.
	classed := func(kind, class, prefix string, ps ...int) map[string]string {
		h := map[string]string{}
		for i, p := range ps {
			k := fmt.Sprintf("go test ./internal/%s%d", prefix, i)
			if kind == "gate" {
				k = fmt.Sprintf("hack/gate.sh --base OUT %s%d", prefix, i)
			}
			c := fmt.Sprintf("%d %s\n", p, k)
			if class != "" {
				c += "class " + class + "\n"
			}
			h[historyName(k)] = c
		}
		return h
	}
	peaks := func(kind string, ps ...int) map[string]string { return classed(kind, "heavy", "p", ps...) }
	merge := func(a, b map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range a {
			m[k] = v
		}
		for k, v := range b {
			m[k] = v
		}
		return m
	}
	oneToTen := peaks("other", 1*gib, 2*gib, 3*gib, 4*gib, 5*gib, 6*gib, 7*gib, 8*gib, 9*gib, 10*gib)
	cases := []struct {
		name, key, class string
		history          map[string]string
		env              []string
		res              string
	}{
		{"ten peaks: the 9th is the 90th percentile", key, "heavy", oneToTen, nil, margin(9 * gib)},
		{"five peaks: the 5th is the 90th percentile", key, "heavy", peaks("other", 5*gib, 1*gib, 4*gib, 2*gib, 3*gib), nil, margin(5 * gib)},
		{"SXIR_MEM_DEFAULT_PCT=50 of ten peaks: the 5th", key, "heavy", oneToTen, []string{"SXIR_MEM_DEFAULT_PCT=50"}, margin(5 * gib)},
		{"small peaks: the floor", key, "heavy", peaks("other", 100*mib, 100*mib, 100*mib, 100*mib, 100*mib), nil, fmt.Sprint(4 * gib)},
		{"SXIR_MEM_DEFAULT_FLOOR_GB=1", key, "heavy", peaks("other", 100*mib, 100*mib, 100*mib, 100*mib, 100*mib),
			[]string{"SXIR_MEM_DEFAULT_FLOOR_GB=1"}, fmt.Sprint(1 * gib)},
		{"peaks above the budget: the budget", key, "heavy", peaks("other", 40*gib, 40*gib, 40*gib, 40*gib, 40*gib), nil, budget},
		{"four peaks: too few, the budget", key, "heavy", peaks("other", 1*gib, 1*gib, 1*gib, 1*gib), nil, budget},
		{"SXIR_MEM_DEFAULT_SAMPLES=4 with four peaks", key, "heavy", peaks("other", 1*gib, 2*gib, 3*gib, 4*gib),
			[]string{"SXIR_MEM_DEFAULT_SAMPLES=4"}, margin(4 * gib)},
		{"a command counts only the other commands", key, "heavy", merge(peaks("gate", 20*gib, 20*gib, 20*gib, 20*gib, 20*gib), peaks("other", 4*gib, 4*gib, 4*gib, 4*gib, 4*gib)), nil, margin(4 * gib)},
		{"a gate counts only the gates", gateKey, "heavy", merge(peaks("gate", 8*gib, 8*gib, 8*gib, 8*gib, 8*gib), oneToTen), nil, margin(8 * gib)},
		{"a gate without gate peaks: the budget", gateKey, "heavy", oneToTen, nil, budget},
		{"light histories do not count", key, "heavy", merge(classed("other", "light", "l", 20*gib, 20*gib, 20*gib, 20*gib, 20*gib, 20*gib), peaks("other", 8*gib, 8*gib, 8*gib, 8*gib, 8*gib)), nil, margin(8 * gib)},
		{"light histories alone: too few, the budget", key, "heavy", classed("other", "light", "l", 1*gib, 1*gib, 1*gib, 1*gib, 1*gib), nil, budget},
		{"timed histories do not count", key, "heavy", classed("other", "exclusive", "x", 1*gib, 1*gib, 1*gib, 1*gib, 1*gib), nil, budget},
		{"histories without a class do not count", key, "heavy", classed("other", "", "u", 1*gib, 1*gib, 1*gib, 1*gib, 1*gib), nil, budget},
		{"a history being written does not count", key, "heavy",
			merge(peaks("other", 4*gib, 4*gib, 4*gib, 4*gib, 4*gib), map[string]string{historyName("go test ./internal/w") + ".123": fmt.Sprintf("%d go test ./internal/w\nclass heavy\n", 30*gib)}),
			[]string{"SXIR_MEM_DEFAULT_PCT=100"}, margin(4 * gib)},
		{"light keeps SXIR_MEM_LIGHT_GB", key, "light", oneToTen, nil, fmt.Sprint(4 * gib)},
		{"light: the 90th percentile of the light peaks", key, "light", classed("other", "light", "l", 1*gib, 2*gib, 3*gib, 4*gib, 5*gib, 6*gib, 7*gib, 8*gib, 9*gib, 10*gib), nil, margin(9 * gib)},
		{"light: heavy peaks do not count", key, "light", merge(oneToTen, classed("other", "light", "l", 6*gib, 6*gib, 6*gib, 6*gib, 6*gib)), nil, margin(6 * gib)},
		{"light: small light peaks: SXIR_MEM_LIGHT_GB", key, "light", classed("other", "light", "l", 100*mib, 100*mib, 100*mib, 100*mib, 100*mib), nil, fmt.Sprint(4 * gib)},
		{"light: SXIR_MEM_LIGHT_GB=1 is the floor", key, "light", classed("other", "light", "l", 100*mib, 100*mib, 100*mib, 100*mib, 100*mib),
			[]string{"SXIR_MEM_LIGHT_GB=1"}, fmt.Sprint(1 * gib)},
		{"light: four light peaks: too few, SXIR_MEM_LIGHT_GB", key, "light", classed("other", "light", "l", 8*gib, 8*gib, 8*gib, 8*gib), nil, fmt.Sprint(4 * gib)},
		{"light: a gate counts only the light gates", gateKey, "light", merge(classed("gate", "light", "g", 6*gib, 6*gib, 6*gib, 6*gib, 6*gib), classed("other", "light", "l", 9*gib, 9*gib, 9*gib, 9*gib, 9*gib)), nil, margin(6 * gib)},
		{"alone keeps the budget", key, "alone", oneToTen, nil, budget},
		// A key is a command, which may span lines (a bash -c script, as a gate step runs) and hold
		// backslashes: it still plans the typical peak of its kind, not the whole budget.
		{"a command of several lines: the typical peak", "bash -c args='-tags x'\ngo test $args ./...", "heavy", oneToTen, nil, margin(9 * gib)},
		{"a gate of several lines: the typical gate peak", "bash -c cd x &&\nhack/gate.sh --base OUT code", "heavy",
			merge(peaks("gate", 8*gib, 8*gib, 8*gib, 8*gib, 8*gib), oneToTen), nil, margin(8 * gib)},
		// Through awk -v, the escape \. would read as ".", and the command as a gate.
		{"a command with backslashes: the typical peak of its own kind", `go test -run gate\.sh ./internal/x`, "heavy",
			merge(peaks("gate", 20*gib, 20*gib, 20*gib, 20*gib, 20*gib), oneToTen), nil, margin(9 * gib)},
	}
	for _, c := range cases {
		got := reservePlanWith(t, c.key, c.class, c.history, c.env...)
		if got["res"] != c.res || got["budget"] != budget {
			t.Errorf("%s: res=%s budget=%s, want res=%s budget=%s", c.name, got["res"], got["budget"], c.res, budget)
		}
	}
}

// TestMemguardHistoryRecordsTheClass checks the class line of mg_history_note: the class of the run whose peak the
// history's first line holds, kept while that peak stays the largest, replaced by a run that sets a larger one, and
// added to a history that has none (written by an older copy) without changing its peak.
func TestMemguardHistoryRecordsTheClass(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := append(inheritedEnv(), "SXIR_MEM_DIR="+mem)
	read := func(key string) string {
		b, _ := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName(key)))
		return string(b)
	}
	note := func(args string) {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", `source "$1"; `+args, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")); err != nil {
			t.Fatalf("%s: %v: %s", args, err, out)
		}
	}
	note(`mg_history_note "key a" 100 heavy`)
	if got, want := read("key a"), "100 key a\nclass heavy\npeaks 100/heavy\n"; got != want {
		t.Errorf("a first note: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 50 light`)
	if got, want := read("key a"), "100 key a\nclass heavy\npeaks 100/heavy 50/light\n"; got != want {
		t.Errorf("a lower peak of another class: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 200`)
	if got, want := read("key a"), "200 key a\nclass heavy\npeaks 100/heavy 50/light 200/heavy\n"; got != want {
		t.Errorf("a higher peak without a class: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 300 light`)
	if got, want := read("key a"), "300 key a\nclass light\npeaks 100/heavy 50/light 200/heavy 300/light\n"; got != want {
		t.Errorf("a higher peak of another class: %q, want %q", got, want)
	}
	write(t, filepath.Join(mem, "reserve", "history", historyName("key b")), "500 key b\n", 0o644)
	note(`mg_history_note "key b" 100 heavy`)
	if got, want := read("key b"), "500 key b\nclass heavy\npeaks 500/heavy 100/heavy\n"; got != want {
		t.Errorf("a history without a class: %q, want %q", got, want)
	}
	if m, _ := filepath.Glob(filepath.Join(mem, "reserve", "history", "*.*")); len(m) != 0 {
		t.Errorf("temporary history files stay: %v", m)
	}
}

// TestMemguardPlanKeysTheCommand checks mg_key: a worktree path is written as WT and the values of the output
// options are dropped, so that every lane shares the history of a command; the command's own words stay, and a
// command of several lines is one line (its history holds the key on its first line).
func TestMemguardPlanKeysTheCommand(t *testing.T) {
	needTools(t)
	script := `source "$1"; mg_key go test -run X -o /tmp/out.bin --base origin/main ./pkg/...` + "\n" + `mg_key --summary s.md -coverprofile c.out` +
		"\n" + `mg_key bash -c "$(printf 'a=1\ngo test --base origin/main ./x')"`
	out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatalf("mg_key: %v: %s", err, out)
	}
	want := "go test -run X -o OUT --base OUT ./pkg/...\n--summary OUT -coverprofile OUT\nbash -c a=1 go test --base OUT ./x\n"
	if out != want {
		t.Errorf("mg_key:\n%q\nwant\n%q", out, want)
	}
}

// TestMemguardHistoryOfSeveralLines checks a command of several lines end to end: mg_history_note and
// mg_history_cpu write its history under the one-line key, with the class on the second line; the typical-peak
// scan of the plan counts those histories; and the plan of the same command, given with its newlines, finds
// its own history.
func TestMemguardHistoryOfSeveralLines(t *testing.T) {
	const gib = 1 << 30
	const mib = 1 << 20
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32")
	script := `source "$1"; for i in 1 2 3 4 5; do mg_history_note "$(printf 'bash -c a=%s\ngo test ./x' "$i")" $((i * 1073741824)) heavy; done
mg_history_cpu "$(printf 'bash -c a=1\ngo test ./x')" 200 4`
	if out, err := runIn(t, ".", base, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")); err != nil {
		t.Fatalf("mg_history_note: %v: %s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName("bash -c a=1 go test ./x")))
	if err != nil {
		t.Fatalf("no history under the one-line key: %v", err)
	}
	if got, want := string(b), fmt.Sprintf("%d bash -c a=1 go test ./x\nclass heavy\npeaks %d/heavy\ncpu 200/4\n", 1*gib, 1*gib); got != want {
		t.Errorf("the history is %q, want %q", got, want)
	}
	plan := func(key string) string {
		t.Helper()
		out, err := runIn(t, ".", base, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, "heavy")
		if err != nil {
			t.Fatalf("memguard.sh plan %q: %v: %s", key, err, out)
		}
		for _, kv := range strings.Fields(out) {
			if k, v, ok := strings.Cut(kv, "="); ok && k == "res" {
				return v
			}
		}
		t.Fatalf("memguard.sh plan %q printed no res: %s", key, out)
		return ""
	}
	if got, want := plan("go test ./internal/new"), fmt.Sprint(planMargin(5*gib)); got != want {
		t.Errorf("a new command: res=%s, want the typical peak of the five histories, %s", got, want)
	}
	if got, want := plan("bash -c a=3\ngo test ./x"), fmt.Sprint(planMargin(3*gib)); got != want {
		t.Errorf("a known command of several lines: res=%s, want its own peak, %s", got, want)
	}
}

// TestMemguardHistoryKeepsTheLargestOfTheLastPeaks checks mg_history_note: the first line holds the largest peak
// of the command's last 8 runs, so a lower run keeps a larger peak (100, 50, 300 leave 300) for 8 runs, and the peak
// leaves the history once 8 runs came after it. The plan follows the first line: it reserves that peak with the
// margin, then the lower one.
func TestMemguardHistoryKeepsTheLargestOfTheLastPeaks(t *testing.T) {
	needTools(t)
	const gib = 1 << 30
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32")
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	note := func(script string) string {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", `source "$1"; `+script, "bash", lib); err != nil {
			t.Fatalf("mg_history_note: %v: %s", err, out)
		}
		b, err := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName("key one")))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	plan := func() string {
		t.Helper()
		out, err := runIn(t, ".", base, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", "key one", "heavy")
		if err != nil {
			t.Fatalf("memguard.sh plan: %v: %s", err, out)
		}
		for _, kv := range strings.Fields(out) {
			if k, v, ok := strings.Cut(kv, "="); ok && k == "res" {
				return v
			}
		}
		t.Fatalf("memguard.sh plan printed no res: %s", out)
		return ""
	}
	const big, small = 3 * gib, 1 * gib
	if got, want := note(fmt.Sprintf(`mg_history_note "key one" %d; mg_history_note "key one" %d; mg_history_note "key one" %d`, gib/10, gib/20, big)),
		fmt.Sprintf("%d key one\npeaks %d %d %d\n", big, gib/10, gib/20, big); got != want {
		t.Errorf("three runs: %q, want the largest, %d, and the three peaks", got, big)
	}
	// Seven lower runs: the large peak is still one of the last 8.
	got := note(fmt.Sprintf(`for i in 1 2 3 4 5 6 7; do mg_history_note "key one" %d; done`, small))
	if f := strings.Fields(got); len(f) == 0 || f[0] != fmt.Sprint(big) {
		t.Errorf("seven lower runs after the peak: %q, want it kept", got)
	}
	if got, want := plan(), fmt.Sprint(planMargin(big)); got != want {
		t.Errorf("the plan with the peak among the last 8 runs: res=%s, want %s", got, want)
	}
	// The eighth lower run: the large peak leaves the window.
	if got, want := note(fmt.Sprintf(`mg_history_note "key one" %d`, small)),
		fmt.Sprintf("%d key one\npeaks %s\n", small, strings.TrimSpace(strings.Repeat(fmt.Sprintf("%d ", small), 8))); got != want {
		t.Errorf("eight lower runs after the peak: %q, want %q", got, want)
	}
	if got, want := plan(), fmt.Sprint(planMargin(small)); got != want {
		t.Errorf("the plan once the peak left the last 8 runs: res=%s, want %s", got, want)
	}
}

// TestMemguardHistoryMigratesAMaxOnlyRecord checks a history that an older copy of the scripts wrote, with only the
// largest peak and no peaks line: it counts that peak as one run, so it stays for the next 7 runs and leaves at the
// eighth, and its cpu and wall lines are kept.
func TestMemguardHistoryMigratesAMaxOnlyRecord(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_MEM") })
	base = append(base, "SXIR_MEM_DIR="+mem)
	f := filepath.Join(mem, "reserve", "history", historyName("gate:old"))
	write(t, f, "900 gate:old\nclass heavy\ncpu 100/4\nwall 30\n", 0o644)
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	note := func(n int) string {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", fmt.Sprintf(`source "$1"; for i in $(seq %d); do mg_history_note gate:old 100 heavy; done`, n), "bash", lib); err != nil {
			t.Fatalf("mg_history_note: %v: %s", err, out)
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := note(1), "900 gate:old\nclass heavy\npeaks 900/heavy 100/heavy\ncpu 100/4\nwall 30\n"; got != want {
		t.Errorf("one run on an old record: %q, want %q", got, want)
	}
	if got, want := note(6), "900 gate:old\nclass heavy\npeaks 900/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy\ncpu 100/4\nwall 30\n"; got != want {
		t.Errorf("seven runs on an old record: %q, want %q", got, want)
	}
	if got, want := note(1), "100 gate:old\nclass heavy\npeaks 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy 100/heavy\ncpu 100/4\nwall 30\n"; got != want {
		t.Errorf("eight runs on an old record: %q, want %q", got, want)
	}
}

// memguard.sh reset-history forgets the history of the keys it names and no other, so that the next peak
// of the command starts its history again even below the old peak, and the plan follows that new peak.
// Without a key it fails.
func TestMemguardResetHistoryForgetsThePeak(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32")
	guard := filepath.Join(moduleRoot, "hack", "memguard.sh")
	const key, other = "gate:test-long-print", "gate:test"
	hist := filepath.Join(mem, "reserve", "history")
	write(t, filepath.Join(hist, historyName(key)), "30030643686 "+key+"\nclass heavy\n", 0o644)
	write(t, filepath.Join(hist, historyName(other)), "1073741824 "+other+"\nclass heavy\n", 0o644)
	out, err := runIn(t, ".", base, guard, "reset-history", key)
	if err != nil {
		t.Fatalf("memguard.sh reset-history: %v: %s", err, out)
	}
	if !strings.Contains(out, "30030643686") {
		t.Errorf("reset-history does not print the peak it forgot: %s", out)
	}
	if _, err := os.Stat(filepath.Join(hist, historyName(key))); !os.IsNotExist(err) {
		t.Errorf("the history of %s stays after reset-history (%v)", key, err)
	}
	if _, err := os.Stat(filepath.Join(hist, historyName(other))); err != nil {
		t.Errorf("reset-history of %s removed the history of %s: %v", key, other, err)
	}
	script := `source "$1"; mg_history_note "$2" 2147483648 heavy`
	if out, err := runIn(t, ".", base, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"), key); err != nil {
		t.Fatalf("mg_history_note: %v: %s", err, out)
	}
	out, err = runIn(t, ".", base, guard, "plan", key, "heavy")
	if err != nil {
		t.Fatalf("memguard.sh plan: %v: %s", err, out)
	}
	if want := fmt.Sprintf("res=%d ", int64(2147483648)*21/16+256<<20); !strings.Contains(out, want) {
		t.Errorf("after the reset and a peak of 2 GiB the plan is %q, want %q", out, want)
	}
	if out, err := runIn(t, ".", base, guard, "reset-history"); err == nil {
		t.Errorf("reset-history without a key succeeded: %s", out)
	}
}
