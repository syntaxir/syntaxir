package complexity

import (
	"math"

	"syntaxir.dev/sxir/internal/ir/core"
)

// Budget is the bound on the compute units of a parse that the classifier derives for a grammar
// of the class Linear: a parse of n position units costs at most PerUnit * n + Fixed units. The
// units are the logical events of record 076, and n is the length of the input in the position
// unit of the parse. The constants cover both position units: a literal counts its length in
// bytes and a character or class the four bytes of its widest encoding, which is at least what a
// code-point position unit advances.
//
// The bound is derived from the structure of the grammar by the formula of record 079. Its
// constants come from the lemmas of the linear-cost proof and wait for the proof to confirm them,
// so the bound is reported and is not yet applied as the default.
type Budget struct {
	// PerUnit is c, the units for each position unit of the input, and Fixed is k, the units
	// that remain at an empty input.
	PerUnit, Fixed uint64
	// Combinations is K of the classification, which the bound includes.
	Combinations int
	// Unproved reports that the bound holds a count that the linear-cost proof does not bound by a
	// stated constant: the activations of a scanning source in a rule that calls no rule and is
	// not memoized at its calls, of a bounded scan, of a repetition whose walks keep records (a
	// skip-run, run or scan site), whose iterations Lemma 17 counts without an explicit constant,
	// or of the call that starts the growth of a leader, whose successful growth activations the
	// proof counts without an explicit constant; or the units of an action, predicate or binding
	// whose values or operations on values grow with the input, which Lemma 6 bounds without one.
	// The derivation gives each a count all the same, so the bound is conditional on that count.
	Unproved bool
}

// Units returns the bound for an input of n position units, and false if it exceeds what a
// counter holds.
func (b Budget) Units(n uint64) (uint64, bool) {
	hi, lo := mulAdd(b.PerUnit, n, b.Fixed)
	return lo, hi == 0
}

func mulAdd(a, b, c uint64) (hi, lo uint64) {
	if a != 0 && b > (math.MaxUint64-c)/a {
		return 1, math.MaxUint64
	}
	return 0, a*b + c
}

