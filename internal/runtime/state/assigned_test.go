package state

import (
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
)

// TestDocumentEqualStringBindKeepsEnvironment pins env.bind in a Document parse
// (spec/exec-ir/operations.md): a binding of the string that the variable holds keeps the environment
// and the stamp of the assignment that bound it, as an equal binding does in any other parse, and the
// binding of another string makes a new environment with a stamp of its own; with and without budget
// controls. The carry of an Operators Rule and the memo keys of a Document depend on that identity.
func TestDocumentEqualStringBindKeepsEnvironment(t *testing.T) {
	for _, controlled := range []bool{false, true} {
		p := &Parser{Memo: NewMemoTable(), MemoAll: true, Prog: &SharedProgram{}}
		if controlled {
			p.Control = NewBudgetControl(nil, runtime.Limits{Compute: 1 << 30})
		}
		p.SetVars([]any{"", 0})
		p.Bind(0, "x")
		env, bound := p.Env, p.Env.binding(0, p.envLevels)
		if _, ok := bound.(assigned); !ok {
			t.Fatalf("controlled %v: the assignment bound %#v, want a stamped string", controlled, bound)
		}
		p.Bind(0, "x")
		if p.Env != env || p.Env.binding(0, p.envLevels) != bound {
			t.Errorf("controlled %v: the equal binding made a new environment (%v) or binding %#v, want %#v",
				controlled, p.Env != env, p.Env.binding(0, p.envLevels), bound)
		}
		p.Bind(0, "y")
		if p.Env == env || p.Env.binding(0, p.envLevels) == bound {
			t.Errorf("controlled %v: another string kept the environment or the stamp", controlled)
		}
	}
}
