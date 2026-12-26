package archtest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// gateStubGo stands in for the go command in the scratch repository of TestGateGroupRunsStepsTogether: it logs its
// arguments and, for go test, its memory guard (GOFLAGS, the job and the reservations it holds), and its go test, the
// test-long step, waits until both other steps of the group have started when
// GATE_TEST_WAIT is set, failing when they do not start within 30 seconds.
const gateStubGo = `#!/bin/sh
echo "go $*" >>"$GATE_TEST_DIR/log"
[ "$1" = test ] || exit 0
echo "mem GOFLAGS=$GOFLAGS job=$SXIR_MEM_JOB reserved=$(cat "$SXIR_MEM_DIR"/reserve/holders/* 2>/dev/null | awk '{ print $4 "/" $5 }' | tr '\n' ' ')" >>"$GATE_TEST_DIR/log"
echo "start test-long" >>"$GATE_TEST_DIR/log"
echo "test-long $SXIR_CPU_BUDGET" >>"$GATE_TEST_DIR/cpu"
: >"$GATE_TEST_DIR/test.started"
if [ -n "${GATE_TEST_WAIT:-}" ]; then
	n=0
	while [ ! -e "$GATE_TEST_DIR/alpha.started" ] || [ ! -e "$GATE_TEST_DIR/ref.started" ]; do
		n=$((n + 1)); [ "$n" -lt 300 ] || { echo "test-long: the other steps did not start beside it"; exit 3; }
		sleep 0.1
	done
fi
echo "end test-long" >>"$GATE_TEST_DIR/log"
`

// gateStubStep is a stub of hack/test-alpha-parsers.sh or hack/test-reference-tags.sh: NAME is its marker, and it
// exits with $GATE_TEST_<RC> (default 0).
func gateStubStep(name, rc string) string {
	return `#!/bin/sh
echo "start ` + name + `" >>"$GATE_TEST_DIR/log"
: >"$GATE_TEST_DIR/` + name + `.started"
echo "` + name + ` $SXIR_CPU_BUDGET" >>"$GATE_TEST_DIR/cpu"
if [ -n "${GATE_TEST_WAIT:-}" ]; then
	n=0
	while [ ! -e "$GATE_TEST_DIR/test.started" ]; do
		n=$((n + 1)); [ "$n" -lt 300 ] || { echo "` + name + `: test-long did not start beside it"; exit 3; }
		sleep 0.1
	done
fi
echo "output of ` + name + `"
echo "end ` + name + `" >>"$GATE_TEST_DIR/log"
exit "${GATE_TEST_` + rc + `:-0}"
`
}