// The constants of the derivation (record 079). Each says the lemma of spec/proofs/linear-cost.md
// that it comes from, and is to be confirmed by the proof.
const (
	// budgetMemoEvals is the evaluations of the body of a memoized rule at one position, for each
	// variant (the rule and its value-free twin), binding level and combination of the values of
	// the variables that the rule reads, outside growths (Lemma 3: at most two in each lookahead
	// state and three in all).
	budgetMemoEvals = 3
	// budgetVariants is the variants of a rule that has a value-free twin: the rule and its twin,
	// which have memo entries of their own (Lemma 3).
	budgetVariants = 2
	// budgetLookaheadStates is the lookahead states in which a memoized rule or a leader is
	// evaluated apart at one position: inside a lookahead and outside every one (Evaluations of
	// Rules in spec/runtime/parsing.md).
	budgetLookaheadStates = 2
	// budgetGrowthFixedSteps is the steps of the outer growths of a leader for each position of
	// the input, in one lookahead state, binding level and combination, apart from their
	// successful growth activations: each key has at most two outer growths, one in each lookahead
	// state, and a growth with a successful growth activations takes at most a + 2 steps, so the
	// steps number at most 4(n + 1) plus the activations (Lemma 5, Steps of the growths of a cycle,
	// part 1). The successful growth activations are counted as the activations of a scanning
	// source at the call that starts the growth (budgetActivations, whose evaluations are the
	// growths), and the longest committing word (committingWord) once more for each growth.
	budgetGrowthFixedSteps = 2
	// budgetSourceActivations and budgetSourceRestarts count the activations of a scanning source
	// over the whole parse, all evaluations of the body that holds it together: at most
	// budgetSourceActivations for each position of the input, the evaluations of the body for each
	// key (budgetMemoEvals) in each of its two variants, plus budgetSourceRestarts for each
	// evaluation of the source, plus the growth terms of Lemma 5 that growthSteps counts (Lemma 4,
	// the cover of a scanning source). The derivation counts so the iterations of a repetition, the
	// activations of the operators of an Operators Rule that succeed, the activations of the call
	// that starts a growth and the units of the input that an operation on values reads. The count
	// is conditional on step 1 of Open Steps; for a source in a rule that calls no rule and is not
	// memoized at its calls the proof states no constant, and it leaves bounded scans out; the
	// derivation takes the same count for both, unproved. The bound stays a report until the proof
	// settles them.
	budgetSourceActivations = 6
	budgetSourceRestarts    = 1
	// budgetOperatorTriesFixed and budgetOperatorTriesPerSuccess bound the tries of one
	// evaluation of an Operators Rule expression that holds s activations of its operators that
	// succeed: at most budgetOperatorTriesFixed + budgetOperatorTriesPerSuccess * s (Lemma 4,
	// Evaluations of the parts of an Operators Rule: 12 + 39s). budgetOperatorLevelsFixed is the
	// constant of its levels, at most 13 + 39s. The rounds (25 + 78s), the evaluations of the skip
	// (38 + 117s) and of each part and action follow from the tries and the levels below.
	budgetOperatorTriesFixed      = 12
	budgetOperatorTriesPerSuccess = 39
	budgetOperatorLevelsFixed     = 13
	// budgetClassWidth is the position units a character, a class or `.` advances, at most (the
	// widest UTF-8 encoding).
	budgetClassWidth = 4
	// budgetEntry is the units that no position carries: the entry call and the final syntax
	// error (record 076, events).
	budgetEntry = 2
	// budgetRecoverError is the units of one recovery: the syntax error that it builds (record
	// 076, events), and the error as one of the P errors that Lemma 14 charges once more when a
	// take lists the entries that follow it. The skip expression is a part of the recovery, evaluated
	// at most once in its evaluation (the condition on #recover of the specification), so its own
	// events count with those of the body.
	budgetRecoverError = 2
	// budgetRecoverList is the units that a call adds in a grammar with a recovery: the call may
	// record one list of recovered errors that it reuses, and Lemma 14 charges each recorded list
	// once (the A of P + A + S).
	budgetRecoverList = 1
	// budgetRecoverTake is the units that an evaluation of a body adds in a grammar with a
	// recovery for the take at the store that ends it, a memo entry, a growth result or an
	// attempt of an Operators Rule (the S of P + A + S in Lemma 14). A line of an Operators Rule
	// stores at each of its attempts, so each evaluation of a line counts one more.
	budgetRecoverTake = 1
	// budgetRunSuffixCopy is the units of the suffix copy of a walk of a run site for each iteration
	// that the walk takes from a record: one for each element copied (Compute Units in
	// spec/runtime/parsing.md).
	budgetRunSuffixCopy = 1
	// budgetGrowthStep is the unit of each step of a growth, which evaluates the body of the
	// leader once (Compute Units in spec/runtime/parsing.md).
	budgetGrowthStep = 1
)

// The evaluations of the parts of an Operators Rule at one position, for m evaluations of its
// body there, each as fixed + per * m (Lemma 4, Evaluations of the parts of an Operators Rule):
// an evaluation with s activations of the operators that succeed makes 12 + 39s tries, and the
// activations that succeed number at most budgetSourceActivations for each position over all
// evaluations, as those of any scanning source; a nested activation lies in its own evaluation of
// the body. A level evaluates its head once: the `skip`, each prefix part and the operands up to
// the first that matches; and it makes a round for each of its tries and a last round, each of
// which evaluates the `skip` and each infix and postfix part. A try applies at most one operator,
// whose action is evaluated once; the operand that a head matches evaluates the action of its
// line once.
var (
	budgetOperatorTries = budgetCount{budgetOperatorTriesPerSuccess * budgetSourceActivations, budgetOperatorTriesFixed}
	// budgetOperatorHeads is the heads, one for each level.
	budgetOperatorHeads = budgetCount{budgetOperatorTriesPerSuccess * budgetSourceActivations, budgetOperatorLevelsFixed}
	// budgetOperatorRounds is the rounds: one for each try and a last round for each level.
	budgetOperatorRounds = budgetCount{budgetOperatorTries.fixed + budgetOperatorHeads.fixed, budgetOperatorTries.per + budgetOperatorHeads.per}
	// budgetOperatorSkips is the evaluations of the `skip`: one in each head and in each round.
	budgetOperatorSkips = budgetCount{budgetOperatorHeads.fixed + budgetOperatorRounds.fixed, budgetOperatorHeads.per + budgetOperatorRounds.per}
)

