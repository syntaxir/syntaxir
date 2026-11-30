package bytecode_test

import (
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleFreshFrames checks the marks that give an empty scope frames of its own: they survive
// writing and reading on a rule, an Operators Rule line and the scope table, and validation accepts
// them only on empty scopes, on a rule that is not plain, and in increasing order in the scope table.
// The compiled module marks none, so the mutants differ from it only in the marks.
func TestModuleFreshFrames(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = e l t !.\nrule l = l \"-\" \"a\" / \"a\"\nrule e = #operators {\n    operand \"a\"\n    operand d:[0-9]+ => $d\n    level { infix left \"+\" }\n}\nrule t = \"x\" / \"y\"\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	byName := map[string]int{}
	for i, r := range base.Rules {
		byName[base.Strings[r.Name]] = i
		if r.FreshFrame {
			t.Fatalf("the compiled module marks rule %s fresh", base.Strings[r.Name])
		}
	}
	if len(base.FreshScopes) > 0 || len(base.OperatorsRules) != 1 {
		t.Fatalf("got fresh scopes %v and %d Operators Rules, want none and one", base.FreshScopes, len(base.OperatorsRules))
	}
	// mutant returns a copy of the module whose tables edit may change.
	mutant := func(edit func(m *bytecode.Module)) *bytecode.Module {
		m := *base
		m.Rules = append([]bytecode.RuleInfo(nil), base.Rules...)
		m.Scopes = append([][]int(nil), base.Scopes...)
		o := base.OperatorsRules[0]
		o.Operands = append([]bytecode.LineInfo(nil), o.Operands...)
		m.OperatorsRules = []bytecode.OperatorsRuleInfo{o}
		edit(&m)
		return &m
	}
	rule := func(m *bytecode.Module, name string) *bytecode.RuleInfo {
		i, ok := byName[name]
		if !ok {
			t.Fatalf("no rule %s", name)
		}
		return &m.Rules[i]
	}
	empty := len(base.Scopes) // the index of a scope that the mutants add
	marked := mutant(func(m *bytecode.Module) {
		r := rule(m, "l")
		if r.Plain || len(r.Scope) > 0 {
			t.Fatal("l is plain or has captures")
		}
		r.FreshFrame = true
		if len(m.OperatorsRules[0].Operands[0].Scope) > 0 {
			t.Fatal("the first operand line has captures")
		}
		m.OperatorsRules[0].Operands[0].FreshFrame = true
		m.Scopes = append(m.Scopes, nil)
		m.FreshScopes = []int{empty}
	})
	if err := program.ValidateModule(marked); err != nil {
		t.Fatalf("marked module: %v", err)
	}
	data := writeModule(marked)
	r := &bytecode.Decoder{Data: data, Strs: marked.Strings}
	got := r.ReadModule()
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !reflect.DeepEqual(got.Rules, marked.Rules) || !reflect.DeepEqual(got.OperatorsRules, marked.OperatorsRules) || !reflect.DeepEqual(got.FreshScopes, marked.FreshScopes) {
		t.Fatalf("the marks read back as rules %+v, lines %+v, scopes %v", got.Rules, got.OperatorsRules[0].Operands, got.FreshScopes)
	}
	for _, tc := range []struct {
		name, want string
		edit       func(m *bytecode.Module)
	}{
		{"plain rule", "has a fresh frame but is plain", func(m *bytecode.Module) {
			r := rule(m, "t")
			if !r.Plain {
				t.Fatal("t is not plain")
			}
			r.FreshFrame = true
		}},
		{"rule with captures", "has a fresh frame but is plain or has captures", func(m *bytecode.Module) {
			r := rule(m, "l")
			r.Scope, r.FreshFrame = []int{r.Name}, true
		}},
		{"line with captures", "line with captures has a fresh frame", func(m *bytecode.Module) {
			l := &m.OperatorsRules[0].Operands[1]
			if len(l.Scope) == 0 {
				t.Fatal("the second operand line has no captures")
			}
			l.FreshFrame = true
		}},
		{"scope out of range", "is not in the scope table", func(m *bytecode.Module) { m.FreshScopes = []int{len(m.Scopes)} }},
		{"scope with slots", "has slots", func(m *bytecode.Module) {
			m.Scopes = append(m.Scopes, []int{0})
			m.FreshScopes = []int{len(m.Scopes) - 1}
		}},
		{"scopes out of order", "not in increasing order", func(m *bytecode.Module) {
			m.Scopes = append(m.Scopes, nil)
			m.FreshScopes = []int{len(m.Scopes) - 1, len(m.Scopes) - 1}
		}},
	} {
		err := program.ValidateModule(mutant(tc.edit))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}
