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
	// budgetMemoEvals is the evaluations of one variant of a memoized rule at one position and
	// binding level, outside growths, for each combination of the variables (Lemma 3: at most
	// three, the first of which may leave no result). A rule with a value-free twin has two
	// variants, each evaluated as often (budgetVariants).
	budgetMemoEvals = 3
	// budgetVariants is the variants of a rule that has a value-free twin: the rule and its twin,
	// which have memo entries of their own (Lemma 3).
	budgetVariants = 2
	// budgetCover is the times that the iterations of one repetition cover each position of
	// the input (Lemma 4: the spans of a scanning construct overlap only at their ends, so each
	// position lies in at most two of them).
	budgetCover = 2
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
	// stores at each of its attempts, so it counts as one more.
	budgetRecoverTake = 1
	// budgetThresholdKeys is the times that a call of a threshold rule counts its key at most: at the
	// lookup, where the start of the call is marked, and at the store of a long evaluation (Evaluations
	// of Rules in spec/runtime/parsing.md).
	budgetThresholdKeys = 2
)

// memoCountOn says whether the evaluations of a memoized rule count as Lemma 3 counts them: three
// for each variant and binding level. The variable is a test hook: off is the mutant that counts
// two, as the record first did (TestBudgetMemoWitness).
var memoCountOn = true

// thresholdKeysOn says whether the keys of the threshold rules count. The variable is a test hook: off
// is the mutant that counts the keys of the memoized rules only (TestBudgetThresholdKeyWitness).
var thresholdKeysOn = true

// deriveBudget returns the bound of the grammar from the start rule, or nil when it is not
// derived: for a grammar that is not of the class Linear (the other classes depend on what no
// constant of the grammar gives), or when a count passes what a counter holds.
func (k *classifier) deriveBudget(c *Complexity) *Budget {
	if c.Class != ClassLinear {
		return nil
	}
	cycleSize := map[int]uint64{}
	for name, cyc := range k.an.Cycle {
		if k.reach[name] && k.an.Cyclic[name] {
			cycleSize[cyc]++
		}
	}
	sites := map[string]map[string]uint64{} // the call sites of a callee, by caller
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		core.Walk(r.Body, func(n core.Node) {
			if c, ok := n.(*core.Call); ok {
				callee := k.rules[c.Rule].Name
				if sites[callee] == nil {
					sites[callee] = map[string]uint64{}
				}
				sites[callee][r.Name]++
			}
		})
	}
	over := false
	add := func(a, b uint64) uint64 {
		if a > math.MaxUint64-b {
			over = true
			return math.MaxUint64
		}
		return a + b
	}
	mul := func(a, b uint64) uint64 {
		if a != 0 && b > math.MaxUint64/a {
			over = true
			return math.MaxUint64
		}
		return a * b
	}
	// evals is the number of evaluations of the body of a rule at one position, for each
	// combination of the variables. A rule that the memo answers, the start rule and a rule of a
	// left-recursion cycle is evaluated at most budgetMemoEvals times for each variant and each
	// binding level of its calls (Lemma 3), and a rule of a cycle also once for each growth step
	// of each rule of the cycle (Lemma 5). Any other rule is evaluated as often as the call sites
	// of its callers evaluate it (Lemma 10).
	levels := k.callLevels()
	evals := map[string]uint64{}
	var evalsOf func(name string, active map[string]bool) uint64
	evalsOf = func(name string, active map[string]bool) uint64 {
		if v, ok := evals[name]; ok {
			return v
		}
		var v uint64
		switch {
		case k.an.Cyclic[name] && !memoCountOn:
			v = mul(2, add(1, cycleSize[k.an.Cycle[name]]))
		case k.an.Cyclic[name]:
			v = mul(mul(budgetMemoEvals, max(levels[name], 1)), add(1, cycleSize[k.an.Cycle[name]]))
		case (k.memo[name] || name == k.start || active[name]) && !memoCountOn:
			v = 2
		case k.memo[name] || name == k.start || active[name]:
			v = mul(mul(budgetMemoEvals, k.variants(name, sites)), max(levels[name], 1))
		default:
			active[name] = true
			for caller, n := range sites[name] {
				v = add(v, mul(n, evalsOf(caller, active)))
			}
			delete(active, name)
		}
		evals[name] = v
		return v
	}
	ch := k.deriveCharges()
	if ch.reason != "" {
		c.NoBudget = ch.reason
		return nil
	}
	// The charge of the actions of a rule for each byte of read input counts for each evaluation
	// of the rule at a position, twice for the cover of a copy (Lemma 6 through Lemma 4), and W
	// times for the bytes of a position unit.
	perByte := mul(budgetCover, k.classWidth())
	recovers := k.hasRecover()
	thresholds := k.thresholdRules()
	var total uint64
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		events := add(k.bodyEvents(r, recovers, thresholds, ch), mul(perByte, ch.a[r.Name]))
		total = add(total, mul(evalsOf(r.Name, map[string]bool{}), events))
	}
	if over {
		return nil
	}
	per := mul(total, uint64(max(c.Combinations, 1)))
	if over {
		return nil
	}
	return &Budget{PerUnit: per, Fixed: add(per, budgetEntry), Combinations: max(c.Combinations, 1)}
}

