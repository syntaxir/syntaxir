package archtest

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestGateStepsKeyTheirHistoryByStep runs hack/gate.sh at the full level in a scratch repository, the way run-gate.sh
// runs a gate, with affected-package lists (GATE_AFFECTED_CMD) that differ and then repeat: the wrapper of the steps
// records the reservation key it is given (SXIR_MEM_KEY). Each step of a package of GATE_HEAVY has a key of its own
// name, and the test-long step, which runs the other affected packages, the key of its name and its packages,
// "gate:test-long@<digest>": the same packages give the same key, whatever their order, and other packages another,
// so that each gate reserves the peak the step reached over the same packages in the gates before it.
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
	const vm, value = "syntaxir.dev/sxir/internal/runtime/vm", "syntaxir.dev/sxir/pkg/runtime/value"
	sets := []string{
		vm,
		"syntaxir.dev/sxir/pkg/runtime/libgo\nsyntaxir.dev/sxir/internal/runtime/engine\n" + vm,
		vm + "\n" + value,
		value + "\n" + vm,
	}
	for i, pkgs := range sets {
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
	// The first gate affects no package of GATE_HEAVY, so only test-long runs; the second affects two more, which run
	// in steps of their own beside it, each keyed by its own name, while test-long runs the same package as in the
	// first. The third and the fourth run one other set of packages, listed in two orders.
	libgo, engine := heavyStep("test-long", "pkg/runtime/libgo"), heavyStep("test-long", "internal/runtime/engine")
	rest := func(pkgs ...string) string {
		return "gate:test-long@" + gateDigest(t, pkgs...) + " t-gate.test-long"
	}
	want := []string{
		rest(vm),
		strings.Join(slices.Sorted(slices.Values([]string{rest(vm), "gate:" + libgo + " t-gate." + libgo, "gate:" + engine + " t-gate." + engine})), "\n"),
		rest(vm, value),
		rest(vm, value),
	}
	if want[0] == want[2] {
		t.Fatalf("two sets of packages have one key %q", want[0])
	}
	for i, k := range keys {
		got := strings.Join(slices.Sorted(slices.Values(strings.Split(k, "\n"))), "\n")
		if got != want[i] {
			t.Errorf("gate %d: the steps ran with the keys and tags\n%s\nwant\n%s", i, got, want[i])
		}
	}
}

// gateDigest is the digest that hack/gate.sh keys a step of the packages by: the first 12 hexadecimal digits of the
// SHA-1 of the packages, sorted, one to a line.
func gateDigest(t *testing.T, pkgs ...string) string {
	t.Helper()
	s := slices.Sorted(slices.Values(pkgs))
	sum := sha1.Sum([]byte(strings.Join(s, "\n") + "\n"))
	return hex.EncodeToString(sum[:])[:12]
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

// TestGateShardsKeyTheirHistoryByTestList runs hack/gate.sh at the full level in a scratch repository with only
// internal/backend/codegen/golang/print affected, whose test files change from gate to gate. Each shard runs every
// N-th test of the tree's sorted test list, so it is keyed by its name and the digest of the names of the tests that
// the package's test files declare, "gate:test-long-print.K@<digest>": the same names give the same key, whatever the
// files that declare them and their order, and another list another key, so that the peak of a shard of one list
// never plans a shard of another.
func TestGateShardsKeyTheirHistoryByTestList(t *testing.T) {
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
	write(t, filepath.Join(state, "benchlock.sh"), "#!/bin/sh\necho \"${SXIR_MEM_KEY-unset} $1\" >> '"+log+"'\n", 0o755)
	const print = "syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	affected := filepath.Join(state, "affected.sh")
	write(t, affected, "#!/bin/sh\necho "+print+"\n", 0o755)
	dir := filepath.Join(w, "internal", "backend", "codegen", "golang", "print")
	write(t, filepath.Join(dir, "a_test.go"), "package print\n", 0o644)
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))
	gate := func(files map[string]string) string {
		t.Helper()
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			write(t, filepath.Join(dir, name), "package print\n\n"+body, 0o644)
		}
		if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		gateEnv := append(append([]string{}, env...), "GATE_STEP_WRAP="+filepath.Join(state, "benchlock.sh"), "GATE_STEP_TAG=t-gate",
			"GATE_AFFECTED_CMD="+affected, "SXIR_TRAIN=t")
		out, err := runIn(t, w, gateEnv, "bash", filepath.Join(w, "hack", "gate.sh"), "--base", base, "--summary", filepath.Join(state, "sum"), "full")
		if err != nil {
			t.Fatalf("the gate failed: %v\n%s", err, out)
		}
		rec, err := os.ReadFile(log)
		if err != nil {
			t.Fatalf("the wrapper ran no step: %v\n%s", err, out)
		}
		return strings.Join(slices.Sorted(slices.Values(strings.Split(strings.TrimSpace(string(rec)), "\n"))), "\n")
	}
	shards := func(names ...string) string {
		d := gateDigest(t, names...)
		return "gate:test-long-print.0@" + d + " t-gate.test-long-print.0\ngate:test-long-print.1@" + d + " t-gate.test-long-print.1"
	}
	one := gate(map[string]string{"a_test.go": "func TestB(t *testing.T) {}\n\nfunc helper() {}\n\nfunc TestA(t *testing.T) {}\n"})
	if want := shards("TestA", "TestB"); one != want {
		t.Errorf("the shards ran with the keys and tags\n%s\nwant\n%s", one, want)
	}
	// The same tests, declared in two files in another order, give the same keys.
	if same := gate(map[string]string{"b_test.go": "func TestA(t *testing.T) {}\n", "c_test.go": "func TestB(t *testing.T) {}\n"}); same != one {
		t.Errorf("the same test list in other files has the keys\n%s\nwant\n%s", same, one)
	}
	// Another list gives other keys.
	other := gate(map[string]string{"a_test.go": "func TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {}\n\nfunc FuzzC(f *testing.F) {}\n\nfunc ExampleD() {}\n"})
	if want := shards("ExampleD", "FuzzC", "TestA", "TestB"); other != want || other == one {
		t.Errorf("another test list has the keys\n%s\nwant\n%s, apart from those of the first list", other, want)
	}
}
