//go:build sxir_long

package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func init() { carryMutants = true }

// carryGo stands in for the go command: it answers go env, logs the package of each go test to $CARRY_LOG, and fails the
// test of the package whose import path $CARRY_FAIL ends with.
const carryGo = `#!/bin/sh
case $1 in
env) echo go1.27.1; exit 0 ;;
test) ;;
vet) # the first step: every run has its run.json and the mark of this step by now
	for d in "$CARRY_PASSES"/*/; do [ -s "$d/run.json" ] && [ -s "$d/started-vet.json" ] || { echo "no run.json or mark in $d"; exit 1; }; done
	exit 0 ;;
*) exit 0 ;;
esac
for p; do :; done
[ "$p" != . ] || exit 0
echo "$p" >> "$CARRY_LOG"
case $p in *"${CARRY_FAIL:-none}") exit 1 ;; esac
exit 0
`

// TestTrainCarriesAPass gates and lands a train with the real hack/gate.sh and hack/gate-carry.py and a stub of go. The
// gate of one tip fails in a later step; the gate of the next tip, which changes a test file of another package, does not
// run the step that passed before again, and says which run it comes from; a third gate names that run too, not the second
// one, which carried the step. The landing recomputes all of it: it refuses when the record of the run that executed the
// step is gone, or says that the step failed, whatever the later gates reported, and otherwise records the carried step
// with the run. A step that neither ran nor has a pass is refused as well.
func TestTrainCarriesAPass(t *testing.T) {
	r := newLandRepo(t)
	tmp := filepath.Dir(r.w)
	log := filepath.Join(tmp, "go.log")
	const engine, arch, vm = "internal/runtime/engine", "internal/testing/archtest", "internal/runtime/vm"
	for _, f := range []string{"gate.sh", "gate-carry.py", "gate-env.sh"} {
		copyHackFile(t, r.w, f)
	}
	write(t, filepath.Join(r.w, "hack", "vet-tags.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	write(t, filepath.Join(r.w, "hack", "gate-inputs.txt"), engine+" "+engine+"\n", 0o644)
	for _, p := range []string{engine, arch, vm} {
		write(t, filepath.Join(r.w, p, "p.go"), "package p\n", 0o644)
		write(t, filepath.Join(r.w, p, "p_test.go"), "package p\n", 0o644)
	}
	mustRun(t, r.w, r.env, "git", "add", ".")
	mustRun(t, r.w, r.env, "git", "commit", "-q", "-m", "Add the packages", "-m", "The test needs them.")
	mustRun(t, r.w, r.env, "git", "push", "-q", "origin", "main")
	affected := filepath.Join(tmp, "carry-affected.sh")
	write(t, affected, "#!/bin/sh\nprintf 'syntaxir.dev/sxir/%s\\n' "+engine+" "+arch+" "+vm+"\n", 0o755)
	bin := filepath.Join(tmp, "bin")
	write(t, filepath.Join(bin, "go"), carryGo, 0o755)
	r.env = append(r.env, "GATE_AFFECTED_CMD="+affected, "CARRY_LOG="+log, "CARRY_PASSES="+filepath.Join(r.state, "gates", "passes"), "SKIP_NODE=1", "GATE_PARALLEL=0")
	for i, kv := range r.env {
		if strings.HasPrefix(kv, "PATH=") {
			r.env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}

	mustRun(t, r.w, r.env, "git", "checkout", "-q", "-b", "feat/x")
	commit(t, r.w, r.env, "internal/testing/archtest/x_test.go")
	if out, err := r.train("", "stack", "x", "feat/x"); err != nil {
		t.Fatalf("stack: %v\n%s", err, out)
	}
	wt := filepath.Join(r.state, "wt", "train-x")
	ran := func() string {
		b, _ := os.ReadFile(log)
		os.Remove(log)
		return strings.ReplaceAll(strings.Join(strings.Fields(string(b)), " "), "syntaxir.dev/sxir/", "")
	}
	gate := func(ok bool, env ...string) string {
		t.Helper()
		keep := r.env
		r.env = append(r.env[:len(r.env):len(r.env)], env...)
		out, err := r.train("", "gate", "x", "code")
		r.env = keep
		if (err == nil) != ok {
			t.Fatalf("gate: %v, want ok %v\n%s", err, ok, out)
		}
		return out
	}

	failed := gate(false, "CARRY_FAIL="+arch)
	if got := ran(); got != engine+" "+arch {
		t.Fatalf("the first gate ran %q\n%s", got, failed)
	}
	runs, _ := filepath.Glob(filepath.Join(r.state, "gates", "passes", "*"))
	if len(runs) != 1 {
		t.Fatalf("%d runs are recorded, want 1", len(runs))
	}
	first := runs[0]
	// A gate of a train does not start on a tree with an uncommitted file.
	write(t, filepath.Join(wt, "untracked"), "x\n", 0o644)
	if out := gate(false); !strings.Contains(out, "the tree has uncommitted changes") || !strings.Contains(out, "no step ran") || ran() != "" {
		t.Errorf("the gate on a dirty tree:\n%s", out)
	}
	if err := os.Remove(filepath.Join(wt, "untracked")); err != nil {
		t.Fatal(err)
	}
	carried := regexp.MustCompile(`(?m)^test\.internal\.runtime\.engine\tcarried \(passed on [0-9a-f]{9} in ` + regexp.QuoteMeta(filepath.Base(first)) + `\)$`)
	for _, f := range []string{"internal/testing/archtest/y_test.go", "internal/testing/archtest/z_test.go"} {
		commit(t, wt, r.env, f)
		out := gate(true)
		if got := ran(); got != arch+" "+vm {
			t.Errorf("the gate after %s ran %q, want no %s\n%s", f, got, engine, out)
		}
		if !carried.MatchString(out) {
			t.Errorf("the summary after %s does not say where the pass comes from:\n%s", f, out)
		}
	}

	land := func(problem string) {
		t.Helper()
		out, err := r.train("", "land", "x")
		if err == nil || !strings.Contains(out, problem) {
			t.Fatalf("land: %v, want %q\n%s", err, problem, out)
		}
	}
	// The record of the run that executed the step is gone, or is a failure.
	step := filepath.Join(first, "step-test.internal.runtime.engine.json")
	pass, err := os.ReadFile(step)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(step); err != nil {
		t.Fatal(err)
	}
	land("test.internal.runtime.engine did not run, and no pass of it holds")
	write(t, step, strings.Replace(string(pass), `"exit": 0`, `"exit": 1`, 1), 0o600)
	land("test.internal.runtime.engine did not run, and no pass of it holds (it failed with the same inputs")
	write(t, step, "{", 0o600)
	land("test.internal.runtime.engine did not run, and no pass of it holds (the run " + filepath.Base(first) + " is damaged")
	write(t, step, string(pass), 0o600)
	// A step of the tip's own run that always runs has no record.
	runs, _ = filepath.Glob(filepath.Join(r.state, "gates", "passes", "*"))
	vet := filepath.Join(runs[len(runs)-1], "step-vet.json")
	b, err := os.ReadFile(vet)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(vet); err != nil {
		t.Fatal(err)
	}
	land("vet did not run, and no pass of it holds")
	// A record of the tip's own run is damaged, and then its run.json, although an older run is whole.
	own := filepath.Dir(vet)
	write(t, vet, "", 0o600)
	land("the run " + filepath.Base(own) + " of this tip is damaged")
	write(t, vet, string(b), 0o600)
	if b, err = os.ReadFile(filepath.Join(own, "run.json")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(own, "run.json"), "", 0o600)
	land("the run " + filepath.Base(own) + " of this tip is damaged")
	write(t, filepath.Join(own, "run.json"), string(b), 0o600)

	// The run of the tip on GitHub Actions, which a stack of code needs.
	land("needs a passed Actions run")
	tip := strings.TrimSpace(mustRun(t, wt, r.env, "git", "rev-parse", "HEAD"))
	write(t, filepath.Join(r.state, "gates", "train-x.actions"), "tip="+tip+" suite=full run=x\n", 0o644)
	out, err := r.train("", "land", "x")
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	lines, _ := os.ReadFile(filepath.Join(r.state, "landing-train.md"))
	if want := " (carried: test.internal.runtime.engine from " + filepath.Base(first) + ")\n"; !strings.Contains(string(lines), "LANDED train-x ") || !strings.HasSuffix(string(lines), want) {
		t.Errorf("the landing line does not name the carried step:\n%s", lines)
	}
}
