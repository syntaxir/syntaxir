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
	for _, l := range []string{"a", "b", "c", "d", "e", "f"} {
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
	step(true, "", "stack", "t1", "feat/a")
	write(t, filepath.Join(wt("t1"), "left.txt"), "x\n", 0o644)
	refuse("train-t1 is not finished", "stack", "t2", "--on", "t1", "feat/b")
	if err := os.Remove(filepath.Join(wt("t1"), "left.txt")); err != nil {
		t.Fatal(err)
	}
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

	// The other train lands with the alpha-parsers commit that its Actions run tested. The run of the second must have
	// tested it too.
	const alpha, older = "1111111111111111111111111111111111111111", "2222222222222222222222222222222222222222"
	write(t, gates("t1")+".actions", "tip="+tip1+" suite=engine alpha="+alpha+" run=u1\n", 0o644)
	step(true, "must move to it next", "land", "t1")
	if got := main(); got != tip1 {
		t.Fatalf("main is %s after t1 landed, want %s", got, tip1)
	}
	write(t, gates("t2")+".actions", "tip="+tip2+" suite=engine run=u2\n", 0o644)
	write(t, gates("t2")+".actions-run", tip2+" engine "+older+" 7 u2\n", 0o644)
	refuse("the landing below moved alpha-parsers to "+alpha, "land", "t2")
	write(t, gates("t2")+".actions-run", tip2+" engine "+alpha+" 7 u3\n", 0o644)
	refuse("the recorded Actions runs of train-t2 differ", "land", "t2")
	write(t, gates("t2")+".actions-run", tip2+" engine "+alpha+" 7 u2\n", 0o644)
	step(true, "LANDED train-t2", "land", "t2")
	if got := main(); got != tip2 {
		t.Fatalf("main is %s after t2 landed, want %s", got, tip2)
	}

	// The other train changes: its successor starts no gate and no Actions run, and does not land, whether the changed
	// train has landed or not.
	step(true, "", "gate", "t3")
	step(true, "", "stack", "t4", "--on", "t3", "feat/d")
	step(true, "", "gate", "t4")
	commit(t, wt("t3"), r.env, "fix.txt")
	for _, cmd := range []string{"gate", "actions", "land"} {
		refuse("train-t3 moved to ", cmd, "t4")
	}
	step(true, "", "gate", "t3")
	step(true, "LANDED train-t3", "land", "t3")
	for _, cmd := range []string{"gate", "actions", "land"} {
		refuse("origin/main moved past the base of train-t4", cmd, "t4")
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
	refuse("origin/main moved past the base of train-t6", "land", "t6")
	refuse("origin/main moved since train-t5 was stacked", "stack", "t8", "--on", "t5", "feat/e")

	// A train whose worktree is gone without a landing is not waited for.
	step(true, "", "stack", "t9", "feat/d")
	step(true, "", "stack", "t10", "--on", "t9", "feat/e")
	mustRun(t, r.w, r.env, "git", "worktree", "remove", "--force", wt("t9"))
	refuse("train-t9, on which train-t10 is stacked, has no worktree and has not landed", "gate", "t10")
}