// callLevels returns, for each rule, the number of distinct binding levels of the calls of it that
// the rules the start rule reaches make, a call without a level counting as one level and the entry
// call of the start rule as a call without one. The memo keys an evaluation by the level of the call
// that makes it (Lemma 3), which the call names in the grammar, so the keys of a rule carry only
// the levels of its calls: fewer than the levels of the whole grammar that Lemma 3 counts.
func (k *classifier) callLevels() map[string]uint64 {
	seen := map[string]map[int]bool{k.start: {0: true}}
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		core.Walk(r.Body, func(n core.Node) {
			if c, ok := n.(*core.Call); ok {
				callee := k.rules[c.Rule].Name
				if seen[callee] == nil {
					seen[callee] = map[int]bool{}
				}
				seen[callee][c.Level] = true
			}
		})
	}
	out := map[string]uint64{}
	for name, ls := range seen {
		out[name] = uint64(len(ls))
	}
	return out
}

// variants returns the variants of the rule name that the memo keys apart: two when a rule that
// the start rule reaches calls it and it can have a value-free twin (it has no action, is not an
// Operators Rule, has no #stream in its body and is on no left-recursion cycle; Evaluations of
// Rules in spec/runtime/parsing.md), and one otherwise: only a call evaluates the twin.
func (k *classifier) variants(name string, sites map[string]map[string]uint64) uint64 {
	r := k.byName[name]
	if r == nil || len(sites[name]) == 0 || k.ruleAction(name) != nil || isOperators(r.Body) || k.an.Cyclic[name] {
		return 1
	}
	stream := false
	core.Walk(r.Body, func(n core.Node) {
		if _, ok := n.(*core.Stream); ok {
			stream = true
		}
	})
	if stream {
		return 1
	}
	return budgetVariants
}

// hasRecover reports whether a rule that the start rule reaches holds a #recover. Only then can
// a parse record errors, so only then do the takes of recovered errors (Lemma 14) add units.
func (k *classifier) hasRecover() bool {
	found := false
	for _, r := range k.rules {
		if k.reach[r.Name] {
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
// units of record 076 count them: a call and the key of a call that the memo answers or of a rule in
// thresholds, the threshold rules by ID, the advance of a terminal, a syntax error that a terminal
// or a recovery can build, a capture, and the constant charges of ch: of the actions of the rule,
// of each predicate and binding, and of each iteration of a repetition whose list an action reads,
// which counts as a part of its body. The charge for each byte of read input is not among them
// (deriveBudget). With recovers, the entries of recovered errors that the calls and the stores take
// count too (budgetRecoverList, budgetRecoverTake). The events inside a repetition happen once for
// each iteration, and the iterations cover each position budgetCover times (Lemma 4), so they count
// budgetCover times, once more for each enclosing repetition.
func (k *classifier) bodyEvents(r *core.Rule, recovers bool, thresholds []bool, ch *actionCharges) uint64 {
	var total uint64
	var node func(n core.Node) uint64
	node = func(n core.Node) uint64 {
		switch x := n.(type) {
		case *core.Call:
			name := k.rules[x.Rule].Name
			units := uint64(1)
			if k.memo[name] {
				units += uint64(len(k.vars[name]))
			} else if thresholdKeysOn && thresholds[x.Rule] {
				units += budgetThresholdKeys * uint64(len(k.vars[name]))
			}
			if recovers {
				units += budgetRecoverList
			}
			return units
		case *core.Recover:
			return budgetRecoverError
		case *core.OperatorsRule:
			if recovers {
				return budgetRecoverTake * uint64(len(x.Lines()))
			}
		case *core.Lit:
			return uint64(len(x.Text)) + 1
		case *core.ClassNode, *core.Any:
			return budgetClassWidth + 1
		case *core.Capture:
			return 1
		case *core.Pred, *core.BindNode:
			return sat(1, ch.at[n])
		case *core.Repeat:
			// The charge of each iteration of the actions that read its list.
			return ch.it[x]
		}
		return 0
	}
	core.Walk(r.Body, func(n core.Node) {
		total = sat(total, node(n))
		if rep, ok := n.(*core.Repeat); ok && !(rep.Max == 1) {
			inner := ch.it[rep]
			core.Walk(rep.Body, func(y core.Node) { inner = sat(inner, node(y)) })
			for range budgetCover - 1 {
				total = sat(total, inner)
			}
		}
	})
	total = sat(total, ch.k[r.Name])
	if recovers {
		total = sat(total, budgetRecoverTake)
	}
	return total
}
