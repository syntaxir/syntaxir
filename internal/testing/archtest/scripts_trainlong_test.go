package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTrainLandNeedsTheLongTier checks that train.sh land takes a train that needs more than docs only with a
// succeeded Actions run of its exact tip, however many branches it holds, that train.sh gate starts that run, and that a
// train of documentation needs none.
func TestTrainLandNeedsTheLongTier(t *testing.T) {
	r := newLandRepo(t)
	ghlog := filepath.Join(t.TempDir(), "gh.log")
	gh := filepath.Join(t.TempDir(), "gh")
	write(t, gh, `#!/bin/sh
echo "$*" >> '`+ghlog+`'
case "$1 $2" in
"run list") echo '7 https://example.invalid/runs/7' ;;
"run view") echo "completed ${GH_CONCLUSION:-success}" ;;
esac
`, 0o755)
	base := append(r.env, "SXIR_GH="+gh)
	r.env = base
	step := func(ok bool, want string, args ...string) {
		t.Helper()
		out, err := r.train("", args...)
		if (err == nil) != ok || !strings.Contains(out, want) {
			t.Fatalf("train.sh %v: %v, want ok %v and %q\n%s", args, err, ok, want, out)
		}
	}
	main := func() string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, r.remote, r.env, "git", "rev-parse", "main"))
	}
	const needed = "needs a passed Actions run of its tip"
	refuse := func(name string) {
		t.Helper()
		before := main()
		step(false, needed, "land", name)
		if got := main(); got != before {
			t.Fatalf("land %s was refused but moved main from %s to %s", name, before, got)
		}
	}
	tip := func(name string) string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, filepath.Join(r.state, "wt", "train-"+name), r.env, "git", "rev-parse", "HEAD"))
	}
	gates := func(file string) string { return filepath.Join(r.state, "gates", file) }

	// One branch that needs code: a gate at named levels starts no run.
	r.lane("a", "feat/a", "a.txt")
	step(true, "picked", "stack", "s1", "feat/a")
	step(true, "gated", "gate", "s1", "code")
	refuse("s1")
	step(true, "train.sh actions s1 full", "gate", "s1", "--no-actions")
	refuse("s1")
	// A run that failed, and a run of another tip.
	r.env = append(base, "GH_CONCLUSION=failure")
	step(false, "did not succeed", "actions", "s1", "full")
	refuse("s1")
	r.env = base
	write(t, gates("train-s1.actions"), "tip=0123456789abcdef0123456789abcdef01234567 suite=full parsers=- run=x\n", 0o644)
	refuse("s1")
	// The default gate starts the run of the long suite and records it.
	write(t, ghlog, "", 0o644)
	// Forget the run of the step above, which the gate would otherwise take.
	if err := os.Remove(gates("train-s1.actions-run")); err != nil {
		t.Fatal(err)
	}
	step(true, "ACTIONS train-s1 "+tip("s1")+" suite=full success", "gate", "s1")
	if b, _ := os.ReadFile(ghlog); !strings.Contains(string(b), "workflow run ci.yml --ref train/s1 -f suite=long\n") {
		t.Errorf("gh was not asked to run the long suite on train/s1:\n%s", b)
	}
	step(true, "LANDED train-s1", "land", "s1")

	// Two branches, the same: their gate on the machine is not the run.
	r.lane("b", "feat/b", "b.txt")
	r.lane("c", "feat/c", "c.txt")
	step(true, "picked", "stack", "s2", "feat/b", "feat/c")
	step(true, "gated", "gate", "s2", "code")
	refuse("s2")

	// Documentation needs no run.
	r.lane("f", "feat/f", "docs/development.md")
	r.lane("g", "feat/g", "README.md")
	write(t, ghlog, "", 0o644)
	step(true, "picked", "stack", "s3", "feat/f", "feat/g")
	step(true, "gated", "gate", "s3")
	step(true, "LANDED train-s3", "land", "s3")
	if b, _ := os.ReadFile(ghlog); len(b) != 0 {
		t.Errorf("a train of documentation reached gh:\n%s", b)
	}
}
