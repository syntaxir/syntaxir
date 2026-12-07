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
	// budgetGrowths is the growths of a leader at one position, binding level and combination,
	// outside contexts of growths: one in each lookahead state, as a growth stores its result
	// (Lemma 5).
	budgetGrowths = 2
	// budgetCover is the cover constant of a scanning source: the activations of one scanning
	// source, for each evaluation of the body that holds it, number at most budgetCover for each
	// position of the input (Lemmas 4 and 13: the spans of the iterations of a repetition overlap
	// only at their ends, so each position lies in at most two of them). The derivation counts
	// the iterations of a repetition, the activations of the operators of an Operators Rule and
	// the units of the input that an action reads by it, each budgetCover times for each position
	// and evaluation, and once more for each scanning source that encloses it. It is the constant
	// of the cover of Lemmas 4, 5 and 13 that the proof is to make explicit.
	budgetCover = 2
	// budgetOperatorTries is the tries of an Operators Rule in one activation of its operators:
	// the tries at one position, a try and at most two tries at its position inside it (Lemma 4,
	// Tries at one position).
	budgetOperatorTries = 3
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
)

// The evaluations of the parts of an Operators Rule in one evaluation of its body at one position
// (Lemma 4, Operators Rules). The tries are budgetOperatorTries for each activation of the
// operators, and the activations budgetCover for each position. Every level other than the top
// level is the right operand of a try, so the levels are one more than the tries. A level evaluates
// its head once: the `skip`, each prefix part and the operands up to the first that matches; and it
// makes a round for each of its tries and a last round, each of which evaluates the `skip` and each
// infix and postfix part. A try applies at most one operator, whose action is evaluated once; the
// operand that a head matches evaluates the action of its line once.
const (
	budgetOperatorTriesPerPosition = budgetOperatorTries * budgetCover
	// budgetOperatorHeads is the heads, one for each level: one more than the tries.
	budgetOperatorHeads = 1 + budgetOperatorTriesPerPosition
	// budgetOperatorRounds is the rounds: one for each try and a last round for each level.
	budgetOperatorRounds = budgetOperatorTriesPerPosition + budgetOperatorHeads
	// budgetOperatorSkips is the evaluations of the `skip`: one in each head and in each round.
	budgetOperatorSkips = budgetOperatorHeads + budgetOperatorRounds
)

// lineEvals returns the evaluations of the line l of the Operators Rule o in one evaluation of its
// body at one position, and those of the action of the line.
func lineEvals(o *core.OperatorsRule, l *core.OpLine) (body, action uint64) {
	if !budgetOperatorActivationsOn {
		return 1, 1
	}
	if l == o.Skip {
		return budgetOperatorSkips, 0
	}
	for _, op := range o.Ops {
		if op.Line != l {
			continue
		}
		if op.Kind == "prefix" {
			return budgetOperatorHeads, budgetOperatorTriesPerPosition
		}
		return budgetOperatorRounds, budgetOperatorTriesPerPosition
	}
	return budgetOperatorHeads, budgetOperatorHeads
}

// The switches of the derivation, each on by default. Each variable is a test hook, whose off
// setting is the derivation that leaves the count out:
// budgetOperatorActivationsOn counts the parts of an Operators Rule for each activation of its
// operators (lineEvals) and off once for each evaluation of the body; budgetVariantsOn counts the
// evaluations of a memoized rule for each variant and binding level (Lemma 3) and off two in all;
// budgetCallerCoverOn counts a place that calls a rule that is not memoized as often as the body
// of the caller evaluates it, its scanning sources included (Lemma 10), and off once;
// budgetValuesOn counts the units of the values that actions build by their sizes
// (budget_values.go), and off 1 for each evaluation of an action; budgetRunSitesOn counts the keys
// and the suffix copies of the walks of run sites, and off nothing for them; budgetStreamTextOn
// counts a text in a grammar with #stream by the length of its result, and off nothing.
var (
	budgetOperatorActivationsOn = true
	budgetVariantsOn            = true
	budgetCallerCoverOn         = true
	budgetValuesOn              = true
	budgetRunSitesOn            = true
	budgetStreamTextOn          = true
)