// budgetCount is a count at one position as fixed + per * m, for m evaluations of the body of a
// rule, or of the node that holds what is counted, at that position: the scanning sources add a
// count for each position that does not grow with the evaluations of their body (Lemma 4).
type budgetCount struct{ fixed, per uint64 }

// once is the count of one node evaluated once in each evaluation of the body.
var once = budgetCount{0, 1}

// times returns the count of c inside a node evaluated f times: c.fixed + c.per * m for each of
// the f.fixed + f.per * e evaluations of that node.
func (s *satCount) times(c, f budgetCount) budgetCount {
	return budgetCount{s.add(c.fixed, s.mul(c.per, f.fixed)), s.mul(c.per, f.per)}
}

// scale returns f units for each count of f.
func (s *satCount) scale(units uint64, f budgetCount) budgetCount {
	return budgetCount{s.mul(units, f.fixed), s.mul(units, f.per)}
}

// plus returns a + b.
func (s *satCount) plus(a, b budgetCount) budgetCount {
	return budgetCount{s.add(a.fixed, b.fixed), s.add(a.per, b.per)}
}

// at returns the count for e evaluations of the body.
func (s *satCount) at(c budgetCount, e uint64) uint64 { return s.add(c.fixed, s.mul(c.per, e)) }

// budgetActivations is the count of the activations of a scanning source for each of its
// evaluations: budgetSourceActivations for each position and budgetSourceRestarts for each
// evaluation.
var budgetActivations = budgetCount{budgetSourceActivations, budgetSourceRestarts}

// lineEvals returns the evaluations of the line l of the Operators Rule o in one evaluation of its
// body at one position, and those of the action of the line.
func lineEvals(o *core.OperatorsRule, l *core.OpLine) (body, action budgetCount) {
	if !budgetOperatorActivationsOn {
		return once, once
	}
	if l == o.Skip {
		return budgetOperatorSkips, budgetCount{}
	}
	for _, op := range o.Ops {
		if op.Line != l {
			continue
		}
		if op.Kind == "prefix" {
			return budgetOperatorHeads, budgetOperatorTries
		}
		return budgetOperatorRounds, budgetOperatorTries
	}
	return budgetOperatorHeads, budgetOperatorHeads
}

// The switches of the derivation, each on by default. Each variable is a test hook, whose off
// setting is the derivation that leaves the count out:
// budgetOperatorActivationsOn counts the parts of an Operators Rule for each activation of its
// operators (lineEvals) and off once for each evaluation of the body;
// budgetCallerCoverOn counts a place that calls a rule that is not memoized as often as the body
// of the caller evaluates it, its scanning sources included (Lemma 10), and off once;
// budgetRunSitesOn counts the keys and the suffix copies of the walks of run sites, and off
// nothing for them;
// budgetGrowthStepsOn counts the steps of growths as Lemma 5 amortizes them, and off two growths
// for each binding level with a step for each rule of the cycle and one more;
// budgetCommittingWordOn counts the longest committing word once for each growth, and off nothing;
// budgetMemberKeysOn counts the key of a rule of a cycle other than its leader at its calls, and
// off only the keys of the rules that are memoized at every call. memoCountOn counts the
// evaluations of a memoized rule as Lemma 3 counts them, three for each variant and binding level,
// and off two in all (TestBudgetMemoWitness). The charges of the actions have a switch of their
// own (actionChargesOn in budget_actions.go).
var (
	budgetOperatorActivationsOn = true
	budgetCallerCoverOn         = true
	budgetRunSitesOn            = true
	budgetGrowthStepsOn         = true
	budgetCommittingWordOn      = true
	budgetMemberKeysOn          = true
	memoCountOn                 = true
)

