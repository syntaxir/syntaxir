package archtest

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// gateHeavyRel are the packages of GATE_HEAVY in hack/gate.sh other than internal/backend/codegen/golang/print, in
// its order: each runs in a step of its own when it is affected.
var gateHeavyRel = []string{
	"internal/backend/codegen/common",
	"internal/backend/codegen/typescript/print",
	"internal/runtime/engine",
	"internal/testing/archtest",
	"internal/frontend/parser",
	"pkg/runtime/libgo",
	"internal/analysis/complexity",
	"spec/language",
	"internal/testing/complexitytest",
}

// heavyStep is the name of the step of base (test or test-long) for the package rel of GATE_HEAVY.
func heavyStep(base, rel string) string { return base + "." + strings.ReplaceAll(rel, "/", ".") }

// heavySkipped returns the summary lines ("NAME skipped (REASON)") of the steps of base for the packages of
// GATE_HEAVY when none is affected since HEAD, with print in the given number of shards, in plan order.
func heavySkipped(base string, shards int) []string {
	const reason = " is not affected since HEAD)"
	var l []string
	for k := range shards {
		l = append(l, base+"-print."+strconv.Itoa(k)+" skipped (internal/backend/codegen/golang/print"+reason)
	}
	for _, rel := range gateHeavyRel {
		l = append(l, heavyStep(base, rel)+" skipped ("+rel+reason)
	}
	return l
}

// gatePrintStubGo stands in for the go command in TestGateRunsHeavyPackagesInStepsOfTheirOwn: it logs each go list
// and go test command with the step it runs in, lists three packages for go list ./... (engine and print, which are
// in GATE_HEAVY, and state, which is not), and lists three tests for go test -list, or fails that list when
// GATE_TEST_NOLIST is set. A go test fails when GATE_TEST_FAIL is "shard" and it runs the shard of TestB, "rest" and
// it runs in test-long, or "pkg" and it runs in the step of engine.
const gatePrintStubGo = `#!/bin/sh
case "$1" in
list) echo "$GATE_TEST_STEP: go $*" >>"$GATE_TEST_DIR/go.log"
	printf '%s\n' syntaxir.dev/sxir/internal/runtime/engine syntaxir.dev/sxir/internal/runtime/state syntaxir.dev/sxir/internal/backend/codegen/golang/print; exit 0 ;;
test) ;;
*) exit 0 ;;
esac
case " $* " in *" -list "*) [ -z "${GATE_TEST_NOLIST:-}" ] || exit 1; printf '%s\n' TestC TestA TestB ok; exit 0 ;; esac
echo "$GATE_TEST_STEP: go $*" >>"$GATE_TEST_DIR/go.log"
case "${GATE_TEST_FAIL:-}:$GATE_TEST_STEP: $* " in
"shard:test-long-print."*" -run ^(TestB)\$ "*) echo "FAIL shard"; exit 1 ;;
rest:test-long:*) echo "FAIL rest"; exit 1 ;;
pkg:test-long.internal.runtime.engine:*) echo "FAIL pkg"; exit 1 ;;
esac
`

