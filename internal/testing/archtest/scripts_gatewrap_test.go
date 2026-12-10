package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGateStepsRunThroughTheirWrapper runs hack/gate.sh in a scratch repository with GATE_STEP_WRAP set, the way
// run-gate.sh runs a gate: the gate itself is no job, and each step runs through the wrapper as a job of its
// own, with the step's memory class (light for vet) and the gate's nice level. The wrapper here records what it
// is given and runs the step; the step fails (there is no module in the scratch repository), which is not the
// point: the test reads the record of the step's invocation and the summary line of the step.
func TestGateStepsRunThroughTheirWrapper(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	state := t.TempDir()
	env := scriptEnv(t, state)
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	log := filepath.Join(state, "wrapper.log")
	// The stub is named benchlock.sh: gate.sh's run_step picks the wrapper by its name.
	wrap := "#!/bin/sh\necho \"$SXIR_MEM_CLASS $SXIR_CPU_NICE $*\" >> '" + log + "'\nwhile [ \"$1\" != bash ]; do shift; done\nexec \"$@\"\n"
	write(t, filepath.Join(state, "benchlock.sh"), wrap, 0o755)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	gateEnv := append(append([]string{}, env...),
		"GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate", "GATE_NICE=15")
	// The gate fails at its first step (no module here); the wrapper's record shows that the step ran through it.
	out, _ := runIn(t, w, gateEnv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "docs")
	rec, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("the wrapper ran no step: %v\n%s", err, out)
	}
	if !strings.Contains(string(rec), "light 15 t-gate.vet bash -c go vet ./...") {
		t.Errorf("the vet step did not run through the wrapper as a light job of its own:\n%s\ngate output:\n%s", rec, out)
	}
	if n := strings.Count(string(rec), "\n"); n != 1 {
		t.Errorf("the wrapper ran %d steps, want exactly the first one (the gate stops at the failure):\n%s", n, rec)
	}
}

// TestNodeCheckFailsBeforeQueuing checks that a TypeScript run names the missing node before it queues: testslot.sh
// exits with the message and holds no slot. It runs with a PATH that has no node (skipped when the system
// PATH of the test has one).
func TestNodeCheckFailsBeforeQueuing(t *testing.T) {
	needTools(t)
	if out, err := runIn(t, t.TempDir(), []string{"PATH=/usr/bin:/bin"}, "bash", "-c", "command -v node"); err == nil && out != "" {
		t.Skip("node is on /usr/bin:/bin; the missing-node case cannot be built here")
	}
	state := t.TempDir()
	env := append(scriptEnv(t, state), "PATH=/usr/bin:/bin", "HOME="+t.TempDir())
	out, err := runIn(t, t.TempDir(), env, "bash", scriptPath(t, "testslot.sh"), "go", "test", "./internal/testing/tooltest/...")
	if err == nil {
		t.Fatalf("a TypeScript run without node was queued:\n%s", out)
	}
	if !strings.Contains(out, "node is not on PATH") {
		t.Errorf("the failure does not name node:\n%s", out)
	}
}
