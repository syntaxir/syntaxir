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
// reservation, and the history only grows.

// reservePlan runs hack/memguard.sh plan for a command with the given history (peak bytes, or none) and
// returns the res and budget values it prints.
func reservePlan(t *testing.T, key, class, history, declared string) map[string]string {
	t.Helper()
	needTools(t)
	mem := t.TempDir()
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return strings.HasPrefix(kv, "SXIR_MEM") || strings.HasPrefix(kv, "SXIR_CPU")
	})
	base = append(base, "SXIR_MEM_DIR="+mem, "SXIR_MEM_BUILD_DIR="+memDir(t), "SXIR_CPU_BUDGET=14", "SXIR_MEM_BUDGET_GB=32")
	if declared != "" {
		base = append(base, "SXIR_MEM_RESERVE_GB="+declared)
	}
	if history != "" {
		sum := sha1.Sum([]byte(key))
		hist := filepath.Join(mem, "reserve", "history", hex.EncodeToString(sum[:])[:40])
		write(t, hist, history+" "+key+"\n", 0o644)
	}
	out, err := runIn(t, ".", base, filepath.Join(moduleRoot, "hack", "memguard.sh"), "plan", key, class)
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

// TestMemguardPlanReservesTheHistory checks the reservation policy: a command with a history reserves its
// peak with a margin (a quarter and 256 MiB), capped at the budget; a command without one reserves the whole
// budget when heavy and SXIR_MEM_LIGHT_GB when light; an alone job reserves the whole budget whatever the history.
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
		{"heavy with a small history", "heavy", fmt.Sprint(1 << 30), fmt.Sprint(1<<30*5/4 + 256<<20)},
		{"light with a history", "light", fmt.Sprint(1 << 20), fmt.Sprint(1<<20*5/4 + 256<<20)},
		{"history above the budget", "heavy", fmt.Sprint(40 * gib), budget},
	}
	for _, c := range cases {
		got := reservePlan(t, key, c.class, c.history, "")
		if got["res"] != c.res || got["budget"] != budget {
			t.Errorf("%s: res=%s budget=%s, want res=%s budget=%s", c.name, got["res"], got["budget"], c.res, budget)
		}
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

// TestMemguardPlanKeysTheCommand checks mg_key: a worktree path is written as WT and the values of the output
// options are dropped, so that every lane shares the history of a command; the command's own words stay.
func TestMemguardPlanKeysTheCommand(t *testing.T) {
	needTools(t)
	script := `source "$1"; mg_key go test -run X -o /tmp/out.bin --base origin/main ./pkg/...` + "\n" + `mg_key --summary s.md -coverprofile c.out`
	out, err := runIn(t, ".", inheritedEnv(), "bash", "-c", script, "bash", filepath.Join(moduleRoot, "hack", "memguard-lib.sh"))
	if err != nil {
		t.Fatalf("mg_key: %v: %s", err, out)
	}
	want := "go test -run X -o OUT --base OUT ./pkg/...\n--summary OUT -coverprofile OUT\n"
	if out != want {
		t.Errorf("mg_key:\n%q\nwant\n%q", out, want)
	}
}

// TestMemguardHistoryOnlyGrows checks mg_history_note: the peak of a command is kept at its largest value.
func TestMemguardHistoryOnlyGrows(t *testing.T) {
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