// sat is arithmetic on counts that saturates at the largest count and records that it did: a count
// that passes what a counter holds makes the bound absent, not wrong.
type sat struct{ over bool }

func (s *sat) add(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		s.over = true
		return math.MaxUint64
	}
	return a + b
}

func (s *sat) mul(a, b uint64) uint64 {
	if a != 0 && b > math.MaxUint64/a {
		s.over = true
		return math.MaxUint64
	}
	return a * b
}

// budgetWalk calls visit for each node of the body n of a rule with its multiplicity f: the number
// of times it is evaluated, at most, for one evaluation of the body at one position (Lemma 1
// outside the scanning sources, and the cover of Lemma 4 inside them). The parts of a repetition
// other than an option count budgetCover times those of the repetition, and the lines of an
// Operators Rule as lineEvals gives. action is called for each action expression that the body
// evaluates, of a predicate, a binding or a line, with its multiplicity and its place: the predicate
// or binding, or the body of the line.
func budgetWalk(s *sat, n core.Node, f uint64, visit func(core.Node, uint64), action func(core.ActionExpr, core.Node, uint64)) {
	if n == nil {
		return
	}
	visit(n, f)
	switch x := n.(type) {
	case *core.OperatorsRule:
		for _, l := range x.Lines() {
			body, act := lineEvals(x, l)
			budgetWalk(s, l.Body, s.mul(f, body), visit, action)
			if l.Action != nil {
				action(l.Action, l.Body, s.mul(f, act))
			}
		}
		return
	case *core.Repeat:
		if x.Max != 1 {
			budgetWalk(s, x.Body, s.mul(f, budgetCover), visit, action)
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
	var s sat
	cycleSize := map[int]uint64{}
	for name, cyc := range k.an.Cycle {
		if k.reach[name] && k.an.Cyclic[name] {
			cycleSize[cyc]++
		}
	}
	// sites gives, for each callee and caller, the evaluations of the places in the body of the
	// caller that call the callee, for one evaluation of the body at one position: N(s) of Lemma 10,
	// whose term A_Q are the activations of the caller's scanning sources that enclose the place.
	// levels gives the binding levels at which each rule is called, the start rule at none.
	sites := map[string]map[string]uint64{}
	levels := map[string]map[int]bool{k.start: {0: true}}
	rules := k.facts.source.Module.Rules
	for _, r := range rules {
		if r == nil || !k.reach[r.Name] {
			continue
		}
		budgetWalk(&s, r.Body, 1, func(n core.Node, f uint64) {
			call, ok := n.(*core.Call)
			if !ok {
				return
			}
			callee := rules[call.Rule].Name
			if sites[callee] == nil {
				sites[callee] = map[string]uint64{}
			}
			if !budgetCallerCoverOn {
				f = 1
			}
			sites[callee][r.Name] = s.add(sites[callee][r.Name], f)
			if levels[callee] == nil {
				levels[callee] = map[int]bool{}
			}
			levels[callee][call.Level] = true
		}, func(core.ActionExpr, core.Node, uint64) {})
	}
	// evals is the number of evaluations of the body of a rule at one position, for each
	// combination of the values of the variables. A rule that a parse without token insertion
	// memoizes, which is the parse that the bound is of, is evaluated budgetMemoEvals times for
	// each variant and binding level (Lemma 3). A rule of a left-recursion cycle is
	// evaluated in the steps of the growths of its cycle: budgetGrowths growths for each binding
	// level, with a step for each rule of the cycle and one more (Lemma 5). Any other rule is
	// evaluated once for each evaluation of a place that calls it, and the start rule once more
	// (Lemma 10). A cycle of calls between rules that are not memoized, which Lemma 10 excludes,
	// leaves the bound absent.
	evals := map[string]uint64{}
	unmemoizedCycle := false
	var evalsOf func(name string, active map[string]bool) uint64
	evalsOf = func(name string, active map[string]bool) uint64 {
		if v, ok := evals[name]; ok {
			return v
		}
		lv := uint64(max(len(levels[name]), 1))
		var v uint64
		switch {
		case k.an.Cyclic[name]:
			v = s.mul(s.mul(budgetGrowths, lv), s.add(1, cycleSize[k.an.Cycle[name]]))
		case k.memoWithoutInsertion[name] && !budgetVariantsOn:
			v = 2
		case k.memoWithoutInsertion[name]:
			v = s.mul(s.mul(budgetMemoEvals, k.variants(name)), lv)
		case active[name]:
			unmemoizedCycle = true
			return 0
		default:
			if name == k.start {
				v = 1
			}
			active[name] = true
			for caller, n := range sites[name] {
				v = s.add(v, s.mul(n, evalsOf(caller, active)))
			}
			delete(active, name)
		}
		evals[name] = v
		return v
	}
	recovers := k.hasRecover()
	var total uint64
	bounded := true
	for _, r := range rules {
		if r == nil || !k.reach[r.Name] {
			continue
		}
		events, ok := k.bodyEvents(&s, r, recovers)
		bounded = bounded && ok
		total = s.add(total, s.mul(evalsOf(r.Name, map[string]bool{}), events))
	}
	per := s.mul(total, uint64(max(c.Combinations, 1)))
	fixed := s.add(per, budgetEntry)
	if s.over || unmemoizedCycle || !bounded {
		return nil
	}
	return &Budget{PerUnit: per, Fixed: fixed, Combinations: max(c.Combinations, 1)}
}

// variants returns the number of variants of the rule name that a parse can evaluate (Lemma 3):
// two when the rule can have a value-free twin, which has no action, is not an Operators Rule, has
// no #stream in its body and is on no left-recursion cycle (Evaluations of Rules in
// spec/runtime/parsing.md), and one otherwise.
func (k *classifier) variants(name string) uint64 {
	body := k.facts.source.Module.Rules[k.ruleIDs[name]].Body
	if k.ruleAction(name) != nil || k.an.Cyclic[name] || isOperators(body) {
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
	return 2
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
// recovery can build, the key and the suffix copies of the walks of a run site, and the units of the
// values that the actions, predicates and bindings build and of the operations on values that they
// make (budget_values.go). With recovers, the entries of recovered errors that the calls and the
// stores take count too (budgetRecoverList, budgetRecoverTake). It returns false when an action has
// no bound.
func (k *classifier) bodyEvents(s *sat, r *core.Rule, recovers bool) (uint64, bool) {
	var total uint64
	bounded := true
	addTimes := func(units, f uint64) { total = s.add(total, s.mul(units, f)) }
	rules := k.facts.source.Module.Rules
	sites := k.compilerSites()
	visit := func(n core.Node, f uint64) {
		switch x := n.(type) {
		case *core.Call:
			name := rules[x.Rule].Name
			units := uint64(1)
			if k.memoWithoutInsertion[name] {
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
			units := uint64(budgetClassWidth + 1)
			if x.Max != 1 {
				units = s.mul(units, budgetCover)
			}
			addTimes(units, f)
		case *core.ClassRun:
			addTimes(s.mul(uint64(len(x.Classes)), budgetClassWidth+1), f)
		case *core.Repeat:
			if site := sites.Run[x]; site != 0 && budgetRunSitesOn {
				iterations := s.mul(f, budgetCover)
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
					addTimes(budgetRecoverTake, s.mul(f, body))
				}
			}
		}
	}
	action := func(t core.ActionExpr, place core.Node, f uint64) {
		units, ok := k.actionCost(t, r, place)
		if !ok && budgetValuesOn {
			bounded = false
		}
		if !budgetValuesOn {
			units = 1
		}
		addTimes(units, f)
	}
	budgetWalk(s, r.Body, 1, visit, action)
	if a := r.Finish.Action; r.Finish.Kind == core.FinishAction && a != nil {
		action(a, r.Body, 1)
	}
	if recovers {
		addTimes(budgetRecoverTake, 1)
	}
	return total, bounded
}
