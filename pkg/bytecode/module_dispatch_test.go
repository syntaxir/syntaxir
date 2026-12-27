package bytecode_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleOperatorDispatch checks the dispatch entries of the operators of an Operators Rule: the
// compiled module gives one to each operator whose line begins with terminals, with the ASCII
// characters at which it runs and the expectations of those terminals in the line's order; the
// entries survive writing and reading; and validation refuses an entry without an expectation, an
// expectation outside the table, and an entry in a list of more than OperatorDispatchMax operators,
// whose rows the runtimes do not hold.
func TestModuleOperatorDispatch(t *testing.T) {
	t.Parallel()
	prog := enginetest.CompileBare(t, "rule main = e !.\nrule e = #operators {\n    operand [0-9]+\n    level { infix left \"<=\" / [a-b] }\n    level { infix left &\"*\" \"*\" }\n    level { prefix \"-\" }\n}\n")
	base := prog.Module()
	if err := program.ValidateModule(base); err != nil {
		t.Fatal(err)
	}
	if len(base.OperatorsRules) != 1 || len(base.OperatorsRules[0].InfixPostfix) != 2 || len(base.OperatorsRules[0].Prefix) != 1 {
		t.Fatalf("got %d Operators Rules, want one with two infix operators and a prefix operator", len(base.OperatorsRules))
	}
	set := func(chars string) (s [2]uint64) {
		for _, c := range chars {
			s[c/64] |= 1 << (c % 64)
		}
		return s
	}
	o := base.OperatorsRules[0]
	le, star, neg := o.InfixPostfix[0].Dispatch, o.InfixPostfix[1].Dispatch, o.Prefix[0].Dispatch
	if le == nil || le.ASCII != set("<ab") || len(le.Skip) != 2 {
		t.Errorf("the entry of \"<=\" / [a-b] is %+v, want the characters <, a and b and two expectations", le)
	}
	if star != nil {
		t.Errorf("the line that begins with a lookahead has the entry %+v, want none", star)
	}
	if neg == nil || neg.ASCII != set("-") || len(neg.Skip) != 1 {
		t.Errorf("the entry of \"-\" is %+v, want the character - and one expectation", neg)
	}
	if t.Failed() {
		t.FailNow()
	}
	data := writeModule(base)
	r := &bytecode.Decoder{Data: data, Strs: base.Strings}
	got := r.ReadModule()
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	if !reflect.DeepEqual(got.OperatorsRules, base.OperatorsRules) {
		t.Fatalf("the entries read back as %+v, want %+v", got.OperatorsRules, base.OperatorsRules)
	}
	// mutant returns a copy of the module whose infix operators edit may change.
	mutant := func(edit func(o *bytecode.OperatorsRuleInfo)) *bytecode.Module {
		m := *base
		o := base.OperatorsRules[0]
		o.InfixPostfix = append([]bytecode.OperatorInfo(nil), o.InfixPostfix...)
		edit(&o)
		m.OperatorsRules = []bytecode.OperatorsRuleInfo{o}
		return &m
	}
	with := func(d bytecode.OperatorDispatch) func(o *bytecode.OperatorsRuleInfo) {
		return func(o *bytecode.OperatorsRuleInfo) { o.InfixPostfix[0].Dispatch = &d }
	}
	for _, tc := range []struct {
		name, want string
		edit       func(o *bytecode.OperatorsRuleInfo)
	}{
		{"no expectation", "passes over records no expectation", with(bytecode.OperatorDispatch{ASCII: le.ASCII})},
		{"expectation outside the table", "expectation", with(bytecode.OperatorDispatch{ASCII: le.ASCII, Skip: []int{bytecode.FixedExps + len(base.Strings)}})},
		{"negative expectation", "expectation", with(bytecode.OperatorDispatch{ASCII: le.ASCII, Skip: []int{-1}})},
		{"list too long", fmt.Sprintf("list of %d operators has a dispatch entry", bytecode.OperatorDispatchMax+1), func(o *bytecode.OperatorsRuleInfo) {
			for len(o.InfixPostfix) <= bytecode.OperatorDispatchMax {
				o.InfixPostfix = append(o.InfixPostfix, o.InfixPostfix[1])
			}
		}},
	} {
		err := program.ValidateModule(mutant(tc.edit))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want an error with %q", tc.name, err, tc.want)
		}
	}
	// A list of exactly OperatorDispatchMax operators may have entries.
	if err := program.ValidateModule(mutant(func(o *bytecode.OperatorsRuleInfo) {
		for len(o.InfixPostfix) < bytecode.OperatorDispatchMax {
			o.InfixPostfix = append(o.InfixPostfix, o.InfixPostfix[1])
		}
	})); err != nil {
		t.Errorf("a list of %d operators: %v", bytecode.OperatorDispatchMax, err)
	}
}
