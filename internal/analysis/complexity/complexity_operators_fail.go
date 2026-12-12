package complexity

import (
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// operatorFailure refines the continuations of the unit u of an operator part of an Operators
// Rule by the ways in which the unit ends after a scanning source examined input. The part ends
// in one of three ways: it is refused by its binding level or by the associativity of the part
// applied last, before its right operand is parsed; its part, or a source in the skip before it,
// fails; or its right operand fails. After a failure the rule goes on with the other operator
// parts, and with what follows the rule, so those are continuations of the unit; after a refusal
// it does not fall back to another part (spec/language/operators-rule.md, "Operator selection"),
// so only what follows the rule is, the continuation marked refused. The enclosing levels that end
// at the same position take the outcome of the part from the carry instead of trying the parts
// again.
//
// A part that cannot fail after a source in it, whose right operand cannot fail
// (operatorsNeverFail), ends before its right operand starts: its part does not match, before a
// source in the part examined input; its level refuses it; or it matches and loses the selection.
// The other parts of the round, and the operand items after the prefix parts of a head, start
// after the same evaluation of the skip, so they examine again none of its input, whatever the
// skip scans; what follows a refusal can, which includes the rounds of an enclosing evaluation of
// the rule when the rule nests through a call, since a carry does not pass out of a call
// (spec/proofs/linear-cost.md, "Units that cannot fail"), and so can the parts that win the
// selection over a part that has a source of its own (spec/runtime/parsing.md, condition 2). It
// returns the continuations to check and whether the check is needed at all: when neither the
// skip nor the part contains a scanning source, the unit examined no source when it ends, and it
// is committing.
func (k *classifier) operatorFailure(u *unit, conts []contSpec) (checked []contSpec, needed bool) {
	p := u.op
	pr := k.operatorsBody(u.rule)
	if p == nil || pr == nil {
		return conts, true
	}
	skipSource := nfOn.skipGate && pr.Skip != nil && k.containsSource(pr.Skip.Body)
	switch {
	case (p.Kind != ast.Postfix || !nfOn.postfixFree) && !k.operatorsNeverFail(u.rule):
		return conts, true
	case k.failsAfterSource(p.Line.Body), !nfOn.skipFree && skipSource && !k.succeedsOf(p.Line.Body):
		return conts, true
	case !skipSource && !k.containsSource(p.Line.Body):
		return nil, false
	}
	// A part with a source of its own can match and still be abandoned: another part that matches
	// longer, or as long and declared first, wins the selection (spec/language/operators-rule.md,
	// "Operator selection"), and a prefix or postfix part that matches nothing is no candidate. The
	// round then goes on after the match of the part that wins, which is no shorter, and a part that
	// cannot fail after a source examines beyond its own match no more than a constant unless it
	// overruns (overruns): only then can the parts of the round examine again what its sources
	// examined, so only then are they continuations of the unit. When no part wins, the level ends
	// after a postfix part that matches nothing, the continuation marked refused, and the head goes
	// on with the operand items after a prefix part that matches nothing; those items need no check
	// here, since the units through which the part overruns are checked against what follows them
	// in the part and then its right operand, which parses the same operand items at the same
	// position. The skip alone adds no part: it is evaluated once for the round, before every part.
	lost := nfOn.selectionLoss && k.containsSource(p.Line.Body) && (!nfOn.overrunGate || k.overruns(p.Line.Body))
	for _, cs := range conts {
		if cs.refused || lost && cs.sibling {
			checked = append(checked, cs)
		}
	}
	return checked, true
}

// overruns reports whether n, in itself or in a rule that it calls, can examine input through a
// scanning source beyond the end of its match by more than a constant, when it cannot fail after a
// source: a positive lookahead that reaches a source, in its expression or through a call as &r
// does when r scans, which matches nothing, and a repetition or
// an option whose expression can fail after a source, whose last try is undone. Everything else
// that n evaluates either fails before its sources examined input, ends its match where its
// sources stopped, or fails n after a source (failsAfterSource).
func (k *classifier) overruns(n core.Node) bool {
	found := false
	check := func(x core.Node) {
		switch y := x.(type) {
		case *core.Look:
			found = found || !y.Neg && k.containsSource(y.Body)
		case *core.Repeat:
			found = found || k.failsAfterSource(y.Body)
		case *core.Opt:
			found = found || k.failsAfterSource(y.Body)
		}
	}
	walkNodes(n, func(x core.Node) {
		check(x)
		if name, ok := k.calledRule(x); ok {
			for r := range k.reachable(name) {
				walkNodes(k.ruleBody(r), check)
			}
		}
	})
	return found
}

// neverFailSwitches are the conditions of the proof that an Operators Rule cannot fail, and the
// gates of the skip and of the selection in operatorFailure and their precision, each on by
// default. The variable is a test hook: each off setting is a classifier that proves an Operators Rule not to fail, or a unit not to need a
// check, on a wrong ground, and classifies as Linear a grammar that costs more
// (TestOperatorsNeverFailMutants, with one control for each).
//   - selfOperand off counts an operand that calls the rule as one that always succeeds.
//   - cutAfter off lets a part have items that can fail after its #cut.
//   - looseCut off lets an operand item before the one that always succeeds commit the choice.
//   - emptyCut off lets a prefix or postfix part with a #cut match nothing.
//   - postfixFree off requires the rule not to fail also for a postfix part, which has no right
//     operand: a loss of precision, pinned by a grammar that stays Linear only with it.
//   - skipGate off ignores a scanning source in the skip, so that a unit whose part contains none
//     is not checked at all, not even against what follows a refusal.
//   - skipFree off requires the part not to fail also after a source in the skip, as if the other
//     parts of the round evaluated the skip again: a loss of precision, pinned by a grammar that
//     stays Linear only with it.
//   - selectionLoss off checks a part with a source of its own only against what follows a
//     refusal, as if a part that matches were never abandoned, which classifies quadratic grammars
//     such as e = #operators { operand ""; level { postfix "a" &("b" [a-z]*); postfix "ab" } }
//     Linear.
//   - overrunGate off checks such a part against the other parts also when it cannot examine input
//     beyond its own match by more than a constant: a loss of precision, pinned by grammars that
//     stay Linear only with it.
var nfOn = neverFailSwitches{selfOperand: true, cutAfter: true, looseCut: true, emptyCut: true, skipGate: true, postfixFree: true, skipFree: true, selectionLoss: true, overrunGate: true}

type neverFailSwitches struct {
	selfOperand, cutAfter, looseCut, emptyCut, skipGate, postfixFree, skipFree bool
	selectionLoss, overrunGate                                                 bool
}

// operatorsNeverFail reports a proof that the Operators Rule of rule, evaluated at any position
// and at any binding level, does not fail. It is the proof of corepass.Facts.SucceedsEveryMode for an
// Operators Rule, which that fact does not give: the fact proves only rules outside every call
// cycle, and the right operand of an operator part calls the rule itself. Here the right operand
// is proved by induction on the input that remains: an evaluation of the rule that does not fail
// at a shorter remainder, or at the same position when the part consumed nothing and the right
// operand does not apply it again (spec/language/operators-rule.md, "Operator selection"), does
// not fail the right operand of a part at it. So the rule does not fail when:
//   - an operand item always succeeds (the proof of Succeeds never holds for a call of a rule on a
//     call cycle, the rule itself included), and no item before it has a cut that commits the
//     choice of operands (a loose cut);
//   - no part ends the expression with a failure after a cut: a part with a cut has nothing after
//     the cut that can fail, since its right operand cannot fail by the induction, and a prefix or
//     postfix part with a cut cannot match nothing, which would be rejected after the cut
//     (a cut failure). A #cut in the skip does not matter: "If skip does not match, nothing is
//     skipped" (spec/language/operators-rule.md, "skip") and "Cuts remain local to their
//     parser-expression choice or called rule" (same file, "Operator selection"), so a skip that
//     fails after a cut skips nothing and fails no round (TestOperatorsSkipCutIsLocal).
//
// An operator part whose right operand fails is not applied and the expression ends before it, so
// failing right operands alone do not make the rule fail.
func (k *classifier) operatorsNeverFail(rule string) bool {
	if v, ok := k.neverFail[rule]; ok {
		return v
	}
	if k.neverFail == nil {
		k.neverFail = map[string]bool{}
	}
	v := k.computeOperatorsNeverFail(rule)
	k.neverFail[rule] = v
	return v
}

func (k *classifier) computeOperatorsNeverFail(rule string) bool {
	pr := k.operatorsBody(rule)
	if pr == nil {
		return false
	}
	sure := false
	for _, o := range pr.Operands {
		if k.succeedsOf(o.Body) || !nfOn.selfOperand && k.callsRule(o.Body, rule) {
			sure = true
			break
		}
		if nfOn.looseCut && k.looseCutOf(o.Body) {
			return false
		}
	}
	if !sure {
		return false
	}
	for _, p := range pr.Ops {
		if !hasCut(p.Line.Body) {
			continue
		}
		if nfOn.emptyCut && p.Kind != ast.Infix && k.nullableOf(p.Line.Body) {
			return false
		}
		if nfOn.cutAfter && !k.cutIsLast(p.Line.Body) {
			return false
		}
	}
	return true
}

// callsRule reports whether n calls the rule, directly or through the rules that it calls.
func (k *classifier) callsRule(n core.Node, rule string) bool {
	found := false
	walkNodes(n, func(x core.Node) {
		if name, ok := k.calledRule(x); ok && (name == rule || k.reachable(name)[rule]) {
			found = true
		}
	})
	return found
}

// hasCut reports whether n contains a #cut, outside the rules that it calls, whose cuts are local.
func hasCut(n core.Node) bool {
	found := false
	walkNodes(n, func(x core.Node) {
		if _, ok := x.(*core.Cut); ok {
			found = true
		}
	})
	return found
}

// cutIsLast reports whether the only cuts of n are items of its top-level sequence, and every item
// after the last of them always succeeds, so that nothing after a cut that the part passed can
// fail except its right operand.
func (k *classifier) cutIsLast(n core.Node) bool {
	items := []core.Node{n}
	if s, ok := n.(*core.Seq); ok {
		items = s.Items
	}
	last := -1
	for i, it := range items {
		if _, ok := it.(*core.Cut); ok {
			last = i
		} else if hasCut(it) {
			return false
		}
	}
	if last < 0 {
		return false
	}
	for _, it := range items[last+1:] {
		if !k.succeedsOf(it) {
			return false
		}
	}
	return true
}