// satCount is arithmetic on counts that saturates at the largest count and records that it did: a count
// that passes what a counter holds makes the bound absent, not wrong.
type satCount struct{ over bool }

func (s *satCount) add(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		s.over = true
		return math.MaxUint64
	}
	return a + b
}

func (s *satCount) mul(a, b uint64) uint64 {
	if a != 0 && b > math.MaxUint64/a {
		s.over = true
		return math.MaxUint64
	}
	return a * b
}

// repeatIterations is the count of the iterations of a repetition with the upper bound max (-1 for
// none) for each of its evaluations: a repetition without an upper bound is a scanning source,
// whose iterations are its activations (budgetActivations); one with an upper bound is not, and
// iterates at most max times in each evaluation.
func repeatIterations(max int) budgetCount {
	if max < 0 {
		return budgetActivations
	}
	return budgetCount{0, uint64(max)}
}

// budgetWalk calls visit for each node of the body n of a rule with its multiplicity f: the number
// of times it is evaluated at one position, at most, as a count of the evaluations of the body
// there (Lemma 1 outside the scanning sources, and the cover of Lemma 4 inside them). The parts of
// a repetition other than an option count repeatIterations for each evaluation of the
// repetition, and the lines of an Operators Rule as lineEvals gives. action is called for each action expression that the body
// evaluates, of a predicate, a binding or a line, with its multiplicity and its place: the predicate
// or binding, or the body of the line.
func budgetWalk(s *satCount, n core.Node, f budgetCount, visit func(core.Node, budgetCount), action func(core.ActionExpr, core.Node, budgetCount)) {
	if n == nil {
		return
	}
	visit(n, f)
	switch x := n.(type) {
	case *core.OperatorsRule:
		for _, l := range x.Lines() {
			body, act := lineEvals(x, l)
			budgetWalk(s, l.Body, s.times(body, f), visit, action)
			if l.Action != nil {
				action(l.Action, l.Body, s.times(act, f))
			}
		}
		return
	case *core.Repeat:
		if x.Max != 1 {
			budgetWalk(s, x.Body, s.times(repeatIterations(x.Max), f), visit, action)
			return
		}
	case *core.Pred:
		action(x.Action, x, f)
	case *core.BindNode:
		action(x.Action, x, f)
	}
	for _, c := range core.Children(n) {
		budgetWalk(s, c, f, visit, action)
	}
}

