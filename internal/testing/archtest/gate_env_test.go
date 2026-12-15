package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubGateEnv puts a check of the environment that always passes into a scratch repository whose gate runs stubs.
func stubGateEnv(t *testing.T, w string) {
	t.Helper()
	write(t, filepath.Join(w, "hack", "gate-env.sh"), "#!/bin/sh\nexit 0\n", 0o755)
}

// TestGateEnvReportsEveryProblem runs hack/gate-env.sh with tools that are missing or too old and with alpha-parsers
// checkouts that a train cannot use: it names every problem of the needs that it is given, and none of the others.
func TestGateEnvReportsEveryProblem(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	copyHackFile(t, w, "gate-env.sh")
	write(t, filepath.Join(w, "go.mod"), "module m\n\ngo 1.27.1\n", 0o644)
	write(t, filepath.Join(w, "hack", "test-alpha-parsers.sh"), "#!/bin/sh\n[ \"$1\" = --check ] || exit 9\n[ -z \"$STUB_DRIFT\" ] || { echo \"$STUB_DRIFT\"; exit 1; }\n", 0o755)
	bin := t.TempDir()
	write(t, filepath.Join(bin, "go"), "#!/bin/sh\n[ -z \"$STUB_GO\" ] || echo \"$STUB_GO\"\n", 0o755)
	write(t, filepath.Join(bin, "node"), "#!/bin/sh\n[ -z \"$STUB_NODE\" ] || echo \"$STUB_NODE\"\n", 0o755)
	base := append(scriptEnv(t, t.TempDir()), "PATH="+bin+":/usr/bin:/bin", "SKIP_NODE=", "STUB_GO=go1.27.1", "STUB_NODE=22.18.0")
	alpha := filepath.Join(t.TempDir(), "alpha")
	write(t, filepath.Join(alpha, "x"), "x\n", 0o644)
	mustRun(t, alpha, base, "git", "init", "-q", "-b", "main")
	mustRun(t, alpha, base, "git", "add", ".")
	mustRun(t, alpha, base, "git", "commit", "-q", "-m", "Seed")
	dirty := filepath.Join(t.TempDir(), "dirty")
	mustRun(t, alpha, base, "git", "clone", "-q", alpha, dirty)
	write(t, filepath.Join(dirty, "y"), "y\n", 0o644)
	base = append(base, "SXIR_ALPHA_PARSERS="+alpha)
	const all = "go python3 node alpha-parsers"
	for _, c := range []struct {
		name, needs string
		env         []string
		want        []string
	}{
		{"all present", all, nil, nil},
		{"go is older", "go", []string{"STUB_GO=go1.27.0"}, []string{"go 1.27.0 is older than go 1.27.1"}},
		{"go is a development build", "go", []string{"STUB_GO=devel go1.28-0123abc Tue Dec 1 10:00:00 2026"}, nil},
		{"go does not run", "go", []string{"STUB_GO="}, []string{"go is not on PATH"}},
		{"node is older", "node", []string{"STUB_NODE=22.9.1"}, []string{"node 22.9.1 is older"}},
		{"node does not run", "node", []string{"STUB_NODE="}, []string{"node is not on PATH"}},
		{"node is opted out of", "node", []string{"STUB_NODE=", "SKIP_NODE=1"}, nil},
		{"node is not needed", "go", []string{"STUB_NODE="}, nil},
		{"the checkout differs", "alpha-parsers", []string{"STUB_DRIFT=json.sxir differs"}, []string{"does not fit this tree", "json.sxir differs"}},
		{"the checkout is dirty", "alpha-parsers", []string{"SXIR_ALPHA_PARSERS=" + dirty}, []string{"uncommitted changes"}},
		{"skipped in a train", "alpha-parsers", []string{"SXIR_ALPHA_PARSERS=skip", "SXIR_TRAIN=t"}, []string{"SXIR_ALPHA_PARSERS=skip in a landing train"}},
		{"skipped outside a train", "alpha-parsers", []string{"SXIR_ALPHA_PARSERS=skip"}, nil},
		{"several", all, []string{"STUB_GO=go1.26", "STUB_NODE=20.0.0", "SXIR_ALPHA_PARSERS=skip", "SXIR_TRAIN=t"}, []string{"go 1.26 is older", "node 20.0.0 is older", "in a landing train"}},
	} {
		out, err := runIn(t, w, append(base[:len(base):len(base)], c.env...), "bash", append([]string{"hack/gate-env.sh"}, strings.Fields(c.needs)...)...)
		if (err != nil) != (len(c.want) > 0) {
			t.Errorf("%s: %v\n%s", c.name, err, out)
		}
		for _, s := range c.want {
			if !strings.Contains(out, s) {
				t.Errorf("%s: no %q in\n%s", c.name, s, out)
			}
		}
	}
}

// TestGateStopsOnItsSettings runs hack/gate.sh with two settings that are no numbers and a failing check of the
// environment: it reports all three and runs no step.
func TestGateStopsOnItsSettings(t *testing.T) {
	needTools(t)
	w := t.TempDir()
	for _, f := range []string{"gate.sh", "gate-levels.sh", "gate-paths.sh"} {
		copyHackFile(t, w, f)
	}
	write(t, filepath.Join(w, "hack", "gate-env.sh"), "#!/bin/sh\necho \"needs: $*\"\nexit 1\n", 0o755)
	write(t, filepath.Join(w, "affected.sh"), "#!/bin/sh\necho syntaxir.dev/sxir/internal/runtime/engine\n", 0o755)
	write(t, filepath.Join(w, "benchlock.sh"), "#!/bin/sh\necho ran >> ran\n", 0o755)
	env := append(scriptEnv(t, t.TempDir()), "GATE_AFFECTED_CMD="+filepath.Join(w, "affected.sh"), "GATE_STEP_WRAP="+filepath.Join(w, "benchlock.sh"), "GATE_SHARDS=x", "GATE_REST_PROCS=0")
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	out, err := runIn(t, w, env, "bash", "hack/gate.sh", "--base", "HEAD", "code")
	if err == nil {
		t.Fatalf("the gate passed:\n%s", out)
	}
	for _, s := range []string{"needs: go node", "GATE_SHARDS must be a positive integer, not 'x'", "GATE_REST_PROCS must be a positive integer, not '0'", "the environment is not ready", "no step ran"} {
		if !strings.Contains(out, s) {
			t.Errorf("no %q in\n%s", s, out)
		}
	}
	if _, err := os.Stat(filepath.Join(w, "ran")); err == nil {
		t.Errorf("a step ran:\n%s", out)
	}
}
