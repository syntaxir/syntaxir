package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The memory reservations of the queue scripts (hack/memguard.sh plan, hack/memguard-lib.sh mg_key and
// mg_history_note): a command reserves its history with a margin, or the whole budget (heavy), or the light
// reservation, and the history's peak is the largest of the last 10 runs.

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
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv) || strings.HasPrefix(kv, "SXIR_TIME_")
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
// it reserves as a known command from the larger of the history's peak and the bytes it passed, in place of a
// declared reservation and of the class default, at most the budget, and an alone job still reserves the
// whole budget. A value that is not a positive number of bytes is refused.
func TestMemguardPlanRerun(t *testing.T) {
	const gib = 1 << 30
	const key = "hack/gate.sh engine"
	budget := fmt.Sprint(32 * gib)
	known := func(peak int) string { return fmt.Sprint(planMargin(peak)) }
	cases := []struct {
		name, class, history, declared string
		rerun                          int
		res                            string
	}{
		{"heavy, history above the bytes passed", "heavy", fmt.Sprint(6 * gib), "", 4 * gib, known(6 * gib)},
		{"heavy, history below the bytes passed", "heavy", fmt.Sprint(1 * gib), "", 4 * gib, known(4 * gib)},
		{"heavy without history", "heavy", "", "", 4 * gib, known(4 * gib)},
		{"light without history", "light", "", "", 4 * gib, known(4 * gib)},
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
			return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv)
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

// TestMemguardPlanTakesThePeakOfTheSameScript checks the reservation of a command without history that names commits:
// the largest peak, with the margin and without a floor, of the commands of its class that differ from it only in the
// commits, when the history holds at least three of them, and the default of its kind otherwise. Its own history and a
// declared reservation go before it. It stays heavy, and it plans no gate step, whose key names a digest of its packages.
func TestMemguardPlanTakesThePeakOfTheSameScript(t *testing.T) {
	const gib = 1 << 30
	const mib = 1 << 20
	const key = "bash count.sh cd6c867e9 a9cbf498a"
	type run struct {
		key, class string
		peak       int
	}
	// typical makes the default of the heavy and of the light commands margin(8 GiB).
	var typical []run
	for i := range 40 {
		typical = append(typical, run{fmt.Sprintf("go test ./internal/h%d", i), "heavy", 8 * gib}, run{fmt.Sprintf("go test ./internal/l%d", i), "light", 8 * gib})
	}
	counts := func(class string) []run {
		return []run{
			{"bash count.sh 5c8e9e172 49f45d73b", class, 300 * mib},
			{"bash count.sh e0eb84c8247609f2a819dcda4ab6f50deaf865de d79360c270737409fa0ffc1257d8743309396771", class, 600 * mib},
			{"bash count.sh 123456a abcdef0", class, 500 * mib},
		}
	}
	margin := func(peak int) string { return fmt.Sprint(planMargin(peak)) }
	cases := []struct {
		name, key, class string
		runs             []run
		env              []string
		res              string
	}{
		{"the largest of three", key, "heavy", counts("heavy"), nil, margin(600 * mib)},
		{"light", key, "light", counts("light"), nil, margin(600 * mib)},
		{"two are too few", key, "heavy", counts("heavy")[:2], nil, margin(8 * gib)},
		{"runs of another class do not count", key, "heavy", counts("light"), nil, margin(8 * gib)},
		{"another script", "bash other.sh cd6c867e9 a9cbf498a", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"another argument beside the commits", key + " out", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"a branch is no commit", "bash count.sh cd6c867e9 perf/x", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"a word of the letters a to f is no commit", "bash count.sh cd6c867e9 defaced", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"a number is no commit", "bash count.sh cd6c867e9 500000000", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"a word longer than a commit", "bash count.sh cd6c867e9 e0eb84c8247609f2a819dcda4ab6f50deaf865de1", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"six digits are no commit", "bash count.sh cd6c867e9 a9cbf4", "heavy", counts("heavy"), nil, margin(8 * gib)},
		{"its own history goes first", key, "heavy", append(counts("heavy"), run{key, "heavy", 2 * gib}), nil, margin(2 * gib)},
		{"a declared reservation goes first", key, "heavy", counts("heavy"), []string{"SXIR_MEM_RESERVE_GB=3"}, fmt.Sprint(3 * gib)},
		{"a rerun plans from what it passed", key, "heavy", counts("heavy"), []string{fmt.Sprintf("SXIR_MEM_RERUN=%d", 2*gib)}, margin(2 * gib)},
		{"alone keeps the budget", key, "alone", counts("heavy"), nil, fmt.Sprint(32 * gib)},
		{"a gate step", "gate:test a234567", "heavy", []run{
			{"gate:test a234568", "heavy", gib}, {"gate:test a234569", "heavy", gib}, {"gate:test a234560", "heavy", gib},
		}, nil, margin(8 * gib)},
		// Three gates are too few for a typical peak of their kind: the whole budget.
		{"a gate", "bash hack/gate.sh --base a234567 code", "heavy", []run{
			{"bash hack/gate.sh --base a234568 code", "heavy", gib}, {"bash hack/gate.sh --base a234569 code", "heavy", gib},
			{"bash hack/gate.sh --base a234560 code", "heavy", gib},
		}, nil, fmt.Sprint(32 * gib)},
	}
	for _, c := range cases {
		files := map[string]string{}
		for _, r := range append(slices.Clone(typical), c.runs...) {
			files[historyName(r.key)] = fmt.Sprintf("%d %s\nclass %s\n", r.peak, r.key, r.class)
		}
		got := reservePlanWith(t, c.key, c.class, files, c.env...)
		if got["res"] != c.res || got["class"] != c.class {
			t.Errorf("%s: res=%s class=%s, want res=%s class=%s", c.name, got["res"], got["class"], c.res, c.class)
		}
	}
}

// TestMemguardHistoryRecordsTheClass checks the classes of mg_history_note: each peak of the window keeps the class of
// its run (a run without one, that of the class line), and the class line is the class of the window's largest peak,
// kept while that peak stays, replaced with it, following it as it ages out, and added to a history that has none
// (written by an older copy) without changing its peak, which starts the window of peaks.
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
	if got, want := read("key a"), "100 key a\nclass heavy\npeak 100/heavy\n"; got != want {
		t.Errorf("a first note: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 50 light`)
	if got, want := read("key a"), "100 key a\nclass heavy\npeak 100/heavy 50/light\n"; got != want {
		t.Errorf("a lower peak of another class: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 200`)
	if got, want := read("key a"), "200 key a\nclass heavy\npeak 100/heavy 50/light 200/heavy\n"; got != want {
		t.Errorf("a higher peak without a class: %q, want %q", got, want)
	}
	note(`mg_history_note "key a" 300 light`)
	if got, want := read("key a"), "300 key a\nclass light\npeak 100/heavy 50/light 200/heavy 300/light\n"; got != want {
		t.Errorf("a higher peak of another class: %q, want %q", got, want)
	}
	write(t, filepath.Join(mem, "reserve", "history", historyName("key b")), "500 key b\n", 0o644)
	note(`mg_history_note "key b" 100 heavy`)
	if got, want := read("key b"), "500 key b\nclass heavy\npeak 500/heavy 100/heavy\n"; got != want {
		t.Errorf("a history without a class: %q, want %q", got, want)
	}
	// A light peak, the largest, ages out under ten heavy runs, and the class follows the largest peak left.
	note(`mg_history_note "key c" 5000 light; for i in 999 998 997 996 995 994 993 992 991 990; do mg_history_note "key c" $i heavy; done`)
	if got, want := read("key c"), "999 key c\nclass heavy\npeak 999/heavy 998/heavy 997/heavy 996/heavy 995/heavy 994/heavy 993/heavy 992/heavy 991/heavy 990/heavy\n"; got != want {
		t.Errorf("a light peak that aged out: %q, want %q", got, want)
	}
	// Of two equal largest peaks the class is that of the later run.
	note(`mg_history_note "key d" 700 light; mg_history_note "key d" 700 heavy`)
	if got, want := read("key d"), "700 key d\nclass heavy\npeak 700/light 700/heavy\n"; got != want {
		t.Errorf("two equal peaks: %q, want %q", got, want)
	}
	// A legacy window, its peaks without classes, takes the class line's for them.
	write(t, filepath.Join(mem, "reserve", "history", historyName("key e")), "900 key e\nclass light\npeak 900 100\n", 0o644)
	note(`mg_history_note "key e" 50 heavy`)
	if got, want := read("key e"), "900 key e\nclass light\npeak 900/light 100/light 50/heavy\n"; got != want {
		t.Errorf("a window without classes: %q, want %q", got, want)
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
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv)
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
	if got, want := string(b), fmt.Sprintf("%d bash -c a=1 go test ./x\nclass heavy\npeak %d/heavy\ncpu 200/4\n", 1*gib, 1*gib); got != want {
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

// TestMemguardHistoryKeepsTheLargestPeak checks mg_history_note: the peak the plan reads is the largest of the
// window's runs, so a lower run after a higher one does not lower it, and a higher one raises it. (The window ages a
// peak out after 10 later runs: TestMemguardHistoryPeakAgesOut.)
func TestMemguardHistoryKeepsTheLargestPeak(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_MEM") })
	base = append(base, "SXIR_MEM_DIR="+mem)
	script := `source "$1"; mg_history_note "key one" 100; mg_history_note "key one" 50; mg_history_note "key one" 300`
	if out, err := runIn(t, ".", base, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh")); err != nil {
		t.Fatalf("mg_history_note: %v: %s", err, out)
	}
	sum := sha1.Sum([]byte("key one"))
	b, err := os.ReadFile(filepath.Join(mem, "reserve", "history", hex.EncodeToString(sum[:])[:40]))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(b)); len(got) == 0 || got[0] != "300" {
		t.Errorf("the history is %q, want the peak 300", b)
	}
}

// memguard.sh reset-history forgets the history of the keys it names and no other, so that the next peak
// of the command starts its history again even below the old peak, and the plan follows that new peak.
// Without a key it fails.
func TestMemguardResetHistoryForgetsThePeak(t *testing.T) {
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || isCPUSetting(kv)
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

// TestMemguardHistoryPeakAgesOut checks the window of peaks of mg_history_note: the peak the plan reads is the
// largest of the last 10 runs, so an outlier holds the reservation up for 10 runs and then ages out, and a history
// that an older copy wrote (its peak alone) starts the window with that peak.
func TestMemguardHistoryPeakAgesOut(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./internal/x"
	mem := t.TempDir()
	note := historyNoter(t, mem)
	write(t, filepath.Join(mem, "reserve", "history", historyName(key)), fmt.Sprintf("%d %s\n", 23*gib, key), 0o644)
	for i := 1; i <= 10; i++ {
		note(key, 12*gib)
		got := historyFirstPeak(t, mem, key)
		if want := 23 * gib; i < 10 && got != want {
			t.Fatalf("after %d runs of 12 GiB the peak is %d, want the outlier %d still in the window", i, got, want)
		}
		if want := 12 * gib; i == 10 && got != want {
			t.Fatalf("after 10 runs of 12 GiB the peak is %d, want %d: the outlier aged out", got, want)
		}
	}
	plan := reservePlanWith(t, key, "heavy", map[string]string{historyName(key): historyText(t, mem, key)})
	if got, want := plan["res"], strconv.Itoa(planMargin(12*gib)); got != want {
		t.Errorf("the plan after the outlier aged out reserves %s, want %s", got, want)
	}
}

// TestMemguardHistoryRerunEscalates checks that a stop raises the plan of its rerun only: a run that its reservation
// stopped is not noted in the history (mg_finish; TestMemguardHistoryWindowTakesCompleteRuns), and its rerun plans
// from the reservation it passed (SXIR_MEM_RERUN), so each rerun reserves more than the run before it, however small
// the earlier runs were, while every other run of the key plans from the window of completed runs as before. A run
// that completes then notes its own peak, which plans the runs after it.
func TestMemguardHistoryRerunEscalates(t *testing.T) {
	const gib = 1 << 30
	const key = "go test ./internal/y"
	mem := t.TempDir()
	note := historyNoter(t, mem)
	for range 9 {
		note(key, gib)
	}
	plan := func(env ...string) int {
		t.Helper()
		p := reservePlanWith(t, key, "heavy", map[string]string{historyName(key): historyText(t, mem, key)}, env...)
		got, _ := strconv.Atoi(p["res"])
		return got
	}
	res := planMargin(gib)
	for range 2 {
		// The run passed its reservation res and was stopped; its rerun plans from res.
		got := plan("SXIR_MEM_RERUN=" + strconv.Itoa(res))
		if want := planMargin(res); got != want || got <= res {
			t.Fatalf("the rerun after a stop at the reservation %d reserves %d, want %d, more than the reservation it passed", res, got, want)
		}
		if other := plan(); other != planMargin(gib) {
			t.Fatalf("after a stop at %d another run of the key reserves %d, want %d, from the completed runs only", res, other, planMargin(gib))
		}
		res = got
	}
	// The last rerun completed at its peak, which plans the next run.
	note(key, 5*gib)
	if got := plan(); got != planMargin(5*gib) {
		t.Fatalf("after a completed run of 5 GiB the key reserves %d, want %d", got, planMargin(5*gib))
	}
}

// historyNoter returns a function that notes a run of a key with its peak in the history of mem (mg_history_note).
func historyNoter(t *testing.T, mem string) func(key string, peak int) {
	t.Helper()
	needTools(t)
	base := append(slices.DeleteFunc(inheritedEnv(), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_MEM") }), "SXIR_MEM_DIR="+mem)
	return func(key string, peak int) {
		t.Helper()
		if out, err := runIn(t, ".", base, "bash", "-c", `source "$1"; mg_history_note "$2" "$3" heavy`, "bash",
			filepath.Join(moduleRoot, "hack", "memguard-lib.sh"), key, strconv.Itoa(peak)); err != nil {
			t.Fatalf("mg_history_note %q %d: %v: %s", key, peak, err, out)
		}
	}
}

// historyText reads the history of a key in mem.
func historyText(t *testing.T, mem, key string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(mem, "reserve", "history", historyName(key)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// historyFirstPeak reads the peak of the first line of the history of a key in mem, the one the plan reads.
func historyFirstPeak(t *testing.T, mem, key string) int {
	t.Helper()
	f := strings.Fields(historyText(t, mem, key))
	if len(f) == 0 {
		t.Fatalf("an empty history of %q", key)
	}
	n, err := strconv.Atoi(f[0])
	if err != nil {
		t.Fatalf("the history of %q starts %q", key, f[0])
	}
	return n
}

// TestMemguardHistoryWindowTakesCompleteRuns checks which runs enter the window of peaks (mg_finish and
// mg_history_note): only a run that completed (exit 0, not stopped) enters it, with its peak. A run that ended early
// (it failed, ran past its time limit, or was stopped for its reservation or for the machine's budget) tells only a
// lower bound of the peak and leaves the window as it was, above the window's largest too: a stop noted as a peak
// would raise the plan of every later run of the key by the margin, at each stop.
func TestMemguardHistoryWindowTakesCompleteRuns(t *testing.T) {
	needTools(t)
	const gib = 1 << 30
	const key = "go test ./internal/z"
	window := fmt.Sprintf("%d %s\nclass heavy\npeak %d %d\n", 8*gib, key, 8*gib, 2*gib)
	full := fmt.Sprintf("%d %s\nclass heavy\npeak %d %d %d %d %d %d %d %d %d %d\n", 8*gib, key, 8*gib, gib, gib, gib, gib, gib, gib, gib, gib, 2*gib)
	peaks := func(v ...int) string {
		l := "peak"
		for _, p := range v {
			l += " " + strconv.Itoa(p) + "/heavy"
		}
		return l
	}
	unchanged := fmt.Sprintf("peak %d %d", 8*gib, 2*gib) // a history that the run leaves as it was
	const reservation = "memory reservation exceeded: 3 GB > 2 GB reserved for the job"
	cases := []struct {
		name, history, why, ev string
		rc, peak               int
		want                   string // the peak line after the run
	}{
		{"a complete run", window, "", "", 0, gib, peaks(8*gib, 2*gib, gib)},
		{"a failed run below the largest", window, "", "", 1, gib, unchanged},
		{"a failed run at the largest", window, "", "", 1, 8 * gib, unchanged},
		{"a failed run above the largest", window, "", "", 1, 9 * gib, unchanged},
		{"a failed run above the largest of a full window", full, "", "", 1, 9 * gib,
			fmt.Sprintf("peak %d %d %d %d %d %d %d %d %d %d", 8*gib, gib, gib, gib, gib, gib, gib, gib, gib, 2*gib)},
		{"a complete run of a full window", full, "", "", 0, 3 * gib,
			peaks(gib, gib, gib, gib, gib, gib, gib, gib, 2*gib, 3*gib)},
		{"a run past its time limit", window, "time limit exceeded after 10m0s", "", 1, gib, unchanged},
		{"a run past its time limit that its reservation stopped too", window, "time limit exceeded after 10m0s",
			"x job=probe print.test@x: " + reservation, 1, 3 * gib, unchanged},
		{"a run stopped for the machine's budget", window, "", "x job=probe print.test@x: memory budget exceeded: 40 GB > 32 GB", 1, gib,
			unchanged},
		{"a run its reservation stopped", window, reservation, "", 1, 9 * gib, unchanged},
		{"a binary its reservation stopped", window, "", "x job=probe print.test@x: " + reservation, 1, 9 * gib,
			unchanged},
		{"a binary its reservation stopped in a run that exited 0", window, "", "x job=probe print.test@x: " + reservation, 0, 9 * gib,
			unchanged},
	}
	script := `set -u
source "$1"
mg_job=probe mg_key=$P_KEY mg_plan_class=heavy mg_res_bytes=1 mg_watch= mg_time_report= mg_report=$SXIR_MEM_DIR/reports/probe
mg_time_lim=600 mg_time_ran=0 mg_time_start=$(date +%s) mg_attempts=1
mkdir -p "$SXIR_MEM_DIR/reports"
printf '%s\n' "$P_PEAK" > "$mg_report.peak"
[ -z "$P_WHY" ] || printf '%s\n' "$P_WHY" > "$mg_report"
[ -z "$P_EV" ] || printf '%s\n' "$P_EV" >> "$SXIR_MEM_DIR/events.log"
mg_c0=0 mg_t0=$(mg_now)
mg_finish "$P_RC" 2>/dev/null
echo done`
	for _, c := range cases {
		mem := t.TempDir()
		write(t, filepath.Join(mem, "reserve", "history", historyName(key)), c.history, 0o644)
		env := append(slices.DeleteFunc(inheritedEnv(), func(kv string) bool { return strings.HasPrefix(kv, "SXIR_MEM") }),
			"SXIR_MEM_DIR="+mem, "SXIR_MEM_BUDGET_GB=32", "P_KEY="+key, "P_WHY="+c.why, "P_EV="+c.ev,
			"P_RC="+strconv.Itoa(c.rc), "P_PEAK="+strconv.Itoa(c.peak))
		out, err := runIn(t, ".", env, "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
		if err != nil || !strings.Contains(out, "done") {
			t.Fatalf("%s: mg_finish: %v: %s", c.name, err, out)
		}
		var got string
		for l := range strings.Lines(historyText(t, mem, key)) {
			if strings.HasPrefix(l, "peak ") {
				got = strings.TrimSpace(l)
			}
		}
		if got != c.want {
			t.Errorf("%s: the window is %q, want %q", c.name, got, c.want)
		}
	}
}