// deriveBudget returns the bound of the grammar from the start rule, or nil when it is not
// derived: for a grammar that is not of the class Linear (the other classes depend on what no
// constant of the grammar gives), or when a count passes what a counter holds.
func (k *classifier) deriveBudget(c *Complexity) *Budget {
	// The counts below are those of a parse without the records of run sites; they bound the parse
	// with records only while the classification does not count on the records.
	if c.Class != ClassLinear || runSitesOn {
		return nil
	}
	var s satCount
	cycleSize := map[int]uint64{}
	for name, cyc := range k.an.Cycle {
		if k.reach[name] && k.an.Cyclic[name] {
			cycleSize[cyc]++
		}
	}
	// The charges of the actions are those of the rules as the grammar writes them, whose parts
	// the counts below walk: the cost view on which the classification decides keeps what a parse
	// matches, not the units that it counts.
	w := k.written()
	ch := w.deriveCharges()
	if ch.reason != "" {
		c.NoBudget = ch.reason
		return nil
	}
	// sites gives, for each callee and caller, the evaluations of the places in the body of the
	// caller that call the callee at one position, as a count of the evaluations of the body of the
	// caller there: N(s) of Lemma 10,
	// whose term A_Q are the activations of the caller's scanning sources that enclose the place.
	// levels gives the binding levels at which each rule is called, the start rule at none.
	sites := map[string]map[string]budgetCount{}
	levels := map[string]map[int]bool{k.start: {0: true}}
	called := map[string]bool{}
	// growthPlaces counts, for each left-recursion cycle, the call places of its rules, each a
	// scanning source that can start a growth of the cycle, and the entry call when the start rule
	// is on the cycle. It counts the left calls too, which start no growth.
	growthPlaces := map[int]uint64{}
	if k.an.Cyclic[k.start] {
		growthPlaces[k.an.Cycle[k.start]]++
	}
	rules := k.facts.source.Module.Rules
	for _, r := range rules {
		if r == nil || !k.reach[r.Name] {
			continue
		}
		budgetWalk(&s, r.Body, once, func(n core.Node, f budgetCount) {
			call, ok := n.(*core.Call)
			if !ok {
				return
			}
			callee := rules[call.Rule].Name
			called[callee] = true
			if k.an.Cyclic[callee] {
				growthPlaces[k.an.Cycle[callee]]++
			}
			if sites[callee] == nil {
				sites[callee] = map[string]budgetCount{}
			}
			if !budgetCallerCoverOn {
				f = once
			}
			sites[callee][r.Name] = s.plus(sites[callee][r.Name], f)
			if levels[callee] == nil {
				levels[callee] = map[int]bool{}
			}
			levels[callee][call.Level] = true
		}, func(core.ActionExpr, core.Node, budgetCount) {})
	}
	// A cycle with more than one pair of a leader and a binding level nests growths inside the
	// steps of others (Lemma 5, part 2), whose growths taken again and whose results that do not
	// include the seed the proof counts by constants it does not state; the bound is then absent.
	if budgetGrowthStepsOn {
		pairs := map[int]int{}
		for name, cyc := range k.an.Cycle {
			if k.reach[name] && k.an.Cyclic[name] && k.an.Leaders[name] {
				pairs[cyc] += max(len(levels[name]), 1)
			}
		}
		for _, n := range pairs {
			if n > 1 {
				return nil
			}
		}
	}
	// growthSteps is the steps of the growths of the leader of the cycle cyc at one position
	// (Lemma 5, part 1), for g growths there, at most one in each lookahead state, binding level
	// and combination: budgetGrowthFixedSteps and the longest committing word for each growth, and
	// the successful growth activations. These are activations of the scanning source at the call
	// that starts the growth; the derivation counts them as budgetSourceActivations at each
	// position for each call place of the cycle, as the cover of a source counts the activations
	// that memoized evaluations own. A call place is its own source and the proof bounds the
	// activations at one place, so the count sums over the places instead of counting one start
	// for each key. The proof states this count without an explicit constant, so it is derived,
	// not proved (record 079).
	growthSteps := func(cyc int, g uint64) uint64 {
		perGrowth := uint64(budgetGrowthFixedSteps)
		if budgetCommittingWordOn {
			perGrowth = s.add(perGrowth, uint64(k.committingWord))
		}
		return s.add(s.mul(perGrowth, g), s.mul(budgetSourceActivations, growthPlaces[cyc]))
	}
	// evals is the number of evaluations of the body of a rule at one position, for each
	// combination of the values of the variables. A rule that a parse without token insertion
	// memoizes, which is the parse that the bound is of, is evaluated budgetMemoEvals times for
	// each variant and binding level (Lemma 3). The leader of a left-recursion cycle is evaluated
	// once in each step of its growths: growthSteps for each position, lookahead state and binding
	// level (Lemma 5, part 1). Any other rule, the other rules of a cycle included, which are not
	// memoized, is evaluated once for each evaluation of a place that calls it, and the start rule
	// once more (Lemma 10). For a rule of a cycle other than its leader, this sum over the places
	// that call it bounds the evaluations of Lemma 5, part 3, once in each step of the leader for
	// each chain of left calls from the body of the leader to the rule through rules other than
	// leaders: each such chain is a path of places from the leader. A cycle of calls between rules
	// that are not memoized, which Lemma 10 excludes, leaves the bound absent.
	evals := map[string]uint64{}
	unmemoizedCycle, growthUnproved := false, false
	var evalsOf func(name string, active map[string]bool) uint64
	evalsOf = func(name string, active map[string]bool) uint64 {
		if v, ok := evals[name]; ok {
			return v
		}
		lv := uint64(max(len(levels[name]), 1))
		var v uint64
		switch {
		case k.an.Cyclic[name] && !budgetGrowthStepsOn:
			v = s.mul(s.mul(2, lv), s.add(1, cycleSize[k.an.Cycle[name]]))
		case k.an.Leaders[name]:
			v = growthSteps(k.an.Cycle[name], s.mul(budgetLookaheadStates, lv))
			growthUnproved = true
		case k.memoWithoutInsertion[name] && !memoCountOn:
			v = 2
		case k.memoWithoutInsertion[name]:
			v = s.mul(s.mul(budgetMemoEvals, k.variants(name, called[name])), lv)
		case active[name]:
			unmemoizedCycle = true
			return 0
		default:
			if name == k.start {
				v = 1
			}
			active[name] = true
			for caller, n := range sites[name] {
				v = s.add(v, s.at(n, evalsOf(caller, active)))
			}
			delete(active, name)
		}
		evals[name] = v
		return v
	}
	recovers := k.hasRecover()
	var total uint64
	unproved := false
	for _, r := range rules {
		if r == nil || !k.reach[r.Name] {
			continue
		}
		events, open := k.bodyEvents(&s, r, recovers, w, ch)
		unproved = unproved || open
		total = s.add(total, s.at(events, evalsOf(r.Name, map[string]bool{})))
	}
	per := s.mul(total, uint64(max(c.Combinations, 1)))
	fixed := s.add(per, budgetEntry)
	// The entry call counts the key of a start rule that the parse memoizes, as any call of it.
	if k.memoWithoutInsertion[k.start] || budgetMemberKeysOn && k.membersWithoutInsertion[k.start] {
		fixed = s.add(fixed, uint64(len(k.vars[k.start])))
	}
	if s.over || unmemoizedCycle {
		return nil
	}
	return &Budget{PerUnit: per, Fixed: fixed, Combinations: max(c.Combinations, 1), Unproved: unproved || growthUnproved}
}

