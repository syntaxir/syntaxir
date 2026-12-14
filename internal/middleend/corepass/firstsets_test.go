package corepass

import (
	"testing"

	"syntaxir.dev/sxir/internal/ir/core"
)

func allowAll[T any](T) bool { return true }

// TestFirstSetsGuardsOtherAlternatives checks setFirstSets: after guards and trivia-guards it gives
// its First to an alternative whose outcome is a failure with a first set that is no chain, leaves
// the guards of the chains and an alternative without a first set as they are, and refuses the
// alternatives that its decision refuses.
func TestFirstSetsGuardsOtherAlternatives(t *testing.T) {
	// e = ("a" / "b") "c" / "d" / "e"?   (value-free)
	set := seq(choice(lit("a"), lit("b")), lit("c"))
	m := valueFree(module(rule(0, "e", choice(set, lit("d"), &core.Opt{Body: lit("e")}))))
	alts := m.Rules[0].Body.(*core.Choice).Alts
	passes(t, m, guarding, func(m *core.Module) {
		if n := setFirstSets(m, allowAll); n != 1 {
			t.Errorf("setFirstSets guarded %d alternatives, want 1", n)
		}
	})
	if g := alts[0].Guard; g == nil || g.Chain || alts[0].GuardedClass {
		t.Errorf("alternative of a set: guard %v, guarded class %v", g, alts[0].GuardedClass)
	} else if s := firstString(m, g); s != "[a-b]" {
		t.Errorf("alternative of a set: guard %s, want [a-b]", s)
	}
	if g := alts[1].Guard; g == nil || !g.Chain {
		t.Errorf("chain alternative: guard %v, want the chain of guards", g)
	}
	if alts[2].Guard != nil {
		t.Errorf("nullable alternative: guard %s, want none", firstString(m, alts[2].Guard))
	}

	refused := valueFree(module(rule(0, "e", choice(seq(choice(lit("a"), lit("b")), lit("c")), lit("d")))))
	passes(t, refused, guarding, func(m *core.Module) {
		if n := setFirstSets(m, func(*core.Alt) bool { return false }); n != 0 {
			t.Errorf("refused: setFirstSets guarded %d alternatives, want 0", n)
		}
	})
	if g := refused.Rules[0].Body.(*core.Choice).Alts[0].Guard; g != nil {
		t.Errorf("refused alternative has guard %s", firstString(refused, g))
	}
}

// TestFirstSetsKeepsTriviaGuards checks that setFirstSets leaves an alternative with a guard through
// trivia without a guard: the guard through trivia is the more precise one.
func TestFirstSetsKeepsTriviaGuards(t *testing.T) {
	a := &core.Alt{Body: lit("x")}
	m := valueFree(module(rule(0, "e", &core.Choice{Alts: []*core.Alt{a, {Body: lit("y")}}})))
	analyzed(t, m)
	// The pass reads only whether the alternative has one.
	a.Trivia = &core.TriviaGuard{}
	if n := setFirstSets(m, allowAll); n != 1 || a.Guard != nil {
		t.Errorf("setFirstSets guarded %d alternatives (the trivia-guarded one: %v), want only the other", n, a.Guard)
	}
}

// TestLineGuards checks setLineGuards: an operand line and an operator line whose bodies fail with a
// first set get their First as a guard, the skip line and a nullable line get none, and the guards
// pass the verifier.
func TestLineGuards(t *testing.T) {
	skip := &core.OpLine{Body: &core.Repeat{Max: -1, Body: lit(" ")}}
	operand := &core.OpLine{Body: choice(class('0', '9'), lit("("))}
	nullable := &core.OpLine{Body: &core.Opt{Body: lit("!")}}
	op := &core.Operator{ID: 0, Kind: "infix", Level: 1, Line: &core.OpLine{Body: lit("+")}}
	m := valueFree(module(rule(0, "e", &core.OperatorsRule{Skip: skip, Operands: []*core.OpLine{operand, nullable}, Ops: []*core.Operator{op}})))
	var asked []*core.OpLine
	passes(t, m, func(m *core.Module) {
		if n := setLineGuards(m, func(l *core.OpLine) bool { asked = append(asked, l); return true }); n != 2 {
			t.Errorf("setLineGuards guarded %d lines, want 2", n)
		}
	})
	if skip.Guard != nil || nullable.Guard != nil {
		t.Errorf("skip line guard %v, nullable line guard %v, want none", skip.Guard, nullable.Guard)
	}
	if s := firstString(m, operand.Guard); s != "[(0-9]" {
		t.Errorf("operand line guard %s, want [(0-9]", s)
	}
	if s := firstString(m, op.Line.Guard); s != "'+'" {
		t.Errorf("operator line guard %s, want '+'", s)
	}
	// The decisions are asked in the order of the lines, without the skip line, and only where a
	// line's body has a first set.
	if len(asked) != 2 || asked[0] != operand || asked[1] != op.Line {
		t.Errorf("decisions asked for %d lines, want the operand line and the operator line", len(asked))
	}
}

// TestLineGuardVerified checks that the verifier rejects a line guard that is not the First of the
// line's body and a guarded skip line.
func TestLineGuardVerified(t *testing.T) {
	operand := &core.OpLine{Body: lit("x")}
	skip := &core.OpLine{Body: lit(" ")}
	m := valueFree(module(rule(0, "e", &core.OperatorsRule{Skip: skip, Operands: []*core.OpLine{operand}})))
	analyzed(t, m)
	other := valueFree(module(rule(0, "e", lit("y"))))
	analyzed(t, other)
	operand.Guard = other.Rules[0].Body.Attrs().First
	if err := core.Verify(m); err == nil {
		t.Errorf("a stale line guard passes the verifier")
	}
	operand.Guard = operand.Body.Attrs().First
	if err := core.Verify(m); err != nil {
		t.Fatalf("the line guard of its body's First: %v", err)
	}
	skip.Guard = skip.Body.Attrs().First
	if err := core.Verify(m); err == nil {
		t.Errorf("a guarded skip line passes the verifier")
	}
}
