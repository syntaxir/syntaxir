package archtest

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestMemguardPlanTimeLimit pins the time limit of a job in the plan (tlim, seconds of run time):
// SXIR_TIME_LIMIT when it is set (seconds, or with the unit s, m or h), else twice the longest of the command's last
// runs (the history's wall line), at least the floor of its kind and at most 8 hours. The floor is 30 minutes for a
// light or heavy job, 2 hours for a gate step, 4 hours for a long-tier job (a gate:test-long step or a command with
// sxir_long), a job that runs alone and a whole gate (a key that runs hack/gate.sh), or SXIR_TIME_FLOOR_S. Every job
// so has a deadline, which the shadow time of the barrier counts on (hack/memguard-lib.sh mg_res_shadow).
func TestMemguardPlanTimeLimit(t *testing.T) {
	const key = "go test ./internal/x"
	walls := func(w string) map[string]string {
		return map[string]string{historyName(key): fmt.Sprintf("1000 %s\nclass heavy\nwall %s\n", key, w)}
	}
	cases := []struct {
		name, key, class string
		history          map[string]string
		env              []string
		want             string
	}{
		{"light without runs", key, "light", nil, nil, "1800"},
		{"heavy without runs", key, "heavy", nil, nil, "1800"},
		{"alone", key, "alone", nil, nil, "14400"},
		{"gate step", "gate:vet", "light", nil, nil, "7200"},
		{"heavy gate step", "gate:reference-tags", "heavy", nil, nil, "7200"},
		{"long-tier gate step", "gate:test-long.internal.runtime.engine", "heavy", nil, nil, "14400"},
		{"whole-tree gate step", "gate:test-all", "heavy", nil, nil, "14400"},
		{"long-tier command", "go test -tags sxir_long ./internal/x", "heavy", nil, nil, "14400"},
		{"whole gate", "hack/gate.sh code", "heavy", nil, nil, "14400"},
		{"whole gate in a lane", "bash WT/hack/gate.sh --base OUT engine", "light", nil, nil, "14400"},
		{"declared seconds", key, "light", nil, []string{"SXIR_TIME_LIMIT=5"}, "5"},
		{"declared minutes", key, "light", nil, []string{"SXIR_TIME_LIMIT=30m"}, "1800"},
		{"declared hours", key, "heavy", nil, []string{"SXIR_TIME_LIMIT=2h"}, "7200"},
		{"cached runs stay at the floor", key, "heavy", walls("10 20 30"), nil, "1800"},
		{"an uncached run sets the limit", key, "heavy", walls("3 3 3 3 3 3 3 3 3 1200"), nil, "2400"},
		{"the longest run, not a percentile", key, "heavy", walls("1 1 1 1 1 1 1 1 1 1000"), []string{"SXIR_TIME_FLOOR_S=1"}, "2000"},
		{"the longest run, not the last", key, "heavy", walls("1 1000 1"), []string{"SXIR_TIME_FLOOR_S=1"}, "2000"},
		{"a small floor", key, "heavy", walls("10 20 30"), []string{"SXIR_TIME_FLOOR_S=1"}, "60"},
		{"at most 8 hours", key, "heavy", walls("20000"), nil, "28800"},
		{"a floor past 8 hours", key, "heavy", walls("10"), []string{"SXIR_TIME_FLOOR_S=36000"}, "36000"},
	}
	for _, c := range cases {
		h := c.history
		if h != nil && c.key != key {
			t.Fatalf("%s: a history needs the test's key", c.name)
		}
		got := reservePlanWith(t, c.key, c.class, h, c.env...)
		if got["tlim"] != c.want {
			t.Errorf("%s: tlim=%q, want %s", c.name, got["tlim"], c.want)
		}
	}
	for _, bad := range []string{"0", "05", "5d", "m", "-1"} {
		if out, err := reservePlanErr(t, key, "heavy", "SXIR_TIME_LIMIT="+bad); err == nil {
			t.Errorf("SXIR_TIME_LIMIT=%s was accepted: %s", bad, out)
		}
	}
	if out, err := reservePlanErr(t, key, "heavy", "SXIR_TIME_FLOOR_S=1h"); err == nil {
		t.Errorf("SXIR_TIME_FLOOR_S=1h was accepted: %s", out)
	}
}

// TestGateSummaryGivesTheRunTimeOfEachStep runs hack/gate.sh in a scratch repository with a step wrapper that
// reports two runs of 40 s and 2 s (SXIR_TIME_REPORT, as hack/memguard-lib.sh adds each run of a job): the summary
// line of the step gives its seconds from start to end and, as "ran 42s", the run time net of its queue waits.
func TestGateSummaryGivesTheRunTimeOfEachStep(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	state := t.TempDir()
	env := scriptEnv(t, state)
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", f))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(w, "hack", f), string(b), 0o755)
	}
	write(t, filepath.Join(state, "benchlock.sh"), "#!/bin/sh\n[ -z \"$SXIR_TIME_REPORT\" ] || printf '40\\n2\\n' >> \"$SXIR_TIME_REPORT\"\n", 0o755)
	stubGateEnv(t, w)
	write(t, filepath.Join(state, "affected.sh"), "#!/bin/sh\nprintf '%s\\n' syntaxir.dev/sxir/internal/runtime/vm\n", 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	sum := filepath.Join(state, "sum")
	gateEnv := append(append([]string{}, env...), "GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate",
		"GATE_AFFECTED_CMD="+filepath.Join(state, "affected.sh"), "SXIR_TRAIN=t")
	out, err := runIn(t, w, gateEnv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", "HEAD", "--summary", sum, "full")
	if err != nil {
		t.Fatalf("gate: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(sum)
	if !regexp.MustCompile(`(?m)^test-long\texit 0\t\d+s\tran 42s$`).Match(b) {
		t.Errorf("the summary does not give the run time of the step test-long as ran 42s:\n%s", b)
	}
}
