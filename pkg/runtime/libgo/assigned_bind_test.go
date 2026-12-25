package libgo

import "testing"

// TestDocumentEqualStringBindKeepsEnvironment pins env.bind in a Document parse
// (spec/exec-ir/operations.md): a binding of the string that the variable holds keeps the environment
// and the stamp of the assignment that bound it, as an equal binding does in any other parse, and the
// binding of another string makes a new environment with a stamp of its own. The carry of an Operators
// Rule and the memo keys of a Document depend on that identity.
func TestDocumentEqualStringBindKeepsEnvironment(t *testing.T) {
	if witnessFeatures {
		t.Skip("the witness build checks the features of a grammar, which this parser has none of")
	}
	// A parse has a grammar; binding reads its interned variables, none here.
	p := &Parser{Document: &documentState{}, g: &grammar{}}
	p.Env = newEnv([]any{"", 0}, 0)
	p.bind(0, "x")
	env, bound := p.Env, p.Env.binding(0, p.envDepth)
	if _, ok := bound.(assigned); !ok {
		t.Fatalf("the assignment bound %#v, want a stamped string", bound)
	}
	p.bind(0, "x")
	if p.Env != env || p.Env.binding(0, p.envDepth) != bound {
		t.Errorf("the equal binding made a new environment (%v) or binding %#v, want %#v", p.Env != env, p.Env.binding(0, p.envDepth), bound)
	}
	p.bind(0, "y")
	if p.Env == env || p.Env.binding(0, p.envDepth) == bound {
		t.Error("another string kept the environment or the stamp")
	}
}
