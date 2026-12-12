package bytecode_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleLevelCallsValidation checks the level calls of the rule table, which number the
// identities of the growths of a leader: the compiled module lists the binding level of the call
// level(e, b), and not that of level(e, lo), which names the loosest level and so is the call at
// level 0. A module is rejected when a call names a level that its callee does not list, when a rule
// without an Operators Rule lists levels, when the levels are not positive and ascending, and when
// the rules of a cycle differ in reaching #missing, since present sets carry no insertion state.
func TestModuleLevelCallsValidation(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, `rule main = e $$
rule e = #operators {
  operand ""
  level lo { postfix y }
  level b { postfix t; postfix "+" }
}
rule y = level(e, b) "?"
rule t = !x "!"
rule x = level(e, lo) "~" / level(e, b) "?"
`)
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	byName := map[string]int{}
	for i, r := range base.Rules {
		byName[base.Strings[r.Name]] = i
	}
	e := base.Rules[byName["e"]]
	if !e.Leader || len(e.LevelCalls) != 1 || e.LevelCalls[0] <= 0 {
		t.Fatalf("e: leader %v, level calls %v; want a leader with the one level of b", e.Leader, e.LevelCalls)
	}
	if y := base.Rules[byName["y"]]; y.Cycle != e.Cycle {
		t.Fatalf("y is in cycle %d, e in %d", y.Cycle, e.Cycle)
	}
	with := func(edits map[string]func(*bytecode.RuleInfo)) *bytecode.Module {
		m := *base
		m.Rules = slices.Clone(base.Rules)
		for name, edit := range edits {
			i, ok := byName[name]
			if !ok {
				t.Fatalf("no rule %s", name)
			}
			edit(&m.Rules[i])
		}
		return &m
	}
	b := e.LevelCalls[0]
	for _, tc := range []struct {
		name  string
		edits map[string]func(*bytecode.RuleInfo)
		want  string
	}{
		{"a call at an unlisted level", map[string]func(*bytecode.RuleInfo){"e": func(r *bytecode.RuleInfo) { r.LevelCalls = nil }}, "not among its level calls"},
		{"another level listed", map[string]func(*bytecode.RuleInfo){"e": func(r *bytecode.RuleInfo) { r.LevelCalls = []int{b + 1} }}, "not among its level calls"},
		{"levels of a rule without an Operators Rule", map[string]func(*bytecode.RuleInfo){"y": func(r *bytecode.RuleInfo) { r.LevelCalls = []int{b} }}, "invalid level calls"},
		{"level 0 listed", map[string]func(*bytecode.RuleInfo){"e": func(r *bytecode.RuleInfo) { r.LevelCalls = []int{0, b} }}, "invalid level calls"},
		{"levels not ascending", map[string]func(*bytecode.RuleInfo){"e": func(r *bytecode.RuleInfo) { r.LevelCalls = []int{b + 1, b} }}, "invalid level calls"},
		{"a level listed twice", map[string]func(*bytecode.RuleInfo){"e": func(r *bytecode.RuleInfo) { r.LevelCalls = []int{b, b} }}, "invalid level calls"},
		{"a member reaching #missing apart from its leader", map[string]func(*bytecode.RuleInfo){"y": func(r *bytecode.RuleInfo) { r.Missing = true }}, "in reaching #missing"},
	} {
		err := program.ValidateModule(with(tc.edits))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error containing %q", tc.name, err, tc.want)
		}
	}
	// A cycle whose rules all reach #missing is valid.
	all := map[string]func(*bytecode.RuleInfo){}
	for _, r := range base.Rules {
		if r.Cycle == e.Cycle {
			all[base.Strings[r.Name]] = func(r *bytecode.RuleInfo) { r.Missing = true }
		}
	}
	if err := program.ValidateModule(with(all)); err != nil {
		t.Errorf("a cycle whose rules all reach #missing: %v", err)
	}
}