// TestGateRunsHeavyPackagesInStepsOfTheirOwn runs hack/gate.sh (level full) in a scratch repository through a step
// wrapper, with stubs of the go command and of the affected-packages computation. Each affected package of
// GATE_HEAVY must run as a step of its own: internal/backend/codegen/golang/print, the longest package, in one step
// per shard of its tests (test-long-print.K), every other one in test-long.PATH, apart from the step of the other
// affected packages (test-long), so that each is a job with a reservation and a CPU share of its own and no go
// command runs two of them. Each step of one package asks its wrapper for a single binary (SXIR_MEM_PROCS=1), and
// every step asks to be admitted only with the threads of its plan (SXIR_CPU_AT_PLAN=1). A package of GATE_HEAVY that
// is not affected has its step listed as skipped, and so is test-long when every affected package has a step of its
// own. When the affected packages cannot be computed, every step fails
// closed: every package of GATE_HEAVY runs in its step, and test-long runs every other package of the module, listed
// under the run's build tags. A shard whose test list fails runs the whole package. A failed shard, package step or
// test-long fails the gate.
func TestGateRunsHeavyPackagesInStepsOfTheirOwn(t *testing.T) {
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
	stubGateEnv(t, w)
	write(t, filepath.Join(bin, "go"), gatePrintStubGo, 0o755)
	// The wrapper is named benchlock.sh (gate.sh's run_step picks the wrapper by its name): it names the step for the
	// go stub by the job's tag, logs the planning variables that the gate gave the job, and runs the step.
	write(t, filepath.Join(state, "benchlock.sh"), `#!/bin/sh
GATE_TEST_STEP=${1#t-gate.}; export GATE_TEST_STEP
echo "$GATE_TEST_STEP procs=${SXIR_MEM_PROCS:-} at-plan=${SXIR_CPU_AT_PLAN:-}" >>"$GATE_TEST_DIR/wrap.log"
while [ "$1" != bash ]; do shift; done
exec "$@"
`, 0o755)
	const engine, other, print = "syntaxir.dev/sxir/internal/runtime/engine", "syntaxir.dev/sxir/internal/runtime/state", "syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	write(t, filepath.Join(state, "all.sh"), "#!/bin/sh\nprintf '%s\\n' "+engine+" "+other+" "+print+"\n", 0o755)
	write(t, filepath.Join(state, "engine.sh"), "#!/bin/sh\nprintf '%s\\n' "+engine+" "+other+"\n", 0o755)
	write(t, filepath.Join(state, "engine-only.sh"), "#!/bin/sh\nprintf '%s\\n' "+engine+"\n", 0o755)
	env := scriptEnv(t, state)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}
	type result struct{ out, summary, golog, wrap string }
	run := func(affected string, vars ...string) (result, error) {
		t.Helper()
		dir := t.TempDir()
		sum := filepath.Join(dir, "summary")
		genv := append(append(env[:len(env):len(env)], "GATE_TEST_DIR="+dir, "GATE_AFFECTED_CMD="+affected,
			"GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate", "SXIR_TRAIN=t"), vars...)
		out, err := runIn(t, w, genv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", "HEAD", "--summary", sum, "full")
		s, _ := os.ReadFile(sum)
		l, _ := os.ReadFile(filepath.Join(dir, "go.log"))
		wl, _ := os.ReadFile(filepath.Join(dir, "wrap.log"))
		return result{out, string(s), string(l), string(wl)}, err
	}
	gate := func(affected string, vars ...string) result {
		t.Helper()
		r, err := run(affected, vars...)
		if err != nil {
			t.Fatalf("the gate failed: %v\n%s", err, r.out)
		}
		return r
	}
	// The steps run at the same time, so their lines come in any order.
	norm := func(s string) string {
		var l []string
		for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				l = append(l, line)
			}
		}
		slices.Sort(l)
		return strings.Join(l, "\n")
	}
	check := func(name, got string, want ...string) {
		t.Helper()
		if norm(got) != norm(strings.Join(want, "\n")) {
			t.Errorf("%s: got\n%s\nwant\n%s", name, norm(got), norm(strings.Join(want, "\n")))
		}
	}
	const args = "go test -count=1 -tags sxir_long -timeout 90m"
	engineStep := heavyStep("test-long", "internal/runtime/engine")
	shardAC := "test-long-print.1: " + args + " -run ^(TestA|TestC)$ " + print
	shardB := "test-long-print.0: " + args + " -run ^(TestB)$ " + print

	r := gate(filepath.Join(state, "all.sh"))
	if !strings.Contains(r.out, "gate: == test-long-print.0 (beside: test-long-print.1 "+engineStep+" test-long)") {
		t.Errorf("the shards of print, the step of engine and test-long do not run as steps side by side:\n%s", r.out)
	}
	for _, s := range []string{"test-long-print.0\texit 0", "test-long-print.1\texit 0", engineStep + "\texit 0", "test-long\texit 0"} {
		if !strings.Contains(r.summary, s) {
			t.Errorf("the summary lacks %q:\n%s", s, r.summary)
		}
	}
	for _, rel := range gateHeavyRel {
		if rel == "internal/runtime/engine" {
			continue
		}
		if s := heavyStep("test-long", rel) + "\tskipped (" + rel + " is not affected since HEAD)"; !strings.Contains(r.summary, s) {
			t.Errorf("the summary does not list the step of %s as left out:\n%s", rel, r.summary)
		}
	}
	check("all affected", r.golog, shardAC, shardB, engineStep+": "+args+" "+engine, "test-long: "+args+" "+other)
	check("all affected: the jobs' planning", r.wrap,
		"test-long-print.0 procs=1 at-plan=1", "test-long-print.1 procs=1 at-plan=1", engineStep+" procs=1 at-plan=1",
		"test-long procs=3 at-plan=1")

	// The step of the other packages runs GATE_REST_PROCS binaries at once, whatever its reservation; a bad value is
	// a usage error before any step.
	r = gate(filepath.Join(state, "all.sh"), "GATE_REST_PROCS=5")
	check("GATE_REST_PROCS", r.wrap,
		"test-long-print.0 procs=1 at-plan=1", "test-long-print.1 procs=1 at-plan=1", engineStep+" procs=1 at-plan=1",
		"test-long procs=5 at-plan=1")
	if r, err := run(filepath.Join(state, "all.sh"), "GATE_REST_PROCS=0"); err == nil || !strings.Contains(r.out, "GATE_REST_PROCS must be a positive integer") || r.wrap != "" {
		t.Errorf("GATE_REST_PROCS=0 was accepted or ran a step (wrap log %q):\n%s", r.wrap, r.out)
	}

	r = gate(filepath.Join(state, "engine.sh"))
	for _, s := range []string{"test-long-print.0\tskipped (internal/backend/codegen/golang/print is not affected since HEAD)", "test-long-print.1\tskipped (internal/backend/codegen/golang/print is not affected since HEAD)"} {
		if !strings.Contains(r.summary, s) {
			t.Errorf("the print steps are not left out when print is not affected:\n%s", r.summary)
		}
	}
	check("print not affected", r.golog, engineStep+": "+args+" "+engine, "test-long: "+args+" "+other)

	// When every affected package has a step of its own, test-long is left out: it would queue only to test nothing.
	r = gate(filepath.Join(state, "engine-only.sh"))
	if s := "test-long\tskipped (no affected package is without a step of its own)"; !strings.Contains(r.summary, s) {
		t.Errorf("test-long is not left out when every affected package has a step of its own:\n%s", r.summary)
	}
	check("only engine affected", r.golog, engineStep+": "+args+" "+engine)
	check("only engine affected: the jobs' planning", r.wrap, engineStep+" procs=1 at-plan=1")

	// One shard (GATE_SHARDS=1) is print unsharded in one step.
	r = gate(filepath.Join(state, "all.sh"), "GATE_SHARDS=1")
	check("one shard", r.golog, "test-long-print: "+args+" "+print, engineStep+": "+args+" "+engine, "test-long: "+args+" "+other)

	// When the affected packages cannot be computed, every package of GATE_HEAVY runs in its step, and test-long lists
	// the module under the run's build tags and runs its other packages.
	r = gate("false")
	want := []string{shardAC, shardB, "test-long: go list -tags sxir_long ./...", "test-long: " + args + " " + other}
	for _, rel := range gateHeavyRel {
		want = append(want, heavyStep("test-long", rel)+": "+args+" syntaxir.dev/sxir/"+rel)
	}
	check("affected packages not computed", r.golog, want...)

	// A shard whose test list fails runs the whole package, so that none of its tests is left out.
	r = gate(filepath.Join(state, "all.sh"), "GATE_TEST_NOLIST=1")
	check("no test list", r.golog, "test-long-print.0: "+args+" "+print, "test-long-print.1: "+args+" "+print,
		engineStep+": "+args+" "+engine, "test-long: "+args+" "+other)

	// A failed shard of print, a failed step of one package, or a failed test-long fails its step and the gate.
	for _, c := range []struct{ fail, step string }{{"shard", "test-long-print.0"}, {"pkg", engineStep}, {"rest", "test-long"}} {
		r, err := run(filepath.Join(state, "all.sh"), "GATE_TEST_FAIL="+c.fail)
		if err == nil {
			t.Errorf("%s: the gate passed with a failed go test:\n%s", c.fail, r.out)
		}
		if !strings.Contains(r.summary, c.step+"\texit 1") {
			t.Errorf("%s: the summary does not fail %s:\n%s", c.fail, c.step, r.summary)
		}
	}
}
