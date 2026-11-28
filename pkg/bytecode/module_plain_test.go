package bytecode_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModulePlainRuleValidation checks that a module that marks a rule plain is rejected when the rule
// needs what a plain call leaves out: a left-recursion leader, which grows its seed in the memo, a
// rule memoized in ordinary parses, and a rule with captures, which binds them in its frame. The
// compiled module marks plain rules and passes, so the mutants differ from it in the one field.
func TestModulePlainRuleValidation(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = e !.\nrule e = e \"+\" t / t\nrule t = d:[0-9]+ => $d\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	byName := map[string]int{}
	plain := 0
	for i, r := range base.Rules {
		byName[base.Strings[r.Name]] = i
		if r.Plain {
			plain++
		}
	}
	if plain == 0 {
		t.Fatal("the compiled module marks no rule plain")
	}
	with := func(name string, edit func(*bytecode.RuleInfo)) *bytecode.Module {
		m := *base
		m.Rules = append([]bytecode.RuleInfo(nil), base.Rules...)
		i, ok := byName[name]
		if !ok {
			t.Fatalf("no rule %s", name)
		}
		edit(&m.Rules[i])
		return &m
	}
	for _, tc := range []struct {
		name, rule string
		edit       func(*bytecode.RuleInfo)
	}{
		{"leader", "e", func(r *bytecode.RuleInfo) {
			if !r.Leader {
				t.Fatal("e is not a leader")
			}
			r.Plain = true
		}},
		{"memoized", "main", func(r *bytecode.RuleInfo) { r.Plain, r.Memo, r.Transient = true, true, false }},
		{"captures", "t", func(r *bytecode.RuleInfo) {
			if len(r.Scope) == 0 {
				t.Fatal("t has no captures")
			}
			r.Plain = true
		}},
	} {
		err := program.ValidateModule(with(tc.rule, tc.edit))
		if err == nil || !strings.Contains(err.Error(), "is plain but") {
			t.Errorf("%s: got %v, want the plain rule rejected", tc.name, err)
		}
	}
	// A memoized rule that is transient in ordinary parses may be plain.
	if err := program.ValidateModule(with("main", func(r *bytecode.RuleInfo) { r.Plain, r.Memo, r.Transient = true, true, true })); err != nil {
		t.Errorf("transient memoized rule: %v", err)
	}
}
