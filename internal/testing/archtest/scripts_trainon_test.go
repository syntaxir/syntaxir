package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTrainStackedOnATrain runs train.sh stack --on against a temporary repository. A train stacked on the tip of another
// is gated on its own commits and lands only after the other landed as it was: before that, after the other changed, and
// after main took another commit, land refuses, and main keeps its commit.
func TestTrainStackedOnATrain(t *testing.T) {
	r := newLandRepo(t)
	for _, l := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		r.lane(l, "feat/"+l, l+".txt")
	}
	step := func(ok bool, want string, args ...string) string {
		t.Helper()
		out, err := r.train("", args...)
		if (err == nil) != ok {
			t.Fatalf("train.sh %v: %v, want ok %v\n%s", args, err, ok, out)
		}
		if !strings.Contains(out, want) {
			t.Fatalf("train.sh %v does not say %q:\n%s", args, want, out)
		}
		return out
	}
	rev := func(dir, name string) string {
		t.Helper()
		return strings.TrimSpace(mustRun(t, dir, r.env, "git", "rev-parse", name))
	}
	wt := func(name string) string { return filepath.Join(r.state, "wt", "train-"+name) }
	gates := func(name string) string { return filepath.Join(r.state, "gates", "train-"+name) }
	main := func() string { t.Helper(); return rev(r.remote, "main") }
	refuse := func(want string, args ...string) {
		t.Helper()
		before := main()
		step(false, want, args...)
		if got := main(); got != before {
			t.Fatalf("train.sh %v was refused but moved main from %s to %s", args, before, got)
		}
	}

	// What cannot be stacked on.
	refuse("--on needs the name of a train", "stack", "t2", "--on")
	refuse("no train t1", "stack", "t2", "--on", "t1", "feat/b")
	refuse("--on is no rev", "stack", "t2", "feat/b", "--on", "t1")
	step(true, "", "stack", "t1", "feat/a")
	write(t, filepath.Join(wt("t1"), "left.txt"), "x\n", 0o644)
	refuse("train-t1 is not finished", "stack", "t2", "--on", "t1", "feat/b")
	if err := os.Remove(filepath.Join(wt("t1"), "left.txt")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, r.w, r.env, "git", "worktree", "add", "-q", "--detach", wt("t0"), "origin/main")
	write(t, gates("t0")+".base", main()+"\n", 0o644)
	refuse("train-t0 has no commit", "stack", "t2", "--on", "t0", "feat/b")
	// A cherry-pick that stopped with its conflict resolved to nothing leaves a clean tree.
	write(t, strings.TrimSpace(mustRun(t, wt("t1"), r.env, "git", "rev-parse", "--absolute-git-dir"))+"/CHERRY_PICK_HEAD", rev(r.w, "feat/a")+"\n", 0o644)
	refuse("train-t1 is not finished", "stack", "t2", "--on", "t1", "feat/b")
	mustRun(t, wt("t1"), r.env, "git", "cherry-pick", "--quit")
	if r.exists(wt("t2")) {
		t.Fatal("a refused stack left a worktree")
	}

	// The base is the tip of the other train, and both are gated before either lands.
	step(true, "the tip of train-t1, which must land first", "stack", "t2", "--on", "t1", "feat/b")
	tip1, tip2 := rev(wt("t1"), "HEAD"), rev(wt("t2"), "HEAD")
	if got := rev(wt("t2"), "HEAD~1"); got != tip1 {
		t.Fatalf("t2 is stacked on %s, want the tip %s of t1", got, tip1)
	}
	if b, _ := os.ReadFile(gates("t2") + ".base"); strings.TrimSpace(string(b)) != tip1 {
		t.Fatalf("the base of t2 is %q, want %s", b, tip1)
	}
	step(true, "", "gate", "t2")
	refuse("train-t1, on which train-t2 is stacked, has not landed: land it first", "land", "t2")
	step(true, "", "gate", "t1")
	refuse("land it first", "land", "t2")
	// A gate of the other train does not stand for its own.
	step(true, "", "stack", "t3", "--on", "t2", "feat/c")
	refuse("no completed gate for train-t3", "land", "t3")

	step(true, "", "land", "t1")
	if got := main(); got != tip1 {
		t.Fatalf("main is %s after t1 landed, want %s", got, tip1)
	}
	step(true, "LANDED train-t2", "land", "t2")
	if got := main(); got != tip2 {
		t.Fatalf("main is %s after t2 landed, want %s", got, tip2)
	}

	// The other train changes: its successor starts no gate and no Actions run, and does not land, whether the changed
	// train has landed or not.
	step(true, "", "gate", "t3")
	step(true, "", "stack", "t4", "--on", "t3", "feat/d")
	step(true, "", "gate", "t4")
	step(true, "", "stack", "t4b", "--on", "t4", "feat/e")
	step(true, "", "gate", "t4b")
	commit(t, wt("t3"), r.env, "fix.txt")
	for _, cmd := range []string{"gate", "actions", "land"} {
		refuse("train-t3 moved to ", cmd, "t4")
		// So does the train above it, two away from the change.
		refuse("so train-t4b cannot land", cmd, "t4b")
	}
	refuse("train-t3 moved to ", "stack", "t4c", "--on", "t4b", "feat/f")
	// The branch of t3's Actions run stays at the old tip, so the gate of the new one leaves the run to a marker here.
	step(true, "", "gate", "t3", "--no-actions")
	write(t, gates("t3")+".actions", "tip="+rev(wt("t3"), "HEAD")+" suite=full run=x\n", 0o644)
	step(true, "LANDED train-t3", "land", "t3")
	for _, cmd := range []string{"gate", "actions", "land"} {
		refuse("so train-t4 cannot land", cmd, "t4")
	}

	// Main takes a commit that is not the other train's: neither lands, and nothing more is stacked on them.
	step(true, "", "stack", "t5", "feat/d")
	step(true, "", "gate", "t5")
	step(true, "", "stack", "t6", "--on", "t5", "feat/e")
	step(true, "", "gate", "t6")
	step(true, "", "stack", "t7", "feat/f")
	step(true, "", "gate", "t7")
	step(true, "LANDED train-t7", "land", "t7")
	refuse("origin/main moved since the stack; restack", "land", "t5")
	refuse("of train-t5, so train-t6 cannot land", "land", "t6")
	refuse("of train-t5, so train-t5 cannot land", "stack", "t8", "--on", "t5", "feat/e")

	// Main took another commit after the train below landed, and its worktree is gone.
	step(true, "", "stack", "t11", "feat/d")
	step(true, "", "gate", "t11")
	step(true, "", "stack", "t12", "--on", "t11", "feat/e")
	step(true, "", "stack", "t13", "--on", "t11", "feat/e")
	step(true, "", "gate", "t13")
	step(true, "LANDED train-t11", "land", "t11")
	step(true, "LANDED train-t13", "land", "t13")
	mustRun(t, r.w, r.env, "git", "worktree", "remove", "--force", wt("t11"))
	refuse("origin/main moved past the base", "gate", "t12")

	// A train whose worktree is gone without a landing is not waited for.
	step(true, "", "stack", "t9", "feat/g")
	step(true, "", "stack", "t10", "--on", "t9", "feat/h")
	mustRun(t, r.w, r.env, "git", "worktree", "remove", "--force", wt("t9"))
	refuse("train-t9, on which train-t10 is stacked, has no worktree and has not landed", "gate", "t10")
}