// TestGateGroupRunsStepsTogether runs hack/gate.sh (level engine) in a scratch repository with stubs of the go
// command, of the affected-packages computation and of the alpha-parsers and reference-tags scripts. The long-tier
// tests, alpha-parsers and reference-tags must run at the same time (each stub waits for the others to start), the
// summary must list every step in plan order with its own exit code, a failed step of the group must fail the gate
// and stop it after the group, before generate, and GATE_PARALLEL=0 must run the steps one after the other.
func TestGateGroupRunsStepsTogether(t *testing.T) {
	needTools(t)
	// The test runs as a step of a gate, which sets GATE_STEP_WRAP; its scratch gates must not inherit it.
	t.Setenv("GATE_STEP_WRAP", filepath.Join(moduleRoot, ".agents", "scripts", "benchlock.sh"))
	t.Setenv("GATE_STEP_TAG", "outer")
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	bin := t.TempDir()
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	stubGateEnv(t, w)
	copyMemguardLib(t, w)
	write(t, filepath.Join(w, "hack", "test-alpha-parsers.sh"), gateStubStep("alpha", "ALPHA_RC"), 0o755)
	write(t, filepath.Join(w, "hack", "test-reference-tags.sh"), gateStubStep("ref", "REF_RC"), 0o755)
	write(t, filepath.Join(w, "hack", "vet-tags.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	write(t, filepath.Join(w, "affected.sh"), "#!/bin/sh\nprintf '%s\\n' syntaxir.dev/sxir/internal/runtime/state '# generate' '# alpha'\n", 0o755)
	write(t, filepath.Join(bin, "go"), gateStubGo, 0o755)
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD="+filepath.Join(w, "affected.sh"))
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}

	type result struct {
		out, log, cpu string
		summary       []string
		failed        bool
	}
	gate := func(keep bool, vars ...string) result {
		t.Helper()
		dir := t.TempDir()
		sum := filepath.Join(dir, "summary")
		args := []string{filepath.Join(w, "hack", "gate.sh"), "--base", "HEAD", "--summary", sum}
		if keep {
			args = append(args, "--keep-going")
		}
		out, err := runIn(t, w, append(append(env[:len(env):len(env)], "GATE_TEST_DIR="+dir, "SXIR_TRAIN=t"), vars...), "bash", append(args, "engine")...)
		s, rerr := os.ReadFile(sum)
		if rerr != nil {
			t.Fatalf("no summary: %v\n%s", rerr, out)
		}
		l, _ := os.ReadFile(filepath.Join(dir, "log"))
		c, _ := os.ReadFile(filepath.Join(dir, "cpu"))
		var lines []string
		for line := range strings.SplitSeq(strings.TrimSpace(string(s)), "\n") {
			f := strings.Split(line, "\t")
			lines = append(lines, f[0]+" "+f[1])
		}
		cpu := strings.Split(strings.TrimSpace(string(c)), "\n")
		slices.Sort(cpu)
		return result{out, string(l), strings.Join(cpu, "; "), lines, err != nil}
	}
	want := func(r result, failed bool, summary ...string) {
		t.Helper()
		if r.failed != failed {
			t.Errorf("the gate failed: %v, want %v\n%s", r.failed, failed, r.out)
		}
		if strings.Join(r.summary, "; ") != strings.Join(summary, "; ") {
			t.Errorf("summary\n%s\nwant\n%s\noutput:\n%s", strings.Join(r.summary, "\n"), strings.Join(summary, "\n"), r.out)
		}
	}

	// The affected packages leave out every package of GATE_HEAVY, so their steps (test_steps) are planned and left
	// out: the two shards of internal/backend/codegen/golang/print and one step for each other package.
	heavyLeftOut := strings.Join(heavySkipped("test-long", 2), "; ")
	r := gate(false, "GATE_TEST_WAIT=1")
	want(r, false, "fmt exit 0", "build exit 0", "vet exit 0", "vet-tags exit 0", heavyLeftOut, "test-long exit 0", "alpha-parsers exit 0", "reference-tags exit 0", "generate exit 0")
	for _, s := range []string{"gate: == test-long (beside: alpha-parsers reference-tags)", "gate: == alpha-parsers (output; it ran beside test-long)\noutput of alpha", "gate: == reference-tags (output; it ran beside test-long)\noutput of ref"} {
		if !strings.Contains(r.out, s) {
			t.Errorf("the output has no %q:\n%s", s, r.out)
		}
	}

	// The steps of the group split the CPU budget among them (hack/memguard.sh share).
	if r.cpu != "alpha 14/3; ref 14/3; test-long 14/3" {
		t.Errorf("the steps of the group ran with the CPU budgets %q, want each a third of 14", r.cpu)
	}

	r = gate(false, "GATE_TEST_WAIT=1", "GATE_TEST_ALPHA_RC=4")
	want(r, true, "fmt exit 0", "build exit 0", "vet exit 0", "vet-tags exit 0", heavyLeftOut, "test-long exit 0", "alpha-parsers exit 4", "reference-tags exit 0")

	r = gate(true, "GATE_TEST_WAIT=1", "GATE_TEST_ALPHA_RC=4", "GATE_TEST_REF_RC=5")
	want(r, true, "fmt exit 0", "build exit 0", "vet exit 0", "vet-tags exit 0", heavyLeftOut, "test-long exit 0", "alpha-parsers exit 4", "reference-tags exit 5", "generate exit 0")

	// A gate run outside the queue scripts is a guarded job of its own: its go commands start their binaries through
	// memguard, and it holds the memory reservation of its class.
	if !strings.Contains(r.log, "mem GOFLAGS=-exec=") || !strings.Contains(r.log, " job=gate.") || !strings.Contains(r.log, "reserved=gate/light ") {
		t.Errorf("a light gate is not guarded as a job with a light reservation:\n%s", r.log)
	}
	r = gate(false, "SXIR_MEM_CLASS=heavy")
	if !regexp.MustCompile(`reserved=gate/heavy `).MatchString(r.log) {
		t.Errorf("a heavy gate does not reserve its memory as a heavy job:\n%s", r.log)
	}

	r = gate(false, "GATE_PARALLEL=0", "GATE_TEST_ALPHA_RC=4")
	want(r, true, "fmt exit 0", "build exit 0", "vet exit 0", "vet-tags exit 0", heavyLeftOut, "test-long exit 0", "alpha-parsers exit 4")
	if !strings.Contains(r.log, "end test-long\nstart alpha\nend alpha\n") || strings.Contains(r.log, "start ref") {
		t.Errorf("GATE_PARALLEL=0 does not run the steps one after the other:\n%s", r.log)
	}
	if r.cpu != "alpha 14; test-long 14" {
		t.Errorf("the steps that ran one after the other had the CPU budgets %q, want the whole 14 each", r.cpu)
	}
}

// TestGateAutoChoosesLevels runs hack/gate.sh --dry-run auto in a scratch repository over changes of different
// paths, with a stub of the affected-packages computation that prints $GATE_TEST_AFFECTED, and checks the levels it
// chooses: engine for the engine, a generator or the runtime, or when generation or alpha-parsers is affected; code
// when only packages are affected, and when a path outside the site paths that affects no package changed; docs
// beside either when the site paths changed; and docs and engine when the affected packages cannot be computed.
func TestGateAutoChoosesLevels(t *testing.T) {
	needTools(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate.sh"))
	if err != nil {
		t.Fatal(err)
	}
	w := t.TempDir()
	write(t, filepath.Join(w, "hack", "gate.sh"), string(b), 0o755)
	paths, err := os.ReadFile(filepath.Join("..", "..", "..", "hack", "gate-paths.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "gate-paths.sh"), string(paths), 0o644)
	copyHackFile(t, w, "gate-levels.sh")
	stubGateEnv(t, w)
	write(t, filepath.Join(w, "affected.sh"), "#!/bin/sh\n[ -z \"${GATE_TEST_FAIL:-}\" ] || exit 1\nprintf '%b' \"$GATE_TEST_AFFECTED\"\n", 0o755)
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD="+filepath.Join(w, "affected.sh"))
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	for _, c := range []struct {
		name, dir, affected, fail string // the change adds the file x in dir
		want                      []string
	}{
		{"engine", "internal/runtime/engine", "p\n", "", []string{"engine"}},
		{"generator", "internal/backend/codegen/golang/print", "p\n", "", []string{"engine"}},
		{"generate", "internal/middleend/flowlower", "p\n# generate\n", "", []string{"engine"}},
		{"alpha", "testdata/grammars", "# alpha\n", "", []string{"engine"}},
		{"code", "internal/lsp", "p\n", "", []string{"code"}},
		{"docs and code", "docs", "p\n", "", []string{"docs", "code"}},
		{"docs", "spec", "", "", []string{"docs"}},
		{"no package", ".agents", "", "", []string{"code"}},
		{"failed", "internal/lsp", "p\n", "1", []string{"docs", "engine"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			mustRun(t, w, env, "git", "checkout", "-q", "--detach", "main")
			write(t, filepath.Join(w, c.dir, "x"), c.name+"\n", 0o644)
			mustRun(t, w, env, "git", "add", ".")
			mustRun(t, w, env, "git", "commit", "-q", "-m", c.name)
			out, err := runIn(t, w, append(env[:len(env):len(env)], "GATE_TEST_AFFECTED="+c.affected, "GATE_TEST_FAIL="+c.fail), "bash", "hack/gate.sh", "--base", "main", "--dry-run", "auto")
			if (err != nil) != (c.fail != "") { // the dry run lists the affected packages and fails with their computation
				t.Fatalf("gate.sh: %v\n%s", err, out)
			}
			if !strings.Contains(out, "gate: auto chose "+strings.Join(c.want, " ")+" (") {
				t.Errorf("want the levels %v:\n%s", c.want, out)
			}
			if steps := slices.Contains(c.want, "engine"); steps != strings.Contains(out, "  alpha-parsers") {
				t.Errorf("the plan has alpha-parsers: %v, want %v:\n%s", !steps, steps, out)
			}
		})
	}
}

// TestReferenceTagsSplitTheBudget runs hack/test-reference-tags.sh in a scratch tree with four tags and
// a stub go that logs, per tag, the -p, GOMAXPROCS and CPU budget of its go test: in a wired
// environment the tags that run at once split the budget (hack/memguard.sh share), and outside one
// they keep the caller's settings.
func TestReferenceTagsSplitTheBudget(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	bin := t.TempDir()
	for _, f := range []string{"test-reference-tags.sh", "memguard.sh", "build-flags.sh"} {
		b, err := os.ReadFile(filepath.Join(moduleRoot, "hack", f))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(w, "hack", f), string(b), 0o755)
	}
	for _, tag := range []string{"a", "b", "c", "d"} {
		write(t, filepath.Join(w, "p"+tag, "x.go"), "//go:build sxir_"+tag+"\n\npackage p"+tag+"\n", 0o644)
	}
	write(t, filepath.Join(bin, "go"), `#!/bin/sh
[ "$1" = test ] || exit 0
tag=; p=
for f in $GOFLAGS; do case $f in -tags=*) tag=${f#-tags=} ;; -p=*) p=$f ;; esac; done
echo "$tag $p $GOMAXPROCS $SXIR_CPU_BUDGET" >> "$LOG"
`, 0o755)
	base := slices.DeleteFunc(inheritedEnv(), func(kv string) bool {
		return (strings.HasPrefix(kv, "SXIR_") && kv != cpuCountPin) || strings.HasPrefix(kv, "GOFLAGS=") || strings.HasPrefix(kv, "GOMAXPROCS=") || strings.HasPrefix(kv, "TAG_JOBS=")
	})
	for i, kv := range base {
		if strings.HasPrefix(kv, "PATH=") {
			base[i] = "PATH=" + bin + string(os.PathListSeparator) + strings.TrimPrefix(kv, "PATH=")
		}
	}
	run := func(vars ...string) []string {
		t.Helper()
		log := filepath.Join(t.TempDir(), "log")
		env := append(append(base[:len(base):len(base)], "LOG="+log, "GOFLAGS=-exec=/x/memguard-1-exec -p=3", "GOMAXPROCS=4"), vars...)
		if out, err := runIn(t, w, env, "sh", filepath.Join(w, "hack", "test-reference-tags.sh")); err != nil {
			t.Fatalf("%v: %v\n%s", vars, err, out)
		}
		b, _ := os.ReadFile(log)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		slices.Sort(lines)
		return lines
	}
	for _, c := range []struct {
		vars []string
		want string // per tag: -p, GOMAXPROCS and budget
	}{
		{[]string{"SXIR_CPU_BUDGET=14"}, "-p=1 3 3"},
		{[]string{"SXIR_CPU_BUDGET=14", "TAG_JOBS=2"}, "-p=1 6 7"},
		{nil, "-p=3 4 "},
	} {
		var want []string
		for _, tag := range []string{"a", "b", "c", "d"} {
			want = append(want, strings.TrimRight("sxir_"+tag+" "+c.want, " "))
		}
		got := run(c.vars...)
		for i := range got {
			got[i] = strings.TrimRight(got[i], " ")
		}
		if !slices.Equal(got, want) {
			t.Errorf("%v: the tags ran with\n%s\nwant\n%s", c.vars, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}
