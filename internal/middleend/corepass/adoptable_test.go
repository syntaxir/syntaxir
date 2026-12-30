package corepass

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

// call returns a call of the rule id.
func call(id int) *core.Call { return &core.Call{Rule: id} }

// plus returns the repetition n+.
func plus(n core.Node) *core.Repeat { return &core.Repeat{Min: 1, Max: -1, Body: n} }

// recovery returns n #recover(skip=skip).
func recovery(n, skip core.Node) *core.Recover { return &core.Recover{Body: n, Skip: skip} }

// missingLit returns the literal text with #missing.
func missingLit(text string) *core.Missing { return &core.Missing{Lit: lit(text), Body: lit(text)} }

// TestAdoptable checks which rules a recovery pass may take from the strict pass, without
// insertion and with it: the pass-independent, memoized rules whose evaluation leaves nothing
// behind but its own entry (computer.adoptable). In each grammar rule 0 is the start rule.
func TestAdoptable(t *testing.T) {
	t.Parallel()
	// twice calls each rule of ids from two places, so that a rule that calls a rule is memoized.
	twice := func(ids ...int) core.Node {
		var alts []core.Node
		for _, id := range ids {
			alts = append(alts, seq(call(id), lit("1")), seq(call(id), lit("2")))
		}
		return choice(alts...)
	}
	for _, g := range []struct {
		name       string
		rules      []*core.Rule
		plain, ins []string // the adoptable rules
	}{
		// idc calls no rule, so the pass evaluates it at every call: kw is quiet.
		{"keyword", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2), lit(";"))),
			rule(1, "kw", seq(lit("if"), &core.Look{Neg: true, Body: call(2)})),
			rule(2, "idc", class('a', 'z')),
		}, []string{"kw"}, []string{"kw"}},
		// w repeats, and a pass without insertion may record its walk.
		{"name", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2), lit(";"))),
			rule(1, "name", seq(call(2), &core.Opt{Body: lit("_")})),
			rule(2, "w", plus(class('a', 'z'))),
		}, nil, []string{"name"}},
		// The repetition in the rule itself, bounded, counts too.
		{"bounded repetition", []*core.Rule{
			rule(0, "main", recovery(twice(1), lit(";"))),
			rule(1, "r", seq(call(2), &core.Repeat{Min: 2, Max: 2, Body: lit("x")})),
			rule(2, "c", lit("c")),
		}, nil, []string{"r"}},
		// outer calls kw, which the pass memoizes; through, called from one place, is not memoized, and
		// what it calls is part of the evaluation of far.
		{"memoized callee", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2, 4), lit(";"))),
			rule(1, "outer", seq(call(2), lit("!"))),
			rule(2, "kw", seq(lit("if"), call(5))),
			rule(3, "through", seq(lit("("), call(2))),
			rule(4, "far", seq(lit("["), call(3))),
			rule(5, "leaf", lit("z")),
		}, []string{"kw"}, []string{"kw"}},
		// A rule that recovers is pass-dependent; one that reaches #missing is so with insertion.
		{"pass-dependent", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2), lit(";"))),
			rule(1, "rec", recovery(seq(call(3), lit("a")), lit("."))),
			rule(2, "gap", seq(call(3), missingLit(","))),
			rule(3, "leaf", lit("z")),
		}, []string{"gap"}, nil},
		// The operands of an Operators Rule leave no record; its skip line does if it repeats.
		{"operators", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2), lit(";"))),
			rule(1, "expr", &core.OperatorsRule{Operands: []*core.OpLine{{Body: call(3)}}}),
			rule(2, "spaced", &core.OperatorsRule{Skip: &core.OpLine{Body: plus(lit(" "))}, Operands: []*core.OpLine{{Body: call(3)}}}),
			rule(3, "num", class('0', '9')),
		}, []string{"expr"}, []string{"expr", "spaced"}},
		// With a left-recursion cycle in the recovery program, a repetition of the strict pass may hand
		// its elements to two values, so name is not adoptable with insertion either.
		{"left recursion", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2, 4), lit(";"))),
			rule(1, "kw", seq(lit("if"), &core.Look{Neg: true, Body: call(3)})),
			rule(2, "name", seq(call(5), lit("_"))),
			rule(3, "idc", class('a', 'z')),
			rule(4, "sum", choice(seq(call(4), lit("+"), call(3)), call(3))),
			rule(5, "w", plus(class('a', 'z'))),
		}, []string{"kw"}, []string{"kw"}},
		// The cycle of sum closes through an insertion alone, so only the pass with insertion has it.
		{"left recursion with insertion", []*core.Rule{
			rule(0, "main", recovery(twice(1, 2, 3), lit(";"))),
			rule(1, "kw", seq(lit("if"), call(5))),
			rule(2, "name", seq(call(4), lit("_"))),
			rule(3, "sum", choice(seq(missingLit("("), call(3), lit(")")), call(5))),
			rule(4, "w", plus(class('a', 'z'))),
			rule(5, "leaf", lit("z")),
		}, []string{"kw"}, []string{"kw"}},
	} {
		t.Run(g.name, func(t *testing.T) {
			f := Compute(module(g.rules...), nil)
			var plain, ins []string
			recursive, recursiveIns := false, false
			for i := range f.Rules {
				recursive, recursiveIns = recursive || f.Rules[i].Cycle != 0, recursiveIns || f.Rules[i].CycleIns != 0
			}
			for _, r := range g.rules {
				if f.Rules[r.ID].Adoptable {
					plain = append(plain, r.Name)
				}
				if f.Rules[r.ID].AdoptableIns {
					ins = append(ins, r.Name)
				}
				if k := &f.Rules[r.ID]; k.AnswersDeferred != (k.Adoptable && !recursive) || k.AnswersDeferredIns != (k.AdoptableIns && !recursiveIns) {
					t.Errorf("%s: deferred calls answered %t, with insertion %t; adoptable %t and %t, left recursion %t and %t",
						r.Name, k.AnswersDeferred, k.AnswersDeferredIns, k.Adoptable, k.AdoptableIns, recursive, recursiveIns)
				}
			}
			if !slices.Equal(plain, g.plain) || !slices.Equal(ins, g.ins) {
				t.Errorf("adoptable %v, with insertion %v; want %v and %v", plain, ins, g.plain, g.ins)
			}
		})
	}
}

// TestAdoptableTwin checks that a value-free twin has the fact of its rule, and that a call of a
// twin of a memoized rule is a call of a memoized rule.
func TestAdoptableTwin(t *testing.T) {
	t.Parallel()
	m := module(
		rule(0, "main", recovery(choice(seq(call(1), lit("1")), seq(call(1), lit("2")), seq(call(2), lit("3")), seq(call(2), lit("4"))), lit(";"))),
		rule(1, "kw", seq(lit("if"), call(3))),
		rule(2, "outer", seq(&core.Look{Neg: true, Body: call(4)}, call(3))),
		rule(3, "leaf", lit("z")),
		rule(4, "kw", seq(lit("if"), call(3))),
	)
	m.Rules[1].Twin = m.Rules[4]
	f := Compute(m, nil)
	if !f.Rules[1].Adoptable || !f.Rules[4].Adoptable {
		t.Errorf("kw %t, its twin %t; want both adoptable", f.Rules[1].Adoptable, f.Rules[4].Adoptable)
	}
	if f.Rules[2].Adoptable || f.Rules[2].AdoptableIns {
		t.Error("a rule that calls the twin of a memoized rule is adoptable")
	}
}
