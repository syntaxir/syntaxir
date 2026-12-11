package archtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// gatePrintStubGo stands in for the go command in TestGateRunsPrintInAStepOfItsOwn: it logs each go list and go test
// command with the step it runs in, lists two packages for go list ./..., and lists three tests for go test -list. A
// go test fails when GATE_TEST_FAIL is "shard" and it runs the shard of TestB, or "rest" and it runs in test-long.
const gatePrintStubGo = `#!/bin/sh
case "$1" in
list) echo "$GATE_TEST_STEP: go $*" >>"$GATE_TEST_DIR/go.log"
	printf '%s\n' syntaxir.dev/sxir/internal/runtime/engine syntaxir.dev/sxir/internal/backend/codegen/golang/print; exit 0 ;;
test) ;;
*) exit 0 ;;
esac
case " $* " in *" -list "*) printf '%s\n' TestA TestB TestC ok; exit 0 ;; esac
echo "$GATE_TEST_STEP: go $*" >>"$GATE_TEST_DIR/go.log"
case "${GATE_TEST_FAIL:-}:$GATE_TEST_STEP: $* " in
"shard:test-long-print:"*" -run ^(TestB)\$ "*) echo "FAIL shard"; exit 1 ;;
rest:test-long:*) echo "FAIL rest"; exit 1 ;;
esac
`

// TestGateRunsPrintInAStepOfItsOwn runs hack/gate.sh (level full) in a scratch repository through a step wrapper, with
// stubs of the go command and of the affected-packages computation. internal/backend/codegen/golang/print, the
// longest package, must run as a step of its own (test-long-print, in its shards), apart from the step of the other
// affected packages (test-long), so that the two are jobs with reservations of their own and no go command runs both;
// when print is not affected its step is left out; and when the affected packages cannot be computed, both steps fail
// closed: print runs, and test-long runs every other package of the module, listed under the run's build tags. A
// failed shard or a failed test-long fails the gate.
func TestGateRunsPrintInAStepOfItsOwn(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	bin := t.TempDir()
	state := t.TempDir()
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join(moduleRoot, "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	write(t, filepath.Join(bin, "go"), gatePrintStubGo, 0o755)
	// The wrapper is named benchlock.sh (gate.sh's run_step picks the wrapper by its name): it names the step for the
	// go stub by the job's tag and runs the step.
	write(t, filepath.Join(state, "benchlock.sh"), "#!/bin/sh\nGATE_TEST_STEP=${1#t-gate.}; export GATE_TEST_STEP\nwhile [ \"$1\" != bash ]; do shift; done\nexec \"$@\"\n", 0o755)
	const engine, print = "syntaxir.dev/sxir/internal/runtime/engine", "syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	write(t, filepath.Join(state, "both.sh"), "#!/bin/sh\nprintf '%s\\n' "+engine+" "+print+"\n", 0o755)
	write(t, filepath.Join(state, "engine.sh"), "#!/bin/sh\nprintf '%s\\n' "+engine+"\n", 0o755)
	env := scriptEnv(t, state)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}
	run := func(affected string, vars ...string) (out, summary, golog string, err error) {
		t.Helper()
		dir := t.TempDir()
		sum := filepath.Join(dir, "summary")
		genv := append(append(env[:len(env):len(env)], "GATE_TEST_DIR="+dir, "GATE_AFFECTED_CMD="+affected,
			"GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate"), vars...)
		out, err = runIn(t, w, genv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", "HEAD", "--summary", sum, "full")
		s, _ := os.ReadFile(sum)
		l, _ := os.ReadFile(filepath.Join(dir, "go.log"))
		return out, string(s), string(l), err
	}
	gate := func(affected string) (out, summary, golog string) {
		t.Helper()
		out, summary, golog, err := run(affected)
		if err != nil {
			t.Fatalf("the gate failed: %v\n%s", err, out)
		}
		return out, summary, golog
	}
	const args = "go test -count=1 -tags sxir_long -timeout 90m"
	check := func(name, golog string, want ...string) {
		t.Helper()
		got := strings.Split(strings.TrimSpace(golog), "\n")
		if golog == "" {
			got = nil
		}
		// The shards run at the same time, so their lines come in either order.
		norm := func(l []string) string {
			c := append([]string{}, l...)
			for i := range c {
				c[i] = strings.TrimSpace(c[i])
			}
			slices.Sort(c)
			return strings.Join(c, "\n")
		}
		if norm(got) != norm(want) {
			t.Errorf("%s: the go test commands were\n%s\nwant\n%s", name, norm(got), norm(want))
		}
	}

	out, sum, golog := gate(filepath.Join(state, "both.sh"))
	if !strings.Contains(out, "gate: == test-long (beside: test-long-print)") {
		t.Errorf("test-long and test-long-print do not run as steps side by side:\n%s", out)
	}
	if !strings.Contains(sum, "test-long\texit 0") || !strings.Contains(sum, "test-long-print\texit 0") {
		t.Errorf("the summary lacks a step:\n%s", sum)
	}
	check("print affected", golog,
		"test-long: "+args+" "+engine,
		"test-long-print: "+args+" -run ^(TestA|TestC)$ "+print,
		"test-long-print: "+args+" -run ^(TestB)$ "+print)

	_, sum, golog = gate(filepath.Join(state, "engine.sh"))
	if !strings.Contains(sum, "test-long-print\tskipped (internal/backend/codegen/golang/print is not affected since HEAD)") {
		t.Errorf("the print step is not left out when print is not affected:\n%s", sum)
	}
	check("print not affected", golog, "test-long: "+args+" "+engine)

	_, _, golog = gate("false")
	check("affected packages not computed", golog,
		"test-long: go list -tags sxir_long ./...",
		"test-long-print: go list -tags sxir_long ./...",
		"test-long: "+args+" "+engine,
		"test-long-print: "+args+" -run ^(TestA|TestC)$ "+print,
		"test-long-print: "+args+" -run ^(TestB)$ "+print)

	// A failed shard of print, or a failed test-long, fails its step and the gate.
	for _, c := range []struct{ fail, step string }{{"shard", "test-long-print"}, {"rest", "test-long"}} {
		out, sum, _, err := run(filepath.Join(state, "both.sh"), "GATE_TEST_FAIL="+c.fail)
		if err == nil {
			t.Errorf("%s: the gate passed with a failed go test:\n%s", c.fail, out)
		}
		if !strings.Contains(sum, c.step+"\texit 1") {
			t.Errorf("%s: the summary does not fail %s:\n%s", c.fail, c.step, sum)
		}
	}
}
