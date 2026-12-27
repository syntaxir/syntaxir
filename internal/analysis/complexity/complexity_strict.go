package complexity

import (
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
)

// A parse with recovery enabled runs a strict pass before the pass that recovers
// (spec/runtime/parsing.md#strict-first-recovery). The strict pass runs the grammar with every #recover
// inert: its skips make no call, and its left-recursion cycles and leaders are those that are left.
// Where no left call in a skip is on a cycle, those are the cycles of the grammar as written, and a
// strict pass is classified no worse than the grammar.
// Otherwise a rule can be a leader of the grammar and not of the strict pass, the conditions ask
// less of a leader, and the strict program is classified by itself too.

// strictClassificationOn says whether the strict program is classified where a left call in a skip
// is on a cycle. The variable is a test hook: off is the mutant that classifies the grammar as
// written only.
var strictClassificationOn = true

// needsStrict reports whether the parses with recovery enabled from the start rule run a strict
// pass whose program k, the classifier of the grammar as written, does not cover: the start rule
// has recovery, and a rule that it reaches makes a left call in a skip that is on a cycle.
func (k *classifier) needsStrict() bool {
	rules := k.facts.source.Facts.Rules
	if !strictClassificationOn || !rules[k.ruleIDs[k.start]].Recovers {
		return false
	}
	for id, r := range rules {
		k.control.Poll()
		if r.Cycle == 0 || !k.reach[k.rules[id].Name] {
			continue
		}
		// The left calls of the strict analysis are those of the rule less the calls in skips.
		strict := map[int]int{}
		for _, callee := range r.LeftCallsStrict {
			strict[callee]++
		}
		for _, callee := range r.LeftCalls {
			if strict[callee]--; strict[callee] < 0 && rules[callee].Cycle == r.Cycle {
				return true
			}
		}
	}
	return false
}

// strictSource returns src with the facts of the strict program (check.Model.StrictFlags): the
// cycles, leaders and members of the strict analysis, and no rule whose value holds a recovered
// error. Which rules are memoized follows, as in that program, from those leaders and from the call
// sites of the grammar, skips included (corepass.Rule.Transient), and a leader of the grammar that
// the strict analysis does not make a leader is memoized (check.Options.StrictPass).
func strictSource(src *Source) *Source {
	facts := *src.Facts
	facts.Rules = slices.Clone(facts.Rules)
	for i := range facts.Rules {
		r := &facts.Rules[i]
		if r.Leader && !r.LeaderStrict {
			r.Transient = false
		}
		r.LeftCalls, r.Cycle, r.Leader, r.Member, r.Succeeds = r.LeftCallsStrict, r.CycleStrict, r.LeaderStrict, r.MemberStrict, r.SucceedsStrict
		r.Recovering = -1
	}
	return &Source{Module: src.Module, Facts: &facts}
}

// withStrict returns the classification of a start rule with recovery whose two programs are
// classified apart: c is that of the grammar as written and s that of the strict program. The cost
// is linear only when both are, the causes of both count, and the budget covers either.
func (c *Complexity) withStrict(s *Complexity) *Complexity {
	merge := func(a, b []ComplexityCause) []ComplexityCause {
		for _, x := range b {
			if !slices.Contains(a, x) {
				x.Message += " (in the strict pass)"
				a = append(a, x)
			}
		}
		return sortCauses(a)
	}
	out := *c
	out.Causes, out.Reasons, out.Env = merge(c.Causes, s.Causes), merge(c.Reasons, s.Reasons), merge(c.Env, s.Env)
	out.Combinations = max(c.Combinations, s.Combinations)
	out.setClass()
	out.Budget = nil
	if out.Class != ClassLinear {
		return &out
	}
	if c.Budget == nil || s.Budget == nil {
		if out.NoBudget == "" {
			out.NoBudget = s.NoBudget
		}
		return &out
	}
	out.Budget = &Budget{PerUnit: max(c.Budget.PerUnit, s.Budget.PerUnit), Fixed: max(c.Budget.Fixed, s.Budget.Fixed),
		Combinations: max(c.Budget.Combinations, s.Budget.Combinations)}
	return &out
}

// strictClassifier returns the classifier of the strict program of the grammar that k classifies.
func (in *classifierInput) strictClassifier(k *classifier, start string, control *cancel.Control) *classifier {
	src := strictSource(k.facts.source)
	rf := sourceFacts(src, in.structural.Rules, control)
	v := Build(src, Options{Strict: true}, control)
	s := newClassifierOf(in.structural.Canonical.Grammar, v, rf, start, control)
	s.inlineNames = in.names
	s.siteSwitches = in.sites
	return s
}
