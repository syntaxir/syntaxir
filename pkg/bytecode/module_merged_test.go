package bytecode_test

import (
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleMergedRules checks the marks of the value-free twins of merged rules: the compiler sets them,
// they survive writing and reading, and validation accepts them only on a twin whose rule is in the table.
func TestModuleMergedRules(t *testing.T) {
	t.Parallel()
	base := enginetest.CompileBare(t, codegentest.MergedRecordsGrammar).Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	merged := map[string]int{}
	for i, r := range base.Rules {
		if r.Merged {
			merged[base.Strings[r.Name]] = i
			if !r.ValueFreeTwin {
				t.Errorf("rule %s is marked and is no twin", base.Strings[r.Name])
			}
		}
	}
	if len(merged) != 3 {
		t.Fatalf("the module marks %v, want the twins of r, e and c", merged)
	}
	r := &bytecode.Decoder{Data: writeModule(base), Strs: base.Strings}
	got := r.ReadModule()
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !reflect.DeepEqual(got.Rules, base.Rules) {
		t.Fatalf("the rules read back as %+v, want %+v", got.Rules, base.Rules)
	}
	for _, tc := range []struct {
		name string
		edit func(m *bytecode.Module)
	}{
		{"a rule that is no twin", func(m *bytecode.Module) { m.Rules[0].Merged = true }},
		{"a twin without its rule", func(m *bytecode.Module) {
			m.Strings = append(append([]string(nil), m.Strings...), "without a rule")
			m.Rules[merged["r"]].Name = len(m.Strings) - 1
		}},
	} {
		m := *base
		m.Rules = append([]bytecode.RuleInfo(nil), base.Rules...)
		tc.edit(&m)
		if err := program.ValidateModule(&m); err == nil || !strings.Contains(err.Error(), "is merged but is not the value-free twin of a rule") {
			t.Errorf("%s: got %v, want an error on the mark", tc.name, err)
		}
	}
}
