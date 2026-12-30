package bytecode_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleMarkValidation checks that a module is rejected if a rule or an operand line, whose end names
// the tuple that it makes, leaves the tuple unmarked, if any other line marks its tuple, whose mark
// nothing would clear, and if the captures of a scope become the fields of a value that is not the tuple
// of the scope, which a memo entry or an earlier tree may hold.
func TestModuleMarkValidation(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = x:e y:\"!\"\nrule e = #operators {\n    operand a:[0-9] b:[a-z]\n    level { infix left o:\"+\" }\n}\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	main := -1
	for i, r := range base.Rules {
		if base.Strings[r.Name] == "main" && r.Value != nil && len(r.Scope) > 0 {
			main = i
		}
	}
	if main < 0 || len(base.OperatorsRules) != 1 || len(base.OperatorsRules[0].Operands[0].Scope) == 0 {
		t.Fatal("the module has no rule main or no operand line that shapes a value with captures")
	}
	for _, tc := range []struct {
		name, want string
		rule       func(s *bytecode.FlowShapeOf)
		lines      func(o *bytecode.OperatorsRuleInfo)
	}{
		{"unmarked tuple of a rule", "a tuple of its value is not marked", func(s *bytecode.FlowShapeOf) { s.Own = false }, nil},
		{"captures of a rule on a node", "the value of a scope with captures is not a tuple", func(s *bytecode.FlowShapeOf) { s.Tuple = false }, nil},
		{"unmarked tuple of an operand line", "own=false of its tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.Operands[0].Shape.Own = false }},
		{"captures of an operand line on a node", "the value of a scope with captures is not a tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.Operands[0].Shape.Tuple = false }},
		{"marked tuple of an operator line", "own=true of its tuple", nil, func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Line.Shape.Own = true }},
	} {
		m := *base
		if tc.rule != nil {
			m.Rules = append([]bytecode.RuleInfo(nil), base.Rules...)
			s := *m.Rules[main].Value
			tc.rule(&s)
			m.Rules[main].Value = &s
		}
		if tc.lines != nil {
			o := base.OperatorsRules[0]
			o.Operands = append([]bytecode.LineInfo(nil), o.Operands...)
			o.InfixPostfix = append([]bytecode.OperatorInfo(nil), o.InfixPostfix...)
			tc.lines(&o)
			m.OperatorsRules = []bytecode.OperatorsRuleInfo{o}
		}
		if err := program.ValidateModule(&m); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}
