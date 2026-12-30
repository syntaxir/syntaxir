package archtest

import (
	"os"
	"os/exec"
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
	r := newLandRepo(t)
	w, state, remote, env := r.w, r.state, r.remote, r.env
	lane, exists, remoteHas, localHas := r.lane, r.exists, r.remoteHas, r.localHas

	la := lane("a", "feat/a", "a.txt")
	// Lane b pushed an older attempt that never landed, then the branch that lands.
	lb := lane("b", "feat/b-old", "old.txt")
	mustRun(t, lb, env, "git", "checkout", "-q", "-b", "feat/b", "origin/main")
	commit(t, lb, env, "b.txt")
	mustRun(t, lb, env, "bash", filepath.Join(lb, ".agents", "scripts", "push-branch.sh"))
	lc := lane("c", "feat/c", "c.txt")
	write(t, filepath.Join(lc, "notes.txt"), "untracked", 0o644)
	lane("d", "feat/d", "d.txt")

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
	if got := mustRun(t, w, env, "git", "--git-dir", remote, "log", "--format=%s", "main"); strings.Count(got, "Add ") != 3 {
		t.Errorf("main does not hold the three landed commits:\n%s", got)
	}
}

// goSource is the content of a Go file of a scratch repository: an empty package p with note in a comment, which
// makes one content differ from another. A gate that runs on the tree fails on a file that gofmt cannot parse.
func goSource(note string) string { return "package p\n\n// " + note + "\n" }

// commit adds file in dir and commits it with an acceptable message. Its content is its name, in a Go source for a Go file.
func commit(t *testing.T, dir string, env []string, file string) {
	t.Helper()
	content := file
	if filepath.Ext(file) == ".go" {
		content = goSource(file)
	}
	write(t, filepath.Join(dir, file), content, 0o644)
	mustRun(t, dir, env, "git", "add", file)
	mustRun(t, dir, env, "git", "commit", "-q", "-m", "Add "+file, "-m", "The test needs it.")
}

// landRepo is a temporary repository with its bare remote, the queue scripts and a state directory,
// for the tests of train.sh land and land-cleanup.sh.
type landRepo struct {
	t                *testing.T
	w, state, remote string
	env              []string
}

