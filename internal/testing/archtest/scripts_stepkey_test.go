package archtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestGateStepsKeyTheirHistoryByStep runs hack/gate.sh twice at the full level in a scratch repository, the way
// run-gate.sh runs a gate, with affected-package lists that differ (GATE_AFFECTED_CMD): the wrapper of the steps
// records the reservation key it is given (SXIR_MEM_KEY), and both gates give the test-long step the same key,
// "gate:test-long", and each step of a package of GATE_HEAVY a key of its own name, so that each gate reserves the
// peak the step reached in the gates before it.
func TestGateStepsKeyTheirHistoryByStep(t *testing.T) {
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
	stubGateEnv(t, w)
	log := filepath.Join(state, "wrapper.log")
	// The stub is named benchlock.sh (gate.sh's run_step picks the wrapper by its name); it records the key and the
	// tag of the step and runs nothing.
	write(t, filepath.Join(state, "benchlock.sh"), "#!/bin/sh\necho \"${SXIR_MEM_KEY-unset} $1\" >> '"+log+"'\n", 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))
	var keys []string
	for i, pkgs := range []string{"syntaxir.dev/sxir/internal/runtime/vm", "syntaxir.dev/sxir/pkg/runtime/libgo\nsyntaxir.dev/sxir/internal/runtime/engine\nsyntaxir.dev/sxir/internal/runtime/vm"} {
		affected := filepath.Join(state, "affected"+string(rune('0'+i))+".sh")
		write(t, affected, "#!/bin/sh\nprintf '%s\\n' '"+pkgs+"'\n", 0o755)
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		gateEnv := append(append([]string{}, env...), "GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate",
			"GATE_AFFECTED_CMD="+affected, "SXIR_TRAIN=t")
		out, err := runIn(t, w, gateEnv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "full")
		if err != nil {
			t.Fatalf("gate %d: %v\n%s", i, err, out)
		}
		rec, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("gate %d: the wrapper ran no step: %v\n%s", i, err, out)
		}
		keys = append(keys, strings.TrimSpace(string(rec)))
	}
	// The first gate affects no package of GATE_HEAVY, so only test-long runs; the second affects two, which run in
	// steps of their own beside test-long, each keyed by its own name, and test-long keeps its key for the package
	// left to it.
	libgo, engine := heavyStep("test-long", "pkg/runtime/libgo"), heavyStep("test-long", "internal/runtime/engine")
	want := []string{
		"gate:test-long t-gate.test-long",
		strings.Join(slices.Sorted(slices.Values([]string{"gate:test-long t-gate.test-long", "gate:" + libgo + " t-gate." + libgo, "gate:" + engine + " t-gate." + engine})), "\n"),
	}
	for i, k := range keys {
		got := strings.Join(slices.Sorted(slices.Values(strings.Split(k, "\n"))), "\n")
		if got != want[i] {
			t.Errorf("gate %d: the steps ran with the keys and tags\n%s\nwant\n%s", i, got, want[i])
		}
	}
}

// TestMemKeyNamesTheJobOnly checks SXIR_MEM_KEY: mg_key gives it, folded to one line, in place of the command, and a
// job queued with it (testslot.sh) records its peak under the key while the command runs without it, so that the
// jobs the command queues key their own commands. SXIR_CPU_AT_PLAN, which plans the job's admission, does not reach
// the command either.
func TestMemKeyNamesTheJobOnly(t *testing.T) {
	needTools(t)
	lib := filepath.Join(moduleRoot, "hack", "memguard-lib.sh")
	cases := []struct{ key, want string }{
		{"", "go test ./x"},
		{"gate:test-long", "gate:test-long"},
		{"gate:a\nb", "gate:a b"},
	}
	for _, c := range cases {
		out, err := runIn(t, ".", append(inheritedEnv(), "SXIR_MEM_KEY="+c.key), "bash", "-c", `source "$1"; mg_key go test ./x`, "bash", lib)
		if err != nil {
			t.Fatalf("mg_key with SXIR_MEM_KEY=%q: %v: %s", c.key, err, out)
		}
		if got := strings.TrimSpace(out); got != c.want {
			t.Errorf("mg_key with SXIR_MEM_KEY=%q: %q, want %q", c.key, got, c.want)
		}
	}

	state := t.TempDir()
	env := append(scriptEnv(t, state), "SXIR_MEM_KEY=gate:step", "SXIR_CPU_AT_PLAN=1")
	seen := filepath.Join(state, "seen")
	cmd := `echo "${SXIR_MEM_KEY-unset} ${SXIR_CPU_AT_PLAN-unset}" > '` + seen + `'; perl -e 'my $x = "x" x (64 << 20); sleep 2'`
	if out, err := runIn(t, moduleRoot, env, "bash", scriptPath(t, "testslot.sh"), "bash", "-c", cmd); err != nil {
		t.Fatalf("testslot.sh: %v\n%s", err, out)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != "unset unset" {
		t.Errorf("the command ran with SXIR_MEM_KEY and SXIR_CPU_AT_PLAN %q, want both unset", got)
	}
	hist := filepath.Join(state, "mem", "reserve", "history")
	h, err := os.ReadFile(filepath.Join(hist, historyName("gate:step")))
	if err != nil {
		names, _ := os.ReadDir(hist)
		t.Fatalf("no history under the key gate:step: %v (history: %v)", err, names)
	}
	if f := strings.Fields(string(h)); len(f) < 2 || f[1] != "gate:step" {
		t.Errorf("the history is %q, want the key gate:step", h)
	}
}