// budgetSource reports whether n is a scanning source that the derivation counts by the cover of
// a source (Lemma 4): a repetition or scan without an upper bound, or the operators of an
// Operators Rule with operator parts; and whether it is a bounded scan, a repetition without an
// upper bound that the classification left out of its scanning sources, whose activations the
// cover does not bound.
func (k *classifier) budgetSource(n core.Node) (source, boundedScan bool) {
	switch x := n.(type) {
	case *core.Repeat:
		if x.Max >= 0 {
			return false, false
		}
		return true, !k.srcNodes[x]
	case *core.Scan:
		if x.Max >= 0 {
			return false, false
		}
		return true, !k.srcNodes[x]
	case *core.OperatorsRule:
		return len(x.Ops) > 0, false
	}
	return false, false
}

// variants returns the number of variants of the rule name that a parse can evaluate (Lemma 3):
// two when a rule that the start rule reaches calls it and it can have a value-free twin, which
// has no action, is not an Operators Rule, has no #stream in its body and is on no left-recursion
// cycle (Evaluations of Rules in spec/runtime/parsing.md), and one otherwise: only a call
// evaluates the twin, so the start rule that no rule calls has none.
func (k *classifier) variants(name string, called bool) uint64 {
	body := k.facts.source.Module.Rules[k.ruleIDs[name]].Body
	if !called || k.ruleAction(name) != nil || k.an.Cyclic[name] || isOperators(body) {
		return 1
	}
	stream := false
	core.Walk(body, func(n core.Node) {
		if _, ok := n.(*core.Stream); ok {
			stream = true
		}
	})
	if stream {
		return 1
	}
	return budgetVariants
}

