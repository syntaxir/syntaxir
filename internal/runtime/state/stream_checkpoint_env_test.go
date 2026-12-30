package state

import "testing"

// TestResumeStreamSharesInitialKey checks the memo key of a call that reads a variable after the recovery
// pass resumed at a commit point (ResumeStream), where the pass runs another program than the strict
// pass and has an initial environment of its own: it is the key that all calls in the initial
// environment share when no variable was rebound there (memoEnv), not one with the same values, which
// the mutant that keeps the strict program's environment makes; otherwise it holds the rebound value.
func TestResumeStreamSharesInitialKey(t *testing.T) {
	for _, c := range []struct {
		name    string
		rebound bool
		mut     int
		shared  bool
	}{
		{"initial", false, 0, true},
		{"rebound", true, 0, false},
		{"mutant", false, PassForeignInitEnv, false},
	} {
		pass := func() *Parser {
			p := &Parser{Memo: NewMemoTable()}
			p.SetTuning(Tuning{PassMut: c.mut})
			p.SetVars([]any{"init"})
			p.initEnv = p.Env
			return p
		}
		strict, want := pass(), "init"
		strict.KeepCheckpoints()
		if c.rebound {
			want = "bound"
			strict.SetVars([]any{want})
		}
		strict.Pos = 3
		strict.Checkpoint(1, false, nil, false)
		p := pass()
		p.BeginResume(strict.TakeCheckpoint(nil))
		p.ResumeStream(-1)
		r := &Rule{}
		r.Vars, r.VarSlots, r.InitVals = []string{"v"}, []int{0}, []any{"init"}
		key := p.memoEnv(r)
		if len(key) != 1 || key[0] != want {
			t.Errorf("%s: key %v, want the value %q", c.name, key, want)
			continue
		}
		if shared := &key[0] == &r.InitVals[0]; shared != c.shared {
			t.Errorf("%s: the key is the shared one: %v, want %v", c.name, shared, c.shared)
		}
	}
}