// TestTrainLandNeedsTheParsersOfItsBase lands trains on a base whose landing needs a commit of alpha-parsers. An engine
// stack lands only with an Actions run that tested that commit or a descendant, through a train between them that names
// no parsers, and when the name of the train that needed it is used again. A stack of documents needs none.
func TestTrainLandNeedsTheParsersOfItsBase(t *testing.T) {
	r := newLandRepo(t)
	alpha := filepath.Join(filepath.Dir(r.w), "alpha")
	mustRun(t, filepath.Dir(r.w), r.env, "git", "init", "-q", "-b", "main", alpha)
	parsers := func(msg string) string {
		t.Helper()
		mustRun(t, alpha, r.env, "git", "commit", "-q", "--allow-empty", "-m", msg)
		return strings.TrimSpace(mustRun(t, alpha, r.env, "git", "rev-parse", "HEAD"))
	}
	older := parsers("Older")
	needed := parsers("Needed")
	later := parsers("Later")
	mustRun(t, alpha, r.env, "git", "checkout", "-q", "-b", "other", older)
	other := parsers("Other")
	r.env = append(r.env, "SXIR_ALPHA_REMOTE="+alpha)

	step := func(ok bool, want string, args ...string) {
		t.Helper()
		out, err := r.train("", args...)
		if (err == nil) != ok || !strings.Contains(out, want) {
			t.Fatalf("train.sh %v: %v, want ok %v and %q\n%s", args, err, ok, want, out)
		}
	}
	// train stacks and gates an engine stack, or one of documents, on the train below.
	train := func(name, below, file string) {
		t.Helper()
		lane := "lane-" + name + filepath.Base(file)
		r.lane(lane, "feat/"+lane, file)
		args := []string{"stack", name}
		if below != "" {
			args = append(args, "--on", below)
		}
		step(true, "", append(args, "feat/"+lane)...)
		step(true, "", "gate", name, "docs", "code")
	}
	wt := func(name string) string { return filepath.Join(r.state, "wt", "train-"+name) }
	// tested writes the marker of a succeeded Actions run on the tip of the train.
	tested := func(name, fields string) {
		t.Helper()
		tip := strings.TrimSpace(mustRun(t, wt(name), r.env, "git", "rev-parse", "HEAD"))
		write(t, filepath.Join(r.state, "gates", "train-"+name+".actions"), "tip="+tip+" suite=engine "+fields+"run=u\n", 0o644)
	}

	const engine = "internal/runtime/engine/"
	train("p1", "", engine+"a.go")
	train("p2", "p1", "docs/development.md")
	train("p3", "p2", engine+"c.go")
	train("p4", "p3", engine+"d.go")
	tested("p1", "parsers="+needed+" alpha="+needed+" ")
	step(true, "alpha-parsers' main must move to it next", "land", "p1")
	// The name p1 is used again before the others land.
	mustRun(t, r.w, r.env, "git", "worktree", "remove", "--force", wt("p1"))
	train("p1", "", engine+"e.go")
	tested("p1", "parsers="+other+" alpha="+other+" ")
	// Documents need no run, but one that names other parsers would lose the commit.
	tested("p2", "parsers="+other+" alpha="+other+" ")
	step(false, "tested "+other+", which does not have it", "land", "p2")
	// A run with the default parsers names none, and passes the commit on.
	tested("p2", "parsers="+older+" ")
	step(true, "LANDED train-p2", "land", "p2")

	tested("p3", "")
	step(false, "no Actions run of train-p3 says which it tested", "land", "p3")
	tested("p3", "parsers="+older+" ")
	step(false, "tested "+older+", which does not have it", "land", "p3")
	tested("p3", "parsers="+other+" alpha="+other+" ")
	step(false, "tested "+other+", which does not have it", "land", "p3")
	// The parsers that a local engine gate tested are not known.
	if err := os.Remove(filepath.Join(r.state, "gates", "train-p3.actions")); err != nil {
		t.Fatal(err)
	}
	step(true, "", "gate", "p3", "docs", "engine")
	step(false, "no Actions run of train-p3 says which it tested", "land", "p3")
	tested("p3", "parsers="+later+" ")
	if err := os.Rename(alpha, alpha+".gone"); err != nil {
		t.Fatal(err)
	}
	step(false, "cannot read "+needed+" and "+later, "land", "p3")
	if err := os.Rename(alpha+".gone", alpha); err != nil {
		t.Fatal(err)
	}
	step(true, "LANDED train-p3", "land", "p3")
	tested("p4", "parsers="+needed+" ")
	step(true, "LANDED train-p4", "land", "p4")
}