func newLandRepo(t *testing.T) *landRepo {
	t.Helper()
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
	copyHackFile(t, w, "gate-levels.sh")
	copyHackFile(t, w, "gate-paths.sh")
	write(t, filepath.Join(tmp, "affected.sh"), affectedByPath, 0o755)
	env = append(env, "GATE_AFFECTED_CMD="+filepath.Join(tmp, "affected.sh"))
	// The gate of a train of several candidates starts an Actions run: this gh reports one that succeeds, so that no
	// test reaches GitHub.
	gh := filepath.Join(tmp, "gh")
	write(t, gh, "#!/bin/sh\ncase \"$1 $2\" in \"run list\") echo '7 https://example.invalid/runs/7' ;; \"run view\") echo 'completed success' ;; esac\n", 0o755)
	env = append(env, "SXIR_GH="+gh, "TRAIN_ACTIONS_POLL=0", "SXIR_ALPHA_REMOTE="+remote)
	copyMemguardLib(t, w)
	mustRun(t, w, env, "git", "checkout", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed", "-m", "Initial.")
	mustRun(t, w, env, "git", "push", "-q", "origin", "main")

	return &landRepo{t: t, w: w, state: state, remote: remote, env: env}
}

// lane creates the worktree state/wt/<lane> on branch, commits file there and pushes it.
func (r *landRepo) lane(name, branch, file string) string {
	r.t.Helper()
	wt := filepath.Join(r.state, "wt", name)
	mustRun(r.t, r.w, r.env, "git", "worktree", "add", "-q", wt, "-b", branch, "origin/main")
	commit(r.t, wt, r.env, file)
	mustRun(r.t, wt, r.env, "bash", filepath.Join(wt, ".agents", "scripts", "push-branch.sh"))
	return wt
}

func (r *landRepo) exists(path string) bool { _, err := os.Stat(path); return err == nil }

func (r *landRepo) remoteHas(branch string) bool {
	out := mustRun(r.t, r.w, r.env, "git", "ls-remote", "--heads", r.remote, "refs/heads/"+branch)
	return strings.TrimSpace(out) != ""
}

func (r *landRepo) localHas(branch string) bool {
	_, err := runIn(r.t, r.w, r.env, "git", "rev-parse", "-q", "--verify", "refs/heads/"+branch)
	return err == nil
}

// train runs train.sh with args in dir (the main checkout when dir is empty) and returns its output and error.
func (r *landRepo) train(dir string, args ...string) (string, error) {
	r.t.Helper()
	if dir == "" {
		dir = r.w
	}
	return runIn(r.t, dir, r.env, "bash", append([]string{filepath.Join(r.w, ".agents", "scripts", "train.sh")}, args...)...)
}

func (r *landRepo) stackAndGate(name string, branches ...string) {
	r.t.Helper()
	for _, step := range [][]string{append([]string{"stack", name}, branches...), {"gate", name}} {
		if out, err := r.train("", step...); err != nil {
			r.t.Fatalf("train.sh %v: %v\n%s", step, err, out)
		}
	}
}

// TestLandCleanupKeepsWhatItCannotVerify lands one train whose lanes each break an assumption of the
// cleanup, and checks that it deletes only what it verified: a remote that has a commit main lacks
// beside an integrated local branch, and the reverse; an integrated branch of a lane outside the
// train; a branch that another worktree has checked out; the worktree that the run is started in;
// a worktree whose HEAD no ref keeps.
func TestLandCleanupKeepsWhatItCannotVerify(t *testing.T) {
	r := newLandRepo(t)
	w, state, env := r.w, r.state, r.env
	gitIn := func(dir string, args ...string) { t.Helper(); mustRun(t, dir, env, "git", args...) }

	// e: origin has a commit on top of the landed tip, the local branch has not.
	le := r.lane("e", "feat/e", "e.txt")
	commit(t, le, env, "e2.txt")
	gitIn(le, "push", "-q", "origin", "HEAD:refs/heads/feat/e")
	gitIn(le, "reset", "-q", "--hard", "HEAD~1")
	// f: the local branch gets a commit on top of the landed tip after the stack; origin has not.
	lf := r.lane("f", "feat/f", "f.txt")
	// g: an integrated branch (no commit of its own) in a lane outside the train.
	lg := filepath.Join(state, "wt", "g")
	gitIn(w, "worktree", "add", "-q", lg, "-b", "fix/g", "origin/main")
	mustRun(t, lg, env, "bash", filepath.Join(lg, ".agents", "scripts", "push-branch.sh"))
	// h: the run is started in this worktree.
	lh := r.lane("h", "feat/h", "h.txt")
	// i: another worktree has the landed branch checked out; the lane's own worktree is detached.
	li := r.lane("i", "feat/i", "i.txt")
	gitIn(li, "checkout", "-q", "--detach")
	review := filepath.Join(state, "wt", "review-i")
	gitIn(w, "worktree", "add", "-q", review, "feat/i")
	// j: the lane's worktree is detached on a commit that no ref keeps.
	lj := r.lane("j", "feat/j", "j.txt")
	gitIn(lj, "checkout", "-q", "--detach")
	commit(t, lj, env, "j2.txt")

	r.stackAndGate("t1", "feat/e", "feat/f", "feat/h", "feat/i", "feat/j")
	commit(t, lf, env, "f2.txt")
	out, err := r.train(lh, "land", "t1")
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}

	for _, c := range []struct {
		what   string
		branch string
		remote bool
		local  bool
	}{
		{"origin has a commit main lacks", "feat/e", true, true},
		{"the local branch has a commit main lacks", "feat/f", true, true},
		{"the lane is outside the train", "fix/g", true, true},
		{"the branch is checked out in the worktree the run started in", "feat/h", true, true},
		{"another worktree has the branch checked out", "feat/i", true, true},
		{"the branch itself is integrated and nothing holds it", "feat/j", false, false},
	} {
		if r.remoteHas(c.branch) != c.remote || r.localHas(c.branch) != c.local {
			t.Errorf("%s: %s has remote %v and local %v, want %v and %v\n%s", c.what, c.branch, r.remoteHas(c.branch), r.localHas(c.branch), c.remote, c.local, out)
		}
	}
	for _, c := range []struct{ what, path string }{
		{"the worktree of lane e (its branch stays)", le},
		{"the worktree of lane f (its branch stays)", lf},
		{"the worktree of the lane outside the train", lg},
		{"the worktree the run started in", lh},
		{"the other worktree on feat/i", review},
		{"the worktree of lane i (its branch stays)", li},
		{"the worktree whose HEAD no ref keeps", lj},
	} {
		if !r.exists(c.path) {
			t.Errorf("%s was removed\n%s", c.what, out)
		}
	}
	pending := mustRun(t, w, env, "cat", filepath.Join(state, "landing-cleanup-pending.md"))
	if !strings.Contains(pending, "UNREFERENCED-HEAD") {
		t.Errorf("the pending list does not name the worktree of lane j:\n%s", pending)
	}
	for _, b := range []string{"feat/e", "feat/f"} {
		if !strings.Contains(pending, "branch="+b+" ") {
			t.Errorf("the pending list does not name %s:\n%s", b, pending)
		}
	}
}