// written returns the classifier of the rules as the grammar writes them, with what it collects
// of them (collect): k itself when it is one, and otherwise a classifier of the module of the
// grammar with the rule facts of k.
func (k *classifier) written() *classifier {
	m := k.facts.source.Module
	if k.view != nil && k.view.Module == m {
		return k
	}
	w := newClassifier(k.g, k.facts, k.start, k.control)
	w.inlineNames, w.siteSwitches = k.inlineNames, k.siteSwitches
	w.collect()
	return w
}

// hasRecover reports whether a rule that the start rule reaches holds a #recover. Only then can
// a parse record errors, so only then do the takes of recovered errors (Lemma 14) add units.
func (k *classifier) hasRecover() bool {
	found := false
	for _, r := range k.facts.source.Module.Rules {
		if r != nil && k.reach[r.Name] {
			core.Walk(r.Body, func(n core.Node) {
				if _, ok := n.(*core.Recover); ok {
					found = true
				}
			})
		}
	}
	return found
}

// bodyEvents returns the events of one evaluation of the body of r at one position, as the
// units of record 076 count them, each times its multiplicity (budgetWalk): a call and the key of
// a call that the memo answers, the advance of a terminal, a syntax error that a terminal or a
// recovery can build, the key and the suffix copies of the walks of a run site, and the charges
// ch of the actions, predicates and bindings, which the classifier w of the rules as written
// derives (budget_actions.go), with perByte position units for
// each byte of the input that they read. With recovers, the entries of recovered errors that the
// calls and the stores take count too (budgetRecoverList, budgetRecoverTake). It returns, as
// unproved, whether the body holds a count that the proof does not bound by a stated constant
// (Budget.Unproved): a bounded scan, a repetition whose walks keep records, any scanning source
// when r calls no rule and is not memoized at its calls (Lemma 4, Cover of a source, which leaves
// out the iterations of the walks of a site that keeps records), or an action, predicate or
// binding whose charge grows with the input (Lemma 6).
func (k *classifier) bodyEvents(s *satCount, r *core.Rule, recovers bool, w *classifier, ch *actionCharges) (events budgetCount, unproved bool) {
	var total budgetCount
	addTimes := func(units uint64, f budgetCount) { total = s.plus(total, s.scale(units, f)) }
	rules := k.facts.source.Module.Rules
	sites := k.compilerSites()
	visit := func(n core.Node, f budgetCount) {
		switch n.(type) {
		case *core.Repeat, *core.Scan, *core.OperatorsRule:
			// The cover of a source is conditional on step 1 of Open Steps where the proof states
			// it, and has no stated constant elsewhere (record 079), so every count that takes it
			// is unproved.
			if source, boundedScan := k.budgetSource(n); source || boundedScan {
				unproved = true
			}
		}
		// The cover of a source leaves out the iterations of the walks of a site that keeps
		// records, which Lemma 17 counts without a stated constant, and what lies inside those
		// iterations, for which the count of Lemma 4 is not shown.
		if x, ok := n.(*core.Repeat); ok && (sites.Run[x] != 0 || sites.Scan[x] != 0 || sites.Skip[x] != 0) {
			unproved = true
		}
		switch x := n.(type) {
		case *core.Call:
			name := rules[x.Rule].Name
			units := uint64(1)
			// A rule of a cycle other than its leader is memoized at the calls outside the growths
			// of its cycle, where the parse counts its key. The key is counted at every call of
			// such a rule, the left calls inside a growth included, which count none.
			if k.memoWithoutInsertion[name] || budgetMemberKeysOn && k.membersWithoutInsertion[name] {
				units += uint64(len(k.vars[name]))
			}
			if recovers {
				units += budgetRecoverList
			}
			addTimes(units, f)
		case *core.Nest:
			// An inlined call counts as the call it stands for.
			addTimes(1, f)
		case *core.Recover:
			addTimes(budgetRecoverError, f)
		case *core.Lit:
			// A literal advances its bytes and builds a syntax error when it fails; the empty
			// literal matches everywhere and does neither.
			if len(x.Text) > 0 {
				addTimes(uint64(len(x.Text))+1, f)
			}
		case *core.ClassNode, *core.Any:
			addTimes(budgetClassWidth+1, f)
		case *core.Scan:
			if x.Max != 1 {
				f = s.times(repeatIterations(x.Max), f)
			}
			addTimes(budgetClassWidth+1, f)
		case *core.ClassRun:
			addTimes(s.mul(uint64(len(x.Classes)), budgetClassWidth+1), f)
		case *core.Repeat:
			// The charge of each iteration of the actions that read the list of the repetition
			// counts as a part of its body. The iterations of a repetition without an upper bound
			// grow with the input, which Lemma 6 bounds without a stated constant.
			if i := ch.it[x]; i > 0 {
				it := f
				if x.Max != 1 {
					it = s.times(repeatIterations(x.Max), f)
				}
				addTimes(i, it)
				if x.Max < 0 {
					unproved = true
				}
			}
			if site := sites.Run[x]; site != 0 && budgetRunSitesOn {
				iterations := s.times(budgetActivations, f)
				// A walk counts its key once when it starts, or at each lookup when its element binds
				// a variable of the key: at most once more for each iteration. The Linear class has no
				// string variable, so a key counts 1 for each variable.
				if key, ok := sites.RunKeys[site]; ok && len(key.Vars) > 0 {
					addTimes(uint64(len(key.Vars)), f)
					if len(key.Bind) > 0 {
						addTimes(uint64(len(key.Vars)), iterations)
					}
				}
				// A walk that takes a record copies the recorded suffix, at most one element for each
				// iteration that it takes from the record instead of evaluating it. The classification
				// does not count on the records (runSitesOn), so the iterations counted here are
				// those of the parse without records, which include the ones a copy replaces.
				addTimes(budgetRunSuffixCopy, iterations)
			}
		case *core.OperatorsRule:
			if recovers {
				for _, l := range x.Lines() {
					body, _ := lineEvals(x, l)
					addTimes(budgetRecoverTake, s.times(body, f))
				}
			}
		}
	}
	// The charge of an expression is k + a * u + the sum of i * it over the repetitions of the rule
	// (budget_actions.go). k counts at the place of the expression, as any other part: it holds the
	// bytes that the grammar bounds, which each evaluation reads again (the local cost of Lemma
	// 6). u, the read input, is the input of the scanning sources that the expression examines,
	// so a counts for each activation of a source at the place, budgetActivations for each
	// evaluation of the place; a holds the bytes of an activation. The proof bounds the read
	// input and the iterations by a constant that it does not state (Lemma 6), in whatever rule
	// the expression stands, so a bound with such a term is conditional on the count taken here;
	// a charge that is a constant has no such term.
	action := func(t core.ActionExpr, _ core.Node, f budgetCount) {
		c, ok := ch.expr[t]
		if !ok {
			return
		}
		addTimes(c.k, f)
		if c.a > 0 {
			unproved = true
			addTimes(c.a, s.times(budgetActivations, f))
		}
	}
	budgetWalk(s, r.Body, once, visit, action)
	if a := w.ruleAction(r.Name); a != nil {
		action(a, r.Body, once)
	}
	if recovers {
		addTimes(budgetRecoverTake, once)
	}
	// Each evaluation of the body of a leader is a step of one of its growths.
	if k.an.Leaders[r.Name] {
		addTimes(budgetGrowthStep, once)
	}
	return total, unproved
}
