package bytecode_test

import (
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleSpanLines checks the marks of a span-valued Operators Rule line and of its unused operator:
// they survive writing and reading, and validation accepts the first only on an operator line without
// captures, and the second only on a span-valued line with an action. The mutants differ from the
// module only in the marks and the action.
func TestModuleSpanLines(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = e !.\nrule e = #operators {\n    operand [0-9]+\n    level { infix left \"+\" => $lhs }\n    level { infix left o:\"*\" }\n}\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	if len(base.OperatorsRules) != 1 || len(base.OperatorsRules[0].InfixPostfix) != 2 {
		t.Fatalf("got %d Operators Rules, want one with two operators", len(base.OperatorsRules))
	}
	// mutant returns a copy of the module whose lines edit may change.
	mutant := func(edit func(o *bytecode.OperatorsRuleInfo)) *bytecode.Module {
		m := *base
		o := base.OperatorsRules[0]
		o.Operands = append([]bytecode.LineInfo(nil), o.Operands...)
		o.InfixPostfix = append([]bytecode.OperatorInfo(nil), o.InfixPostfix...)
		edit(&o)
		m.OperatorsRules = []bytecode.OperatorsRuleInfo{o}
		return &m
	}
	plus, times := base.OperatorsRules[0].InfixPostfix[0], base.OperatorsRules[0].InfixPostfix[1]
	if len(plus.Line.Scope) > 0 || len(times.Line.Scope) == 0 {
		t.Fatalf("the scopes of + and * are %v and %v, want none and one", plus.Line.Scope, times.Line.Scope)
	}
	if l := plus.Line; !l.Span || !l.OpUnused || l.Action < 0 {
		t.Fatalf("the line of + is %+v, want a span-valued line with an action that leaves its operator unused", l)
	}
	marked := mutant(func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Line.Span = true })
	if err := program.ValidateModule(marked); err != nil {
		t.Fatalf("marked module: %v", err)
	}
	data := writeModule(marked)
	r := &bytecode.Decoder{Data: data, Strs: marked.Strings}
	got := r.ReadModule()
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !reflect.DeepEqual(got.OperatorsRules, marked.OperatorsRules) {
		t.Fatalf("the marks read back as %+v, want %+v", got.OperatorsRules, marked.OperatorsRules)
	}
	for _, tc := range []struct {
		name, want string
		edit       func(o *bytecode.OperatorsRuleInfo)
	}{
		{"operand line", "span-valued Operators Rule operand line", func(o *bytecode.OperatorsRuleInfo) { o.Operands[0].Span = true }},
		{"line with captures", "span-valued Operators Rule line with captures", func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[1].Line.Span = true }},
		{"unused operator of a line that is not span-valued", "not span-valued or has no action leaves its operator unused", func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Line.Span = false }},
		{"unused operator of a line without an action", "not span-valued or has no action leaves its operator unused", func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Line.Action = -1 }},
	} {
		err := program.ValidateModule(mutant(tc.edit))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
}