// A remote that rejects the delete keeps the branch and the lane's record, the run says so on stderr
// and ends non-zero, and train.sh land, whose push of main already happened, ends non-zero too.
func TestLandCleanupReportsAFailedRemoteDelete(t *testing.T) {
	r := newLandRepo(t)
	w, state, env := r.w, r.state, r.env
	r.lane("k", "feat/k", "k.txt")
	write(t, filepath.Join(r.remote, "hooks", "update"), `#!/bin/sh
[ "$1" = refs/heads/feat/k ] && [ "$3" = 0000000000000000000000000000000000000000 ] && { echo "no delete of feat/k" >&2; exit 1; }
exit 0
`, 0o755)
	r.stackAndGate("t1", "feat/k")
	out, err := r.train("", "land", "t1")
	if err == nil {
		t.Fatalf("land ended 0 although the remote refused the delete:\n%s", out)
	}
	if !strings.Contains(out, "FAILED to delete origin/feat/k") || !strings.Contains(out, "main is landed, but the branch cleanup failed") {
		t.Errorf("the failure is not reported:\n%s", out)
	}
	if !r.remoteHas("feat/k") || !r.localHas("feat/k") {
		t.Errorf("feat/k was deleted although the remote delete failed\n%s", out)
	}
	if got := mustRun(t, w, env, "cat", filepath.Join(state, "pushed", "k")); !strings.Contains(got, "feat/k ") {
		t.Errorf("the record of lane k was dropped:\n%s", got)
	}
	if got := mustRun(t, w, env, "git", "--git-dir", r.remote, "log", "--format=%s", "main"); !strings.Contains(got, "Add k.txt") {
		t.Errorf("main does not hold the landed commit:\n%s", got)
	}
}

// A git that fails where the cleanup asks it to decide something never lets a branch go: a failing
// `git cherry` leaves the branch unverified (bundled and listed), and a failing `git worktree list`,
// which could hide a worktree that has the branch checked out, keeps the branch and fails the run.
// The failure is injected by a git in front of the real one on PATH.
func TestLandCleanupFailsClosedWhenGitFails(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct {
		fail    string // what the injected git refuses
		wantErr bool   // land ends non-zero
		want    string
	}{
		{"cherry", false, "UNVERIFIED feat/m"},
		{"worktree list", true, "FAILED to list the worktrees"},
	} {
		t.Run(c.fail, func(t *testing.T) {
			r := newLandRepo(t)
			lm := r.lane("m", "feat/m", "m.txt")
			shim := t.TempDir()
			write(t, filepath.Join(shim, "git"), `#!/bin/sh
case "$1" in
cherry) [ "$SHIM_FAIL" = cherry ] && { echo "fatal: injected" >&2; exit 128; } ;;
worktree) [ "$SHIM_FAIL" = "worktree list" ] && [ "$2" = list ] && { echo "fatal: injected" >&2; exit 128; } ;;
esac
exec `+realGit+` "$@"
`, 0o755)
			r.stackAndGate("t1", "feat/m")
			r.env = append(r.env, "PATH="+shim+string(os.PathListSeparator)+os.Getenv("PATH"), "SHIM_FAIL="+c.fail)
			out, err := r.train("", "land", "t1")
			if (err != nil) != c.wantErr {
				t.Fatalf("land: error %v, want error %v\n%s", err, c.wantErr, out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("the output does not say %q:\n%s", c.want, out)
			}
			if !r.remoteHas("feat/m") || !r.localHas("feat/m") || !r.exists(lm) {
				t.Errorf("a branch or worktree of lane m was deleted although git failed\n%s", out)
			}
		})
	}
}
