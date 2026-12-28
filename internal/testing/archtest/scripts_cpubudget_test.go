package archtest

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestMemguardDefaultCPUBudget pins the CPU budget that the scripts take when SXIR_CPU_BUDGET is not set: every CPU
// of the machine for the jobs together, and the CPUs less 4 for a job that runs alone. A timed run takes the latter as
// its GOMAXPROCS, so the recorded timings compare only while it stays the same.
func TestMemguardDefaultCPUBudget(t *testing.T) {
	needTools(t)
	const key = "go test ./internal/x"
	for _, c := range []struct {
		cpus, class, max, total string
	}{
		{"18", "heavy", "12", "18"},
		{"18", "light", "4", "18"},
		{"18", "alone", "14", "18"},
		{"8", "heavy", "6", "8"},
		{"8", "alone", "4", "8"},
		{"4", "alone", "1", "4"},
	} {
		got := reservePlanWith(t, key, c.class, nil, "SXIR_CPU_BUDGET=", "SXIR_CPU_COUNT="+c.cpus)
		if got["cpumax"] != c.max || got["total"] != c.total {
			t.Errorf("%s on %s CPUs: cpumax=%s total=%s, want cpumax=%s total=%s", c.class, c.cpus, got["cpumax"], got["total"], c.max, c.total)
		}
	}
	// A rerun alone passes the budget of the shared jobs to its plan.
	if got := reservePlanWith(t, key, "alone", nil, "SXIR_CPU_BUDGET=18", cpuCountPin); got["cpumax"] != "14" {
		t.Errorf("alone with a budget of every CPU: cpumax=%s, want 14", got["cpumax"])
	}

	var base []string
	for _, kv := range inheritedEnv() {
		if !strings.HasPrefix(kv, "SXIR_") && !strings.HasPrefix(kv, "GOFLAGS=") && !strings.HasPrefix(kv, "GOMAXPROCS=") {
			base = append(base, kv)
		}
	}
	base = append(base, cpuCountPin, "SXIR_MEM_DIR="+t.TempDir(), "SXIR_MEM_BUILD_DIR="+memDir(t))
	for _, c := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"a shared job", nil, nil, "export SXIR_CPU_BUDGET='18'"},
		{"a timed run", nil, []string{"timed"}, "export GOMAXPROCS='14'"},
		{"a timed run given every CPU", []string{"SXIR_CPU_BUDGET=18"}, []string{"timed"}, "export GOMAXPROCS='14'"},
		{"a timed run given fewer", []string{"SXIR_CPU_BUDGET=10"}, []string{"timed"}, "export GOMAXPROCS='10'"},
	} {
		args := append([]string{filepath.Join(moduleRoot, "hack", "memguard.sh"), "env"}, c.args...)
		out := mustRun(t, ".", append(base[:len(base):len(base)], c.env...), "bash", args...)
		if !strings.Contains(out, c.want+"\n") {
			t.Errorf("%s: want %s in\n%s", c.name, c.want, out)
		}
	}
}
