package complexity

import (
	"fmt"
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
)

// memoCountOn says whether the evaluations of a memoized rule count as Lemma 3 counts them: three
// for each variant and binding level. The variable is a test hook: off is the mutant that counts
// two, as the record first did (TestBudgetMemoWitness).
var memoCountOn = true

// keyBytesOn says whether a key counts the bytes of the strings in it. The variable is a test hook: off
// is the mutant that counts one unit for each variable and no byte (TestBudgetKeyWitness).
var keyBytesOn = true

// writtenBodiesOn says whether the budget counts the events of the rules as the grammar writes them. The
// variable is a test hook: off is the mutant that counts those of the cost view (TestBudgetWrittenWitness).
var writtenBodiesOn = true

// budget returns the bound of the grammar from the start rule, or nil when it is not derived: for a
// grammar that is not of the class Linear (the other classes depend on what no constant of the grammar
// gives), or when a count passes what a counter holds.
//
// The class comes from the cost view, but the events are those of the rules as written, which the parser
// runs. The view drops work that the parser does: it factors a call that begins several alternatives
// into one, while the parser makes the call, and counts its key, for every alternative that it tries.
func (k *classifier) budget(c *Complexity) *Budget {
	if c.Class != ClassLinear {
		return nil
	}
	if !writtenBodiesOn {
		return k.deriveBudget(c)
	}
	w := newClassifier(k.g, k.facts, k.start, k.control)
	w.inlineNames, w.siteSwitches = k.inlineNames, k.siteSwitches
	w.collect()
	return w.deriveBudget(c)
}

// deriveBudget derives the bound for the class Linear from the bodies of the rules of k (budget).
func (k *classifier) deriveBudget(c *Complexity) *Budget {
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
	keys, reason := k.keyCharges(ch)
	if reason != "" {
		c.NoBudget = reason
		return nil
	}
	// The charge of the actions of a rule for each byte of read input counts for each evaluation
	// of the rule at a position, twice for the cover of a copy (Lemma 6 through Lemma 4), and W
	// times for the bytes of a position unit.
	perByte := mul(budgetCover, k.classWidth())
	recovers := k.hasRecover()
	var total uint64
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		events := add(add(k.bodyEvents(r, recovers, ch, keys), k.walkKeyEvents(r, keys)), mul(perByte, ch.a[r.Name]))
		total = add(total, mul(evalsOf(r.Name, map[string]bool{}), events))
	}
	if over {
		return nil
	}
	per := mul(total, uint64(max(c.Combinations, 1)))
	if over {
		return nil
	}
	fixed := add(per, add(budgetEntry, keys.call(k.start)))
	if over {
		return nil
	}
	return &Budget{PerUnit: per, Fixed: fixed, Combinations: max(c.Combinations, 1)}
}

// keyCharges is what the keys of the calls and of the walks of run sites count: one unit for each variable
// of the key and one for each byte of each string among their values.
type keyCharges struct {
	k *classifier
	// units is the units of each variable in a key: 1, and for a string the size of the largest value
	// that the variable can hold.
	units map[string]uint64
}

// keyCharges returns the charges of the keys, or why there are none: a string variable holds a value with no
// size. In the class Linear every binding of a string variable binds a constant expression, so the
// largest of its initial value and of the values bound to it is a constant of the grammar.
func (k *classifier) keyCharges(ch *actionCharges) (keyCharges, string) {
	keys := keyCharges{k: k, units: map[string]uint64{}}
	for _, v := range k.g.Vars() {
		keys.units[v.Name] = 1
		if init, ok := initExpr(v); ok && keyBytesOn && k.varType[v.Name] == "string" {
			if c, ok := init.(*core.Const); ok {
				if s, ok := c.Value.(string); ok {
					keys.units[v.Name] = 1 + uint64(len(s))
				}
			}
		}
	}
	if !keyBytesOn {
		return keys, ""
	}
	for _, b := range k.binds {
		if k.varType[b.n.Var] != "string" {
			continue
		}
		v, _ := k.evalAction(ch, b.n.Action, &actionEnv{rule: b.rule})
		if !v.size.isConst() {
			return keys, fmt.Sprintf("the variable %s, which %s in rule %s sets, holds a string with no constant size",
				b.n.Var, k.showAction(b.n.Action), b.rule)
		}
		keys.units[b.n.Var] = max(keys.units[b.n.Var], sat(1, v.size.k))
	}
	return keys, ""
}

// of returns the units of a key of the variables vars.
func (c keyCharges) of(vars []string) uint64 {
	var n uint64
	for _, v := range vars {
		n = sat(n, c.units[v])
	}
	return n
}

// call returns the units of the key of a call of the rule name, 0 for a transient rule, whose calls
// count none. Every other rule is memoized in some parse from scratch, a member of a left-recursion
// cycle outside the growths of its cycle.
func (c keyCharges) call(name string) uint64 {
	if !c.k.memo[name] && c.k.facts.source.Facts.Rules[c.k.ruleIDs[name]].Transient {
		return 0
	}
	return c.of(c.k.vars[name])
}

// walkKeyEvents returns the units of the keys of the walks of run sites in one evaluation of the body of
// r. A walk whose element binds no variable of the key counts the key when it starts; any other counts it
// at each lookup, one more than its iterations. The iterations cover each position budgetCover times, and
// what an enclosing repetition holds counts once more for it, as in bodyEvents. The sites are those that
// the compiler numbers, whose nodes the body as written holds, and not always that of the cost view.
func (k *classifier) walkKeyEvents(r *core.Rule, keys keyCharges) uint64 {
	sites := k.compilerSites()
	// lookup is the units of the key at each iteration, and walk those of a walk and one cover of its
	// iterations.
	lookup := func(rep *core.Repeat) uint64 {
		if key := sites.RunKeys[sites.Run[rep]]; len(key.Bind) > 0 {
			return keys.of(key.Vars)
		}
		return 0
	}
	walk := func(n core.Node) uint64 {
		rep, ok := n.(*core.Repeat)
		if !ok {
			return 0
		}
		return sat(keys.of(sites.RunKeys[sites.Run[rep]].Vars), lookup(rep))
	}
	var total uint64
	core.Walk(r.Body, func(n core.Node) {
		total = sat(total, walk(n))
		if rep, ok := n.(*core.Repeat); ok && rep.Max != 1 {
			inner := lookup(rep)
			core.Walk(rep.Body, func(y core.Node) { inner = sat(inner, walk(y)) })
			for range budgetCover - 1 {
				total = sat(total, inner)
			}
		}
	})
	return total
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
// units of record 076 count them: a call and its key (keys), the
// advance of a terminal, a syntax error that a terminal or a recovery can build, a capture, and
// the constant charges of ch: of the actions of the rule, of each predicate and binding, and of
// each iteration of a repetition whose list an action reads, which counts as a part of its body.
// The charge for each byte of read input is not among them (deriveBudget). With recovers, the entries of recovered errors
// that the calls and the stores take count too (budgetRecoverList, budgetRecoverTake). The events
// inside a repetition happen once for each iteration, and the iterations cover each position
// budgetCover times (Lemma 4), so they count budgetCover times, once more for each enclosing
// repetition.
func (k *classifier) bodyEvents(r *core.Rule, recovers bool, ch *actionCharges, keys keyCharges) uint64 {
	var total uint64
	var node func(n core.Node) uint64
	node = func(n core.Node) uint64 {
		switch x := n.(type) {
		case *core.Call:
			units := sat(1, keys.call(k.rules[x.Rule].Name))
			if recovers {
				units = sat(units, budgetRecoverList)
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
