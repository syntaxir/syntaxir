package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTrainLandDeletesTheLandedBranches runs push-branch.sh, train.sh and land-cleanup.sh against a
// temporary repository, its bare remote and a temporary state directory. A lane whose branch landed
// loses its branches on origin and locally and its worktree; a branch with commits that main lacks is
// bundled and listed, never deleted; a worktree with an untracked file stays with its branch; a lane
// outside the train is not touched.
func TestTrainLandDeletesTheLandedBranches(t *testing.T) {
	needTools(t)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	state := filepath.Join(tmp, "state")
	env := scriptEnv(t, state)
	remote := filepath.Join(tmp, "o.git")
	mustRun(t, tmp, env, "git", "init", "-q", "--bare", "-b", "main", remote)
	w := filepath.Join(tmp, "w")
	mustRun(t, tmp, env, "git", "clone", "-q", remote, w)
	for _, name := range []string{"lib.sh", "benchlock.sh", "testslot.sh", "run-gate.sh", "train.sh", "land-cleanup.sh", "push-branch.sh"} {
		b, err := os.ReadFile(filepath.Join(root, ".agents", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(w, ".agents", "scripts", name), string(b), 0o755)
	}
	b, err := os.ReadFile(filepath.Join(root, "hack", "check-commits.sh"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(w, "hack", "check-commits.sh"), string(b), 0o755)
	write(t, filepath.Join(w, "hack", "gate.sh"), stubGate, 0o755)
	copyMemguardLib(t, w)
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed", "-m", "Initial.")
	mustRun(t, w, env, "git", "push", "-q", "origin", "main")

	// lane creates the worktree state/wt/<lane> on branch, commits file there and pushes it.
	lane := func(name, branch, file string) string {
		t.Helper()
		wt := filepath.Join(state, "wt", name)
		mustRun(t, w, env, "git", "worktree", "add", "-q", wt, "-b", branch, "origin/main")
		commit(t, wt, env, file)
		mustRun(t, wt, env, "bash", filepath.Join(wt, ".agents", "scripts", "push-branch.sh"))
		return wt
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	remoteHas := func(branch string) bool {
		out := mustRun(t, w, env, "git", "ls-remote", "--heads", remote, "refs/heads/"+branch)
		return strings.TrimSpace(out) != ""
	}
	localHas := func(branch string) bool {
		_, err := runIn(t, w, env, "git", "rev-parse", "-q", "--verify", "refs/heads/"+branch)
		return err == nil
	}

	la := lane("a", "feat/a", "docs/a.md")
	// Lane b pushed an older attempt that never landed, then the branch that lands.
	lb := lane("b", "feat/b-old", "docs/old.md")
	mustRun(t, lb, env, "git", "checkout", "-q", "-b", "feat/b", "origin/main")
	commit(t, lb, env, "docs/b.md")
	mustRun(t, lb, env, "bash", filepath.Join(lb, ".agents", "scripts", "push-branch.sh"))
	lc := lane("c", "feat/c", "docs/c.md")
	write(t, filepath.Join(lc, "notes.txt"), "untracked", 0o644)
	lane("d", "feat/d", "docs/d.md")

	if got := mustRun(t, w, env, "cat", filepath.Join(state, "pushed", "b")); !strings.Contains(got, "feat/b-old ") || !strings.Contains(got, "feat/b ") {
		t.Fatalf("push-branch.sh did not record the branches of lane b:\n%s", got)
	}

	train := filepath.Join(w, ".agents", "scripts", "train.sh")
	step := func(args ...string) string {
		t.Helper()
		return mustRun(t, w, env, "bash", append([]string{train}, args...)...)
	}
	step("stack", "t1", "feat/a", "feat/b", "feat/c")
	step("gate", "t1")
	out := step("land", "t1")

	// Lane a: everything is gone.
	if remoteHas("feat/a") || localHas("feat/a") || exists(la) || exists(filepath.Join(state, "pushed", "a")) {
		t.Errorf("lane a was not cleaned up (remote %v, local %v, worktree %v)\n%s", remoteHas("feat/a"), localHas("feat/a"), exists(la), out)
	}
	// Lane b: the landed branch is gone with its clean worktree; the older attempt stays on both
	// sides, bundled and listed.
	if remoteHas("feat/b") || localHas("feat/b") {
		t.Errorf("feat/b survived its landing\n%s", out)
	}
	if !remoteHas("feat/b-old") || !localHas("feat/b-old") || exists(lb) {
		t.Errorf("feat/b-old was deleted, or the worktree of the landed feat/b stays\n%s", out)
	}
	bundles, _ := filepath.Glob(filepath.Join(state, "archive", "branches-*", "*feat_b-old.bundle"))
	if len(bundles) != 2 {
		t.Errorf("want the remote and the local bundle of feat/b-old, got %v\n%s", bundles, out)
	}
	for _, f := range bundles {
		mustRun(t, w, env, "git", "bundle", "verify", f)
	}
	if got := mustRun(t, w, env, "cat", filepath.Join(state, "landing-cleanup-pending.md")); !strings.Contains(got, "branch=feat/b-old") {
		t.Errorf("the pending list does not name feat/b-old:\n%s", got)
	}
	if got := mustRun(t, w, env, "cat", filepath.Join(state, "pushed", "b")); strings.Contains(got, "feat/b ") || !strings.Contains(got, "feat/b-old ") {
		t.Errorf("the record of lane b keeps the wrong branches:\n%s", got)
	}
	// Lane c: a worktree with an untracked file is not removed, and its branch stays checked out.
	if !exists(lc) || !localHas("feat/c") || !remoteHas("feat/c") {
		t.Errorf("lane c lost its branch or its dirty worktree\n%s", out)
	}
	// Lane d is not in the train.
	if !remoteHas("feat/d") || !localHas("feat/d") || !exists(filepath.Join(state, "wt", "d")) {
		t.Errorf("lane d, which is not in the train, was touched\n%s", out)
	}
	// main holds the landed commits.
	if got := mustRun(t, w, env, "git", "--git-dir", remote, "log", "--format=%s", "main"); strings.Count(got, "Add docs/") != 3 {
		t.Errorf("main does not hold the three landed commits:\n%s", got)
	}
}

// commit adds file with its name as content in dir and commits it with an acceptable message.
func commit(t *testing.T, dir string, env []string, file string) {
	t.Helper()
	write(t, filepath.Join(dir, file), file, 0o644)
	mustRun(t, dir, env, "git", "add", file)
	mustRun(t, dir, env, "git", "commit", "-q", "-m", "Add "+file, "-m", "The test needs it.")
}
