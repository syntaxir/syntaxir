package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTrainLandNeedsTheLongTierOfSeveral checks that train.sh land takes a train of two or more candidates that needs
// more than docs only with a succeeded Actions run of its exact tip, that train.sh gate starts that run, and that a
// train of one candidate or of documentation needs none.
func TestTrainLandNeedsTheLongTierOfSeveral(t *testing.T) {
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
	step := func(ok bool, want string, args ...string) string {
		t.Helper()
		out, err := r.train("", args...)
		if (err == nil) != ok || !strings.Contains(out, want) {
			t.Fatalf("train.sh %v: %v, want ok %v and %q\n%s", args, err, ok, want, out)
		}
		return out
	}
	main := func() string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, r.remote, r.env, "git", "rev-parse", "main"))
	}
	refuse := func(want, name string) {
		t.Helper()
		before := main()
		step(false, want, "land", name)
		if got := main(); got != before {
			t.Fatalf("land %s was refused but moved main from %s to %s", name, before, got)
		}
	}
	tip := func(name string) string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, filepath.Join(r.state, "wt", "train-"+name), r.env, "git", "rev-parse", "HEAD"))
	}
	gates := func(file string) string { return filepath.Join(r.state, "gates", file) }
	const needed = "needs a passed Actions run of its tip"

	// Two branches that need code: a gate at named levels starts no run.
	r.lane("a", "feat/a", "a.txt")
	r.lane("b", "feat/b", "b.txt")
	step(true, "picked", "stack", "s1", "feat/a", "feat/b")
	step(true, "gated", "gate", "s1", "code")
	refuse(needed, "s1")
	step(true, "train.sh actions s1 full", "gate", "s1", "--no-actions")
	refuse(needed, "s1")
	// A run that failed, and a run of another tip.
	r.env = append(base, "GH_CONCLUSION=failure")
	step(false, "did not succeed", "actions", "s1", "full")
	refuse(needed, "s1")
	r.env = base
	write(t, gates("train-s1.actions"), "tip=0123456789abcdef0123456789abcdef01234567 suite=full parsers=- run=x\n", 0o644)
	refuse(needed, "s1")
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

	// One branch needs no run, whether given as a commit or as a range of its commits.
	lc := r.lane("c", "feat/c", "c.txt")
	commit(t, lc, r.env, "c2.txt")
	mustRun(t, lc, r.env, "bash", filepath.Join(lc, ".agents", "scripts", "push-branch.sh"))
	write(t, ghlog, "", 0o644)
	step(true, "picked", "stack", "s2", "origin/main..feat/c")
	step(true, "gated", "gate", "s2")
	if b, _ := os.ReadFile(ghlog); len(b) != 0 {
		t.Errorf("the gate of one candidate reached gh:\n%s", b)
	}
	step(true, "LANDED train-s2", "land", "s2")

	// A range over two branches stacked on each other holds two candidates, as does a train that records no count.
	ld := r.lane("d", "feat/d", "d.txt")
	mustRun(t, ld, r.env, "git", "checkout", "-q", "-b", "feat/e")
	commit(t, ld, r.env, "e.txt")
	mustRun(t, ld, r.env, "bash", filepath.Join(ld, ".agents", "scripts", "push-branch.sh"))
	step(true, "picked", "stack", "s3", "origin/main..feat/e")
	step(true, "gated", "gate", "s3", "code")
	refuse(needed, "s3")
	step(true, "picked", "stack", "s4", "feat/d")
	step(true, "gated", "gate", "s4", "code")
	if err := os.Remove(gates("train-s4.candidates")); err != nil {
		t.Fatal(err)
	}
	refuse(needed, "s4")

	// Two branches of documentation need no run.
	r.lane("f", "feat/f", "docs/development.md")
	r.lane("g", "feat/g", "README.md")
	write(t, ghlog, "", 0o644)
	step(true, "picked", "stack", "s5", "feat/f", "feat/g")
	step(true, "gated", "gate", "s5")
	step(true, "LANDED train-s5", "land", "s5")
	if b, _ := os.ReadFile(ghlog); len(b) != 0 {
		t.Errorf("a train of documentation reached gh:\n%s", b)
	}
}
