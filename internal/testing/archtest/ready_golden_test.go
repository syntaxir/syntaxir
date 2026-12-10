package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReadyRefusesGoldenChangeWithoutFullGate checks that ready.sh refuses a branch that changes a golden path
// (hack/gate-paths.sh) until run-gate.sh has recorded a passing full gate on the exact tip, and accepts it then.
// The branch is a throwaway repository with a bare origin: the ready script, its libraries and the commit checker
// are copied from this tree, so the test runs the scripts as they are.
func TestReadyRefusesGoldenChangeWithoutFullGate(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	origin := filepath.Join(tmp, "origin.git")
	work := filepath.Join(tmp, "work")
	env := append(scriptEnv(t, state), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.invalid")

	mustRun(t, tmp, env, "git", "init", "-q", "--bare", "-b", "main", origin)
	mustRun(t, tmp, env, "git", "init", "-q", "-b", "main", work)
	for _, f := range []string{"hack/check-commits.sh", "hack/gate-paths.sh", "hack/memguard-lib.sh", ".agents/scripts/lib.sh", ".agents/scripts/ready.sh"} {
		body, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(f, ".sh") {
			mode = 0o755
		}
		write(t, filepath.Join(work, f), string(body), mode)
	}
	commit := func(msg string) {
		t.Helper()
		mustRun(t, work, env, "git", "add", "-A")
		mustRun(t, work, env, "git", "commit", "-q", "-m", msg, "-m", "The body that the commit checker requires.")
	}
	commit("Start the throwaway repository")
	mustRun(t, work, env, "git", "remote", "add", "origin", origin)
	mustRun(t, work, env, "git", "push", "-q", "origin", "main")
	mustRun(t, work, env, "git", "checkout", "-q", "-b", "fix/golden-check")
	write(t, filepath.Join(work, "testdata/grammars/golang/hello.txt"), "a golden input\n", 0o644)
	commit("Change a golden input")
	mustRun(t, work, env, "git", "push", "-q", "origin", "fix/golden-check")
	tip := strings.TrimSpace(mustRun(t, work, env, "git", "rev-parse", "HEAD"))
	record := filepath.Join(state, "gates", "fix_golden-check.ok")

	ready := func() (string, error) {
		return runIn(t, work, env, "bash", filepath.Join(work, ".agents/scripts/ready.sh"),
			"Refs #1", "test run: exit 0")
	}

	// No record: refused, and the message names the command that writes it.
	out, err := ready()
	if err == nil {
		t.Fatalf("ready.sh accepted a golden change without a full gate:\n%s", out)
	}
	if !strings.Contains(out, "run-gate.sh -w") || !strings.Contains(out, " full") {
		t.Fatalf("refusal does not name the gate command:\n%s", out)
	}

	// A record of a gate that did not cover full or a higher level is refused too.
	write(t, record, "tip="+tip+" levels=docs \n", 0o644)
	if out, err := ready(); err == nil {
		t.Fatalf("ready.sh accepted a docs-level record for a golden change:\n%s", out)
	}

	// A full record for another tip is refused.
	write(t, record, "tip=0000000000000000000000000000000000000000 levels=full \n", 0o644)
	if out, err := ready(); err == nil {
		t.Fatalf("ready.sh accepted a record for another tip:\n%s", out)
	}

	// A passing full gate on this tip is accepted, and the READY line is appended.
	write(t, record, "tip="+tip+" levels=full \n", 0o644)
	if out, err := ready(); err != nil {
		t.Fatalf("ready.sh refused a golden change with a full gate on its tip: %v\n%s", err, out)
	}
	if line, _ := os.ReadFile(filepath.Join(state, "landing-train.md")); !strings.Contains(string(line), "READY fix/golden-check") {
		t.Fatalf("no READY line was appended:\n%s", line)
	}
}
