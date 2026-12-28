package complexity

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// This file is the exclusion analysis over symbols, which the classifier uses as a cost argument:
// it shows that a unit and a continuation that evaluate the same symbols from one position part at
// a symbol that at most one of them can pass. With the strict conditions, the continuation then
// evaluates again only symbols that are cheap (excl.cheap) before it parts, so the classifier
// accepts the unit as committing (decidedUnitsOn), and a declared linear mode could treat a choice
// whose alternatives part this way as decided. The analysis changes no parser and inserts no cut.

// cutPrefixesOn makes the classifier treat an alternative whose top-level sequence has a #cut
// after items that can fail as a unit of those items alone: when the alternative fails after the
// cut, the choice fails and its later alternatives do not run.
var cutPrefixesOn bool

// decidedUnitsOn makes the classifier accept as committing a unit that the strict exclusion
// analysis decides against each continuation within decidedUnitsK symbols. It is on by default;
// the variable is a test hook.
var (
	decidedUnitsOn = true
	decidedUnitsK  = 3
)

// pnotSourceOn makes the strict analysis refuse a unit whose negative lookahead reaches a scanning
// source, whether the lookahead decides against the continuation or is only passed before the
// unit parts. It is on by default; the variable is a test hook, whose off setting is the
// classifier that took the scan of such a lookahead as cheap.
var pnotSourceOn = true

// pandSourceOn makes the strict analysis refuse a unit whose positive lookahead reaches a scanning
// source and is only passed before the unit parts. It is on by default; the variable is a test
// hook, whose off setting is the classifier that took the scan of such a lookahead as cheap.
var pandSourceOn = true

// The strict analysis requires that a lookahead which only the continuation evaluates contains no
// scanning source (sourceFree), at five places: a lookahead skipped on the way to the next match
// (skipFreshOn), a positive lookahead of the continuation that the unit's disjoint lookahead
// decides against (andFreshOn), the alternatives before the match of a negative lookahead of the
// continuation (beforeFreshOn), and a negative or positive lookahead of the continuation that the
// walk passes (qnotFreshOn, qandFreshOn). They are on by default; the variables are test hooks,
// whose off setting is the classifier that took such a lookahead as cheap.
var skipFreshOn, andFreshOn, beforeFreshOn, qnotFreshOn, qandFreshOn = true, true, true, true, true

// freshMemoOn makes sourceFree refuse a call that reaches a scanning source even when the parse
// memoizes its rule at the call. It is on by default; the variable is a test hook, whose off
// setting is the classifier that took such a call as a constant, and called linear a grammar whose
// nested units each leave such a lookahead to scan from a position of its own.
var freshMemoOn = true

// deadPathsOn makes the strict analysis keep the paths that reach a part that no evaluation passes
// (symDead) and refuse to count as decisive a symbol at which neither side can go on. It is on by
// default; the variable is a test hook, whose off setting is the analysis that let a unit that never
// succeeds decide every continuation for want of paths.
var deadPathsOn = true

// emptyUndecidedOn makes unitDecided decide nothing when the unit, or a path of a continuation,
// has no path in the strict analysis: with no pair of paths to compare, the comparison would pass
// without having parted anything. The analysis keeps a path for every part, a part that no
// evaluation passes included (deadPathsOn), so the case arises only when a hook removes such paths;
// the check keeps the decision from resting on that. It is on by default; the variable is a test
// hook.
var emptyUndecidedOn = true

// copyStopsOn makes a path of the strict analysis end at a copying operation that is a scanning
// source and that the path would otherwise pass over: a predicate or a binding that holds one,
// and the action at the end of a rule body that has one (an inline action is the action of a
// hidden rule), where a path leaves the body or a call is expanded into it. The copy can examine
// as much input as the path has consumed, which neither side's alike symbols bound. It is on by
// default; the variable is a test hook, whose off setting is the analysis that passed over such a
// copy as over any predicate.
var copyStopsOn = true

const (
	exclPaths  = 256 // the most paths of an expression that the analysis enumerates
	exclInline = 6   // the most rule bodies that the analysis expands for one pair of paths
	exclFollow = 6   // the most rule and operand ends through which a continuation is followed
	exclLen    = 12  // the most symbols of a continuation path
	// exclBudget is the most steps of the comparison for one unit against its continuations, or
	// for one alternative against the later ones: a step is a symbol examined or a path of an
	// expansion. The limits above bound the paths and their length, but not the product of the
	// expansions on both sides, which grows as a power of the number of alternatives. A comparison
	// that exceeds the budget is undecided.
	exclBudget = 1 << 16
)

type symKind uint8

const (
	symMatch symKind = iota // a call, literal, class or any character
	symNot                  // a negative lookahead, which consumes nothing
	symAnd                  // a positive lookahead, which consumes nothing
	symSkip                 // consumes nothing and tells nothing (predicates, anchors, cuts)
	symStop                 // an expression that the analysis does not look into
	// symBind consumes nothing and may change the variables in scope: a binding, an expression
	// that contains one, or the end of a rule that makes bindings.
	symBind
	// symEnv consumes nothing and marks a part that is cheap only when the unit and the
	// continuation evaluate it with the same variables.
	symEnv
	// symEnd is the end of the parse after the start rule: whole-input parsing checks the end of
	// the input there, which costs a constant, and prefix parsing stops.
	symEnd
	// symUp consumes nothing and marks the point where a continuation leaves a rule body through
	// a call whose evaluations can nest without a bound and end at one position (nestsEnd,
	// nestsOps). Each nested evaluation that ends there evaluates what follows again, so a call
	// after the mark that the memo does not answer and that scans is not cheap.
	symUp
	// symDead is a part that no evaluation passes, such as the normal view's form of !"b" "b". In
	// strict mode a path that reaches one ends there: an expression that never succeeds still has
	// the paths of what it evaluates before it fails, which the comparison must part from the
	// continuation like any other.
	symDead
)

// sym is a symbol of a path: a node of the rules, or a node that the analysis builds (a rest of a
// literal, a mark or a stop); item is the index of the top-level item of the alternative that it
// comes from.
type sym struct {
	kind symKind
	n    core.Node
	item int
}

// excl is one run of the analysis. In strict mode it also requires what makes a decision a bound
// on the input that the continuation examines again: the symbols before the decision are cheap,
// and the analysis looks only into options, repetitions, choices and lookaheads whose parts are
// all cheap, as a path does not show the attempts that fail in them.
type excl struct {
	k      *classifier
	strict bool
	maxK   int
	// env reports that the unit and the continuation are at a point where they have the same
	// variables in scope; excludes sets it for the comparison at hand.
	env bool
	// up reports that the continuation has passed a symUp mark (see symUp).
	up     bool
	follow int               // the most rule and operand ends through which contPaths follows a continuation
	cheapR map[cheapKey]int8 // 1 while computed, 2 cheap, 3 not
	// opsR holds the paths that opsEnd returned, which every operator part and operand item of
	// an Operators Rule reaches as the end of its continuation.
	opsR map[opsKey]opsPaths
	// endR holds the paths that ruleEnd returned, by key (see ruleEndKey); the copies of x share it.
	endR map[ruleEndKey]ruleEndResult
	work *int // the steps left of exclBudget, shared by the copies of x
	// owner, when set, is the unit whose continuations the comparison reads: the paths of a
	// continuation mark the end of the body of its rule (exitMark), and the comparison records the
	// calls that both evaluate alike for nestsAt (checkRestarts).
	owner *unit
	// last is the tag of the latest comparison that the analysis did not decide (no).
	last *string
	// sourceless makes matchesExact refuse a call of the lookahead body that the path passes
	// alike when the call contains a scanning source, as excludes needs for a negative lookahead
	// of the continuation.
	sourceless bool
}

// exitMark marks, in a path of a continuation, the end of the body of rule: of the rule of the
// unit, or of a caller that the path reached after it left that body. into is the rule in whose
// body the path goes on, empty after the end of the parse. It is a symbol that consumes nothing
// and tells nothing (symSkip), and does not count toward exclLen.
type exitMark struct {
	core.Succeed
	rule, into string
}

// exited prepends to each path of ps the mark of the end of the body of rule, after which it goes
// on in the body of into, when the comparison records restarts (owner).
func (x excl) exited(ps [][]sym, rule, into string) [][]sym {
	if x.owner == nil {
		return ps
	}
	mark := &exitMark{rule: rule, into: into}
	for i, p := range ps {
		ps[i] = append([]sym{{symSkip, mark, 0}}, p...)
	}
	return ps
}

type cheapKey struct {
	rule    string
	env, up bool
}

// An opsKey is what the paths of opsEnd depend on besides the grammar and the unit: the paths
// read cheap, which depends on env and up, and stop at the follow limit.
type opsKey struct {
	rule          string
	depth, follow int
	env, up       bool
}

// A ruleEndKey is what the paths of ruleEnd depend on besides the grammar and the classifier: the
// rule, the depth and the follow limit that bound the recursion, and env and up, which the paths
// read through cheap and through the marks of symUp. strict and whether the unit has an owner
// (which decides the exitMark of exited) are fixed for each excl, whose endR is not shared with
// another. The limits exclPaths and exclLen are applied by the callers to the returned paths, so
// the result does not depend on them beyond what the callers add.
type ruleEndKey struct {
	rule          string
	depth, follow int
	env, up       bool
}

type ruleEndResult struct {
	ps [][]sym
	ok bool
}

type opsPaths struct {
	paths [][]sym
	ok    bool
}

func newExcl(k *classifier, strict bool, maxK int) excl {
	work := exclBudget
	return excl{k: k, strict: strict, maxK: maxK, follow: exclFollow, cheapR: map[cheapKey]int8{}, opsR: map[opsKey]opsPaths{}, endR: map[ruleEndKey]ruleEndResult{}, work: &work, last: new(string)}
}

// spend charges n steps to the budget and reports whether the budget is exhausted. The first time
// it is, the classifier counts the step that exhausted it in exclOverBudget.
func (x excl) spend(n int) bool {
	if *x.work <= 0 {
		return true
	}
	*x.work -= n
	if *x.work <= 0 {
		x.k.exclOverBudget++
		return true
	}
	return false
}

// cheap reports whether evaluating n again at a position where the unit evaluated it costs the
// continuation no more than a constant or than the unit paid for it there, in the sense of the
// cases of Lemma 4: a node without a scanning source, which Lemma 1 bounds (case 3); a call that
// the memo answers, at the cost of a memo access, or a call of a rule that calls no rule as the
// grammar writes it, which repeats only its own scan (case 2); or a call of a rule whose body is
// cheap in all its parts.
// After a symUp mark, a call that the memo does not answer and that scans is not cheap: the nested
// evaluations repeat it once each, which no constant bounds, unless the rule's scanning sources are
// all scan sites (scanOnly), whose records answer the repeated walks.
func (x excl) cheap(n core.Node) bool {
	rule, ok := x.k.calledRule(n)
	if !ok {
		return !x.k.containsSource(n)
	}
	if x.up && !x.k.memoAt(n) && x.k.containsSource(n) && !x.k.scanOnly(rule) {
		return false
	}
	if x.k.shareable(n) || !x.k.containsSource(n) {
		return true
	}
	reads := len(x.k.vars[rule]) > 0
	if reads && !x.env {
		return false
	}
	// With the same variables, the memo answers the second call of a rule that reads them as it
	// answers any other, and a rule that calls no rule repeats only its own scan.
	if reads && !isRightOperand(n) && (x.k.memoAt(n) || x.k.callsNone[rule]) {
		return true
	}
	if _, plain := x.k.plainCall(n); !plain || x.k.byName[rule] == nil || x.k.an.Cyclic[rule] {
		return false
	}
	key := cheapKey{rule, x.env, x.up}
	switch x.cheapR[key] {
	case 1, 3:
		return false
	case 2:
		return true
	}
	x.cheapR[key] = 1
	ok = x.cheapAll(x.k.ruleBody(rule))
	x.cheapR[key] = 3
	if ok {
		x.cheapR[key] = 2
	}
	return ok
}

// sourceFree reports whether n contains no scanning source, of its own or in a rule that a call
// in it reaches, as a lookahead that only the continuation evaluates, and an alternative of it
// before the one that matches what the unit matched, must. That the parse memoizes the rule of a
// call in it is not enough: the memo answers the call at one position, but units that nest through
// a recursion each evaluate the lookahead at their own start, over the same input, so the scan
// would repeat once per level. cheap is weaker: it bounds the second evaluation of a symbol by what
// the unit paid for the first one at the same position, which a symbol that only the continuation
// evaluates has no first evaluation to charge to.
func (x excl) sourceFree(n core.Node) bool {
	if freshMemoOn {
		return !x.k.containsSource(n)
	}
	ok := true
	walkNodes(n, func(y core.Node) {
		if x.k.srcNodes[y] {
			ok = false
		}
		if _, call := x.k.calledRule(y); call && !x.k.memoAt(y) && x.k.containsSource(y) {
			ok = false
		}
	})
	return ok
}

// cheapAll reports whether every part of n is cheap: n has no scanning source of its own, and each
// call in it is cheap. Evaluating n again at a position, or an attempt of it that fails, then costs
// no more than a constant or what the calls cost the first time.
func (x excl) cheapAll(n core.Node) bool {
	ok := true
	walkNodes(n, func(y core.Node) {
		if x.k.srcNodes[y] {
			ok = false
		}
		if _, call := x.k.calledRule(y); call && !x.cheap(y) {
			ok = false
		}
	})
	return ok
}

// paths returns the paths of n: sequences of symbols such that every successful evaluation of n
// evaluates, and succeeds on, the symbols of one of them in order. ok is false when there are more
// than exclPaths of them.
func (x excl) paths(n core.Node, item int) (paths [][]sym, ok bool) {
	one := func(s sym) ([][]sym, bool) { return [][]sym{{s}}, true }
	if x.strict {
		switch n.(type) {
		case *core.Pred, *core.BindNode, *core.Succeed:
			// A predicate, a binding or the mark of an action (actionMark) is passed over as a
			// symbol that consumes nothing, but a copying operation in it can examine as much
			// input as the path has consumed.
			if copyStopsOn && x.k.srcNodes[n] {
				return one(sym{symStop, n, item})
			}
		case *core.Choice, *core.Opt, *core.Repeat:
			if !x.cheapAll(n) {
				y := x
				y.env = true
				if !y.cheapAll(n) {
					return one(sym{symStop, n, item})
				}
				// The part is cheap where the variables are the same, which the comparison
				// checks when it reaches the mark.
				envSym := []sym{{symEnv, n, item}}
				ps, ok := x.pathsOf(n, item)
				for i, p := range ps {
					ps[i] = append(slices.Clip(envSym), p...)
				}
				return ps, ok
			}
		}
	}
	return x.pathsOf(n, item)
}

// pathsOf is paths without the check of strict mode on n itself.
func (x excl) pathsOf(n core.Node, item int) (paths [][]sym, ok bool) {
	one := func(s sym) ([][]sym, bool) { return [][]sym{{s}}, true }
	switch n := n.(type) {
	case nil:
		return [][]sym{nil}, true
	case *core.Call, *core.Lit, *core.ClassNode, *core.Any:
		return one(sym{symMatch, n, item})
	case *core.Nest:
		if isRightOperand(n) {
			return one(sym{symMatch, n, item})
		}
	case *core.Look:
		kind := symAnd
		if n.Neg {
			kind = symNot
		}
		if binds(n.Body) {
			return [][]sym{{{kind, n.Body, item}, {symBind, n, item}}}, true
		}
		return one(sym{kind, n.Body, item})
	case *core.BindNode:
		return one(sym{symBind, n, item})
	case *core.Pred, *core.Cut, *core.Succeed, *core.Anchor:
		return one(sym{symSkip, n, item})
	case *core.FailNode:
		if x.strict && deadPathsOn {
			return one(sym{symDead, n, item})
		}
		return nil, true
	case *core.Capture:
		return x.paths(n.Body, item)
	case *core.Drop:
		return x.paths(n.Body, item)
	case *core.Text:
		return x.paths(n.Body, item)
	case *core.Stream:
		return x.paths(n.Repeat, item)
	case *core.Seq:
		paths = [][]sym{nil}
		for _, it := range n.Items {
			ps, ok := x.paths(it, item)
			if !ok {
				return nil, false
			}
			if paths, ok = x.concat(paths, ps); !ok {
				return nil, false
			}
		}
		return paths, true
	case *core.Choice:
		for _, alt := range n.Alts {
			ps, ok := x.paths(alt.Body, item)
			if !ok {
				return nil, false
			}
			paths = append(paths, ps...)
		}
		return paths, len(paths) <= exclPaths
	case *core.Opt:
		ps, ok := x.paths(n.Body, item)
		return append([][]sym{nil}, ps...), ok && len(ps) < exclPaths
	case *core.Repeat:
		if n.Max == 0 {
			return [][]sym{nil}, true
		}
		if n.Max != 1 {
			// A repetition is one symbol, which the analysis expands only when it must: two
			// equal repetitions at one position match alike, as they are greedy.
			if binds(n) {
				return [][]sym{{{symMatch, n, item}, {symBind, n, item}}}, true
			}
			return one(sym{symMatch, n, item})
		}
		return x.repeatPaths(n, item)
	}
	// @error, @diagnostic, #missing, #recover, Operators Rules.
	return one(sym{symStop, n, item})
}

// repeatPaths returns the paths of a repetition: no iteration when its minimum is 0, and its
// body followed, when it can repeat, by a stop.
func (x excl) repeatPaths(n *core.Repeat, item int) ([][]sym, bool) {
	ps, ok := x.paths(n.Body, item)
	if !ok {
		return nil, false
	}
	if n.Max != 1 {
		for i, p := range ps {
			ps[i] = append(slices.Clip(p), sym{symStop, n, item})
		}
	}
	if n.Min == 0 {
		ps = append([][]sym{nil}, ps...)
	}
	return ps, len(ps) <= exclPaths
}

// body returns the paths that a symbol stands for: the body of the rule of a call, or the paths of
// a repetition.
func (x excl) body(s sym) ([][]sym, bool) {
	if r, ok := s.n.(*core.Repeat); ok {
		return x.repeatPaths(r, s.item)
	}
	rule, ok := x.inlinable(s.n)
	if !ok {
		return nil, false
	}
	ps, ok := x.paths(x.k.ruleBody(rule), s.item)
	if !ok || !x.copyStops(rule) {
		return ps, ok
	}
	return stopped(ps, s.item)
}

// concat is concatPaths charged to the budget: the paths it builds are steps of the enumeration.
// It fails when the budget is exhausted, as it fails when there are more than exclPaths paths.
func (x excl) concat(ps, qs [][]sym) ([][]sym, bool) {
	next, ok := concatPaths(ps, qs)
	if !ok || x.spend(len(next)) {
		return nil, false
	}
	return next, true
}

// concatPaths returns every path of ps followed by a path of qs; a path that ends with a stop or a
// dead symbol, or has exclLen symbols, is not extended.
func concatPaths(ps, qs [][]sym) ([][]sym, bool) {
	var next [][]sym
	for _, p := range ps {
		if n := len(p); n > 0 && (p[n-1].kind == symStop || p[n-1].kind == symDead) {
			next = append(next, p)
			continue
		}
		if pathLen(p) >= exclLen {
			next = append(next, append(slices.Clip(p), sym{kind: symStop, n: stopLength}))
			continue
		}
		for _, q := range qs {
			next = append(next, append(slices.Clip(p), q...))
		}
	}
	return next, len(next) <= exclPaths
}

// pathLen is the number of symbols of p that count toward exclLen.
func pathLen(p []sym) int {
	n := len(p)
	for _, s := range p {
		if _, exit := s.n.(*exitMark); s.kind == symSkip && exit {
			n--
		}
	}
	return n
}

// contPaths returns the paths of a continuation, through the calls of a rule at its end, as far
// as x.follow rule and operand ends. A path that the analysis cuts short ends with a stop.
func (x excl) contPaths(c *cont, depth int) ([][]sym, bool) {
	paths := [][]sym{nil}
	for ; c != nil; c = c.next {
		for _, it := range c.items {
			ps, ok := x.paths(it, 0)
			if !ok {
				return nil, false
			}
			if paths, ok = x.concat(paths, ps); !ok {
				return nil, false
			}
		}
		if c.next != nil {
			continue
		}
		var after [][]sym
		var ok bool
		switch c.end {
		case endNone:
			return paths, true
		case endRule:
			after, ok = x.ruleEnd(c.rule, depth)
		case endOps:
			after, ok = x.opsEnd(c.rule, depth)
		}
		if !ok {
			return nil, false
		}
		return x.concat(paths, after)
	}
	return paths, true
}

// Stops that end a continuation that the analysis follows no further, told apart for diagnostics.
var (
	stopFollow = &core.FailNode{} // more than x.follow rule or operator ends
	stopLength = &core.FailNode{} // exclLen symbols
	stopCopy   = &core.FailNode{} // an action at the end of a rule body that copies (copyStops)
)

// copyStops reports whether the strict analysis ends a path at the end of the body of rule, whose
// action, or an action of whose Operators Rule, is a scanning source (copyStopsOn).
func (x excl) copyStops(rule string) bool {
	return x.strict && copyStopsOn && x.k.actionSource[rule] != nil
}

// stopped returns the paths ps, each followed by a stop at a copying action.
func stopped(ps [][]sym, item int) ([][]sym, bool) {
	return concatPaths(ps, [][]sym{{{symStop, stopCopy, item}}})
}

// followPaths returns the paths of the continuation c, followed through as many ends as the
// limit on the number of paths allows, up to exclFollow. Where it follows fewer, the paths
// that it cuts short end with a stop.
func (x excl) followPaths(c *cont) ([][]sym, bool) {
	for f := exclFollow; f >= 0; f-- {
		x.follow = f
		if ps, ok := x.contPaths(c, 0); ok {
			return ps, true
		}
	}
	return nil, false
}

// ruleEnd returns the paths of what follows the end of rule: what follows each of its calls, and
// for the start rule the end of the parse.
func (x excl) ruleEnd(rule string, depth int) ([][]sym, bool) {
	key := ruleEndKey{rule, depth, x.follow, x.env, x.up}
	r, ok := x.endR[key]
	if !ok {
		ps, pok := x.ruleEndPaths(rule, depth)
		r = ruleEndResult{ps, pok}
		x.endR[key] = r
	}
	// The callers extend the paths in place, so each caller gets its own copy.
	ps := make([][]sym, len(r.ps))
	for i, p := range r.ps {
		ps[i] = slices.Clone(p)
	}
	return ps, r.ok
}

// ruleEndPaths is ruleEnd without the memo.
func (x excl) ruleEndPaths(rule string, depth int) ([][]sym, bool) {
	x.k.ruleEndRuns++
	var after [][]sym
	if rule == x.k.start {
		// The parse ends once, so an action of the start rule that copies runs there once.
		after = append(after, x.exited([][]sym{{{kind: symEnd}}}, rule, "")...)
	}
	for _, s := range x.k.sites {
		if s.callee != rule {
			continue
		}
		if x.copyStops(rule) {
			after = append(after, x.exited([][]sym{{{kind: symStop, n: stopCopy}}}, rule, s.caller)...)
			continue
		}
		if depth >= x.follow {
			after = append(after, x.exited([][]sym{{{kind: symStop, n: stopFollow}}}, rule, s.caller)...)
			continue
		}
		y, nest := x, x.k.nestsEnd(s)
		y.up = x.up || nest
		ps, ok := y.contPaths(s.cont, depth+1)
		if !ok {
			return nil, false
		}
		if nest {
			for i, p := range ps {
				ps[i] = append([]sym{{kind: symUp}}, p...)
			}
		}
		if x.k.byName[rule] != nil && binds(x.k.ruleBody(rule)) {
			// The caller does not see the bindings of the rule, which the unit may have seen.
			for i, p := range ps {
				ps[i] = append([]sym{{kind: symBind}}, p...)
			}
		}
		after = append(after, x.exited(ps, rule, s.caller)...)
	}
	if len(after) == 0 {
		after = append(after, x.exited([][]sym{{{kind: symStop}}}, rule, "")...)
	}
	if x.spend(len(after)) {
		return nil, false
	}
	return after, len(after) <= exclPaths
}

// opsEnd returns the paths of what follows the end of an operand of the Operators Rule of rule:
// an operator part that applies after it, with its right operand, or the end of the rule. The
// parts are those that the classifier takes as the continuations of an operand. The result is
// computed once for each key; contPaths, its only caller, copies the paths that it extends.
func (x excl) opsEnd(rule string, depth int) ([][]sym, bool) {
	if x.copyStops(rule) {
		return [][]sym{{{kind: symStop, n: stopCopy}}}, true
	}
	if depth >= x.follow {
		return [][]sym{{{kind: symStop, n: stopFollow}}}, true
	}
	key := opsKey{rule, depth, x.follow, x.env, x.up}
	if r, ok := x.opsR[key]; ok {
		return r.paths, r.ok
	}
	ps, ok := x.opsEndPaths(rule, depth)
	x.opsR[key] = opsPaths{ps, ok}
	return ps, ok
}

func (x excl) opsEndPaths(rule string, depth int) ([][]sym, bool) {
	var after [][]sym
	ok := true
	y, nest := x, x.k.nestsOps(rule)
	y.up = x.up || nest
	x.k.opsLeads(rule, false, func(c *cont) {
		if !ok {
			return
		}
		var ps [][]sym
		if ps, ok = y.contPaths(c, depth+1); ok {
			for _, p := range x.exited(ps, rule, rule) {
				if nest {
					p = append([]sym{{kind: symUp}}, p...)
				}
				after = append(after, p)
			}
		}
	})
	if !ok {
		return nil, false
	}
	ps, ok := x.ruleEnd(rule, depth)
	if !ok {
		return nil, false
	}
	after = append(after, ps...)
	return after, len(after) <= exclPaths
}

// inlinable reports whether the analysis may expand a call into the paths of the body of its rule,
// which it returns: the call names no level of an Operators Rule, and the callee is not a rule of
// a left-recursion cycle. A callee that reads variables can be expanded too: every successful
// evaluation follows one of the paths of its body, whatever the variables, and the bindings in
// the body appear on the paths.
func (x excl) inlinable(n core.Node) (string, bool) {
	rule, ok := x.k.plainCall(n)
	if !ok || x.k.byName[rule] == nil || x.k.an.Cyclic[rule] {
		return "", false
	}
	return rule, true
}

// sameSym reports whether two symbols at one position succeed alike and end alike: a parsing
// expression evaluates deterministically, so two calls of one rule from one position, with the same
// values of the variables that it reads, have one result. A rule that reads variables is equal to
// itself only where x.env holds. Calls of rules of left-recursion cycles are left aside, as a call
// inside a growth sees the seed of the growth.
func (x excl) sameSym(a, b core.Node) bool {
	switch a := a.(type) {
	case *core.Call:
		// A right operand is parsed at the level of its operator, which its node does not tell,
		// so two of them are not equal: it is a Nest, never a Call.
		b, ok := b.(*core.Call)
		name := x.k.rules[a.Rule].Name
		return ok && a.Rule == b.Rule && a.Level == b.Level &&
			(x.env || len(x.k.vars[name]) == 0) &&
			!x.k.an.Cyclic[name]
	case *core.Lit:
		b, ok := b.(*core.Lit)
		return ok && a.Text == b.Text && a.Fold == b.Fold
	case *core.ClassNode:
		b, ok := b.(*core.ClassNode)
		return ok && coreClassChars(a.Class).equal(coreClassChars(b.Class))
	case *core.Any:
		_, ok := b.(*core.Any)
		return ok
	case *core.Repeat:
		b, ok := b.(*core.Repeat)
		return ok && sameNode(x.k.facts.source.Module, a, b) && x.pure(a)
	}
	return false
}

// pure reports whether n calls only rules that are not rules of left-recursion cycles, and read no
// variable unless x.env holds, and has no predicate itself, so that its result at a position is
// one.
func (x excl) pure(n core.Node) bool {
	ok := true
	walkNodes(n, func(y core.Node) {
		if rule, call := x.k.calledRule(y); call {
			if !x.env && len(x.k.vars[rule]) > 0 || x.k.an.Cyclic[rule] {
				ok = false
			}
			return
		}
		switch y.(type) {
		case *core.Pred, *core.BindNode, *core.Recover, *core.Label, *core.Missing, *core.OperatorsRule, *core.Cut:
			ok = false
		}
	})
	return ok
}

// disjoint reports whether two nodes cannot both succeed at one position: each consumes a first
// character, and their first characters are disjoint. Whichever fails, it fails at the character
// at that position, which the other one would consume.
func (x excl) disjoint(a, b core.Node) bool {
	return !x.k.nullableOf(a) && !x.k.nullableOf(b) && !x.k.firstOf(a).intersects(x.k.firstOf(b))
}

// litStep compares two literals at one position. When one is a prefix of the other it returns the
// rest of the longer one, on the side of a (restA) or of b; excl reports that they cannot both
// match.
func (x excl) litStep(a, b *core.Lit) (restA, restB *core.Lit, excl, ok bool) {
	if a.Text == "" || b.Text == "" {
		return nil, nil, false, false
	}
	if a.Fold != b.Fold {
		// The analysis passes and decides only literals of the same case sensitivity.
		return nil, nil, false, false
	}
	fold := a.Fold
	av, bv := []rune(a.Text), []rune(b.Text)
	n := min(len(av), len(bv))
	for i := range n {
		x, y := av[i], bv[i]
		if fold {
			x, y = foldASCII(x), foldASCII(y)
		}
		if x != y {
			return nil, nil, true, true
		}
	}
	switch {
	case len(av) < len(bv):
		return nil, x.k.literalRest(bv[n:], b.Fold), false, true
	case len(bv) < len(av):
		return x.k.literalRest(av[n:], a.Fold), nil, false, true
	}
	return nil, nil, false, true
}

// litInChar reports whether a literal and a symbol that matches one character from a class, or
// any character, both match the first character of the literal wherever the literal matches. It
// returns the rest of the literal, or nil when the literal has one character.
func (x excl) litInChar(l, c core.Node) (rest *core.Lit, ok bool) {
	lit, isLit := l.(*core.Lit)
	if !isLit || lit.Text == "" {
		return nil, false
	}
	switch c := c.(type) {
	case *core.ClassNode:
		if litFirst(lit.Text, lit.Fold).intersects(coreClassChars(c.Class).complement()) {
			return nil, false
		}
	case *core.Any:
	default:
		return nil, false
	}
	rs := []rune(lit.Text)
	if len(rs) == 1 {
		return nil, true
	}
	return x.k.literalRest(rs[1:], lit.Fold), true
}

func foldASCII(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r + 'a' - 'A'
	}
	return r
}

// replaced returns p with p[i] replaced by xs.
func replaced(p []sym, i int, xs ...sym) []sym {
	out := make([]sym, 0, len(p)-1+len(xs))
	out = append(out, p[:i]...)
	out = append(out, xs...)
	return append(out, p[i+1:]...)
}

// exclState is one step of the comparison of a path p with a path q from one position.
type exclState struct {
	p, q   []sym
	i, j   int
	steps  int // the symbols passed that both evaluate alike
	inline int
	// boundP and boundQ report that p or q passed a symbol that may change the variables in
	// scope since the position where both start, with the same variables.
	boundP, boundQ bool
	upQ            bool // q passed a symUp mark
	// viaP are the calls that p was expanded through so far.
	viaP *callList
}

// zeroBinds reports whether the symbols of p from i up to the first one that consumes input
// include one that may change the variables.
func zeroBinds(p []sym, i int) bool {
	for ; i < len(p); i++ {
		switch p[i].kind {
		case symBind:
			return true
		case symMatch, symStop, symDead:
			return false
		}
	}
	return false
}

// nextMatch returns the index of the first symbol of q from j that is not a skip or a lookahead,
// and whether the lookaheads skipped on the way contain no scanning source in strict mode
// (sourceFree): only the continuation evaluates them.
func (x excl) nextMatch(q []sym, j int) (int, bool) {
	for ; j < len(q); j++ {
		switch q[j].kind {
		case symSkip, symBind, symEnv, symUp:
		case symNot, symAnd:
			if x.strict && skipFreshOn && !x.sourceFree(q[j].n) {
				return j, false
			}
		default:
			return j, true
		}
	}
	return j, true
}

// excludes reports whether no evaluation can succeed on q from a position where the prefix of p up
// to its decisive symbol succeeds. item is the top-level item of that symbol and n the number of
// symbols that the decision examines (those passed alike and the decisive one).
func (x excl) excludes(s exclState) (ok bool, item, n int) {
	k := x.k
	// decisive reports a decision at the symbols at hand. In strict mode a symbol at which neither
	// side can go on is not decisive: both fail there after the symbols that they evaluate alike,
	// so the decision bounds nothing. In particular a path of the unit never parts from its own
	// copy, which the continuation reaches through a left call of the rule of the unit: in a
	// growth that call reads the growing result instead of evaluating the copy, while each step
	// evaluates the unit again.
	decisive := func(a sym, item, n int) (bool, int, int) {
		if x.strict && deadPathsOn && x.stuck(s.p, s.i) && x.stuck(s.q, s.j) {
			return x.no("dead", a, nil)
		}
		return true, item, n
	}
	for {
		k.control.Poll()
		if x.spend(1) {
			return x.no("budget", sym{}, nil)
		}
		x.env, x.up = !s.boundP && !s.boundQ, s.upQ
		if s.i == len(s.p) {
			// In strict mode every symbol of p was evaluated alike by q or is cheap, so a unit
			// that ends here examined, beyond what q evaluates alike, no more than a constant.
			if !x.strict {
				return x.no("p-exhausted", sym{}, nil)
			}
			return true, 0, s.steps
		}
		a := s.p[s.i]
		switch a.kind {
		case symStop, symEnd:
			return x.no("pstop", a, nil)
		case symSkip, symUp:
			s.i++
			continue
		case symBind:
			s.boundP = true
			s.i++
			continue
		case symEnv:
			if !x.env || zeroBinds(s.q, s.j) {
				return x.no("env", a, nil)
			}
			s.i++
			continue
		case symDead:
			// The unit fails here, having examined nothing beyond the symbols passed alike.
			return decisive(a, a.item, s.steps+1)
		case symNot:
			// Only the unit evaluates its lookahead, beyond the position where the two part when
			// it decides, so in strict mode it must reach no scanning source: the continuation
			// does not evaluate its calls at the positions where the unit did, and the memo does
			// not bound what they examine.
			if x.strict && pnotSourceOn && x.k.containsSource(a.n) {
				return x.no("pnot-source", a, nil)
			}
			if x.implies(s.q[s.j:], a.n) {
				return decisive(a, a.item, s.steps+1)
			}
			s.i++
			continue
		case symAnd:
			if j, ok := x.nextMatch(s.q, s.j); ok && j < len(s.q) && s.q[j].kind == symMatch && x.disjoint(a.n, s.q[j].n) {
				return decisive(a, a.item, s.steps+1)
			}
			if s.j < len(s.q) && s.q[s.j].kind == symAnd && x.disjoint(a.n, s.q[s.j].n) && (!x.strict || !andFreshOn || x.sourceFree(s.q[s.j].n)) {
				return decisive(a, a.item, s.steps+1)
			}
			if x.strict && pandSourceOn && x.k.containsSource(a.n) {
				return x.no("pand-source", a, nil)
			}
			s.i++
			continue
		}
		if s.j == len(s.q) {
			return x.no("q-exhausted", a, nil)
		}
		b := s.q[s.j]
		switch b.kind {
		case symEnd:
			// The continuation ends the parse after the symbols that both evaluate alike, which
			// in strict mode are cheap, so it examines again no more than what they cost.
			if x.strict {
				return true, a.item, s.steps
			}
			return x.no("q-end", a, &b)
		case symStop:
			return x.no("qstop", a, &b)
		case symDead:
			// The continuation fails here, after the symbols passed alike.
			return decisive(a, a.item, s.steps+1)
		case symSkip:
			s.j++
			continue
		case symUp:
			s.upQ = true
			s.j++
			continue
		case symBind:
			s.boundQ = true
			s.j++
			continue
		case symEnv:
			if !x.env {
				return x.no("env", a, &b)
			}
			s.j++
			continue
		case symNot:
			// The continuation evaluates the lookahead: the alternatives before the one that matches
			// what the unit matched are its own evaluations, and must contain no scanning source in strict mode.
			// In strict mode no call of that alternative that the unit passes alike may contain a
			// scanning source: where the continuation reaches a copy of the unit through a left
			// call, each growth step evaluates the unit again, and the memo need not answer the
			// call, so its scan could repeat in every step.
			y := x
			y.sourceless = x.strict
			if end, alt, ok := y.impliesAt(s.p[s.i:], b.n); ok && (!x.strict || !beforeFreshOn || x.freshBefore(b.n, alt)) {
				return decisive(a, s.p[s.i+end].item, s.steps+1)
			}
			if x.strict && qnotFreshOn && !x.sourceFree(b.n) {
				return x.no("qnot-notcheap", a, &b)
			}
			s.j++
			continue
		case symAnd:
			// Only the continuation evaluates its lookahead, also where it decides, so in strict
			// mode it must contain no scanning source.
			if x.strict && qandFreshOn && !x.sourceFree(b.n) {
				return x.no("qand-notcheap", a, &b)
			}
			if x.disjoint(a.n, b.n) {
				return decisive(a, a.item, s.steps+1)
			}
			s.j++
			continue
		}
		// A call of a trivia rule matches nothing after a call of the same rule. In strict mode the
		// dropped call must cost a constant (triviaSettles).
		if x.triviaCall(a) && (!x.strict || x.triviaSettles(a)) {
			if p := x.collapseTrivia(s.p, s.i); len(p) != len(s.p) {
				s.p = p
			}
		}
		if x.triviaCall(b) && (!x.strict || x.triviaSettles(b)) {
			if q := x.collapseTrivia(s.q, s.j); len(q) != len(s.q) {
				s.q = q
			}
		}
		if x.disjoint(a.n, b.n) {
			return decisive(a, a.item, s.steps+1)
		}
		// Two calls of one trivia rule at one position end alike, so they do not count toward the
		// bound; in strict mode the second must be cheap, as the memo of a trivia rule makes it.
		if x.triviaCall(a) && x.sameSym(a.n, b.n) && (!x.strict || x.cheap(a.n)) {
			x.recordAlike(s, a)
			s.i, s.j = s.i+1, s.j+1
			continue
		}
		if x.sameSym(a.n, b.n) {
			if s.steps+1 >= x.maxK || x.strict && !x.cheap(a.n) {
				if s.steps+1 >= x.maxK {
					return x.no("same-bound", a, &b)
				}
				return x.no("same-notcheap", a, &b)
			}
			x.recordAlike(s, a)
			s.i, s.j, s.steps = s.i+1, s.j+1, s.steps+1
			continue
		}
		la, aLit := a.n.(*core.Lit)
		lb, bLit := b.n.(*core.Lit)
		if aLit && bLit {
			ra, rb, excl, ok := x.litStep(la, lb)
			if !ok {
				return x.no("lit-fold", a, &b)
			}
			if excl {
				return decisive(a, a.item, s.steps+1)
			}
			if s.steps+1 >= x.maxK {
				return x.no("lit-bound", a, &b)
			}
			// One literal is a prefix of the other: both evaluations are at the end of the shorter
			// one, and the longer one goes on with its rest. Literals that are equal up to case
			// both end after them.
			switch {
			case ra != nil:
				s.p = replaced(s.p, s.i, sym{symMatch, ra, a.item})
				s.j++
			case rb != nil:
				s.q = replaced(s.q, s.j, sym{symMatch, rb, b.item})
				s.i++
			default:
				s.i, s.j = s.i+1, s.j+1
			}
			s.steps++
			continue
		}
		// Two classes, or a class and any character, that overlap: split each into the part that
		// the other matches and the rest. If either matches in its rest, the other fails, so
		// where both succeed they consume one character of the intersection and end alike.
		if oneChar(a.n) && oneChar(b.n) {
			if s.steps+1 >= x.maxK {
				return x.no("char-bound", a, &b)
			}
			s.i, s.j, s.steps = s.i+1, s.j+1, s.steps+1
			continue
		}
		// A literal and a class that contains its first character both consume that character.
		if rest, ok := x.litInChar(a.n, b.n); ok {
			if s.steps+1 >= x.maxK {
				return x.no("char-bound", a, &b)
			}
			if rest != nil {
				s.p = replaced(s.p, s.i, sym{symMatch, rest, a.item})
			} else {
				s.i++
			}
			s.j, s.steps = s.j+1, s.steps+1
			continue
		}
		if rest, ok := x.litInChar(b.n, a.n); ok {
			if s.steps+1 >= x.maxK {
				return x.no("char-bound", a, &b)
			}
			if rest != nil {
				s.q = replaced(s.q, s.j, sym{symMatch, rest, b.item})
			} else {
				s.j++
			}
			s.i, s.steps = s.i+1, s.steps+1
			continue
		}
		if s.inline >= exclInline {
			return x.no("inline-limit", a, &b)
		}
		// Expand a call or a repetition into its paths; every path must be excluded. The side
		// whose callee reaches the other callee is expanded first.
		expandP := func() (bool, int, int) {
			return x.expand(s, s.p, s.i, func(t *exclState, p []sym) {
				t.p = p
				if _, call := k.calledRule(a.n); call {
					t.viaP = &callList{a.n.(*core.Call), s.viaP}
				}
			})
		}
		expandQ := func() (bool, int, int) {
			return x.expand(s, s.q, s.j, func(t *exclState, q []sym) { t.q = q })
		}
		if ra, ok := k.calledRule(a.n); ok {
			if rb, ok := k.calledRule(b.n); ok && k.reachable(rb)[ra] && !k.reachable(ra)[rb] {
				expandP, expandQ = expandQ, expandP
			}
		}
		if ok, item, n := expandP(); ok {
			return true, item, n
		}
		return expandQ()
	}
}

// stuck reports whether the path p cannot go on from its symbol i before it consumes more input:
// it reaches a dead symbol, a negative lookahead !K that the rest of p must match, a positive
// lookahead &K whose expression and the next symbol of p are disjoint, or a symbol that matches no
// character.
func (x excl) stuck(p []sym, i int) bool {
	for ; i < len(p); i++ {
		switch s := p[i]; s.kind {
		case symDead:
			return true
		case symSkip, symBind, symEnv, symUp:
		case symNot:
			if x.implies(p[i+1:], s.n) {
				return true
			}
		case symAnd:
			if j, _ := x.nextMatch(p, i+1); j < len(p) && p[j].kind == symMatch && x.disjoint(s.n, p[j].n) {
				return true
			}
		case symMatch:
			return !x.k.nullableOf(s.n) && len(x.k.firstOf(s.n)) == 0
		default:
			return false
		}
	}
	return false
}

// recordAlike records, for checkRestarts, the call a of the unit that the continuation evaluates
// alike at s.q[s.j], when the continuation can then reach the end of a body without consuming
// input (restart): the body of the rule of the unit, or the body of the caller that the
// continuation reached after it left that one, whose rule the next exit mark names.
func (x excl) recordAlike(s exclState, a sym) {
	if _, call := x.k.calledRule(a.n); x.owner == nil || !call || !x.k.recursive[x.owner.rule] {
		return
	}
	add := func(rule string) { x.k.addRestart(restart{rule, a.n.(*core.Call), s.viaP}) }
	for _, b := range s.q[s.j+1:] {
		switch b.kind {
		case symSkip:
			if m, ok := b.n.(*exitMark); ok {
				add(m.rule)
				return
			}
		case symUp, symBind, symEnv, symNot, symAnd:
		case symMatch:
			if !x.k.nullableOf(b.n) {
				return
			}
		case symDead:
			return
		default:
			// A path that the analysis does not follow further, or the end of the parse, which
			// comes after the end of the body in which the call is.
			add(x.bodyOf(s.q[:s.j]))
			return
		}
	}
	if x.owner.kind == unitOperand || x.owner.kind == unitOperator {
		add(x.owner.rule)
	}
}

// bodyOf returns the rule of the body in which the continuation path q goes on: the rule of the
// unit, or the caller that the last exit of q reached.
func (x excl) bodyOf(q []sym) string {
	for i := len(q) - 1; i >= 0; i-- {
		if m, ok := q[i].n.(*exitMark); ok && q[i].kind == symSkip {
			return m.into
		}
	}
	return x.owner.rule
}

// expand replaces the symbol side[idx] by each path that it stands for and requires each to be
// excluded.
func (x excl) expand(s exclState, side []sym, idx int, set func(*exclState, []sym)) (bool, int, int) {
	body, ok := x.body(side[idx])
	if !ok {
		return x.no("noexpand", side[idx], nil)
	}
	if x.spend(len(body)) {
		return x.no("budget", side[idx], nil)
	}
	item, n := 0, 0
	for _, bp := range body {
		for i := range bp {
			bp[i].item = side[idx].item
		}
		t := s
		t.inline++
		set(&t, replaced(side, idx, bp...))
		ok, item1, n1 := x.excludes(t)
		if !ok {
			return false, 0, 0
		}
		item, n = max(item, item1), max(n, n1)
	}
	return true, item, n
}

// implies reports whether every evaluation that succeeds on q also matches the lookahead body at
// its start, so that a negative lookahead on the body fails there.
func (x excl) implies(q []sym, body core.Node) bool {
	_, _, ok := x.impliesAt(q, body)
	return ok
}

// impliesAt is implies; end is the index of the last symbol of q that the match of body reads.
func (x excl) impliesAt(q []sym, body core.Node) (end, alt int, ok bool) {
	paths, alts := x.exactPaths(body)
	for i, kp := range paths {
		if end, ok := x.matchesExact(q, 0, kp, 0); ok {
			return end, alts[i], true
		}
	}
	return 0, 0, false
}

// freshBefore reports whether the alternatives of the lookahead body before the alternative alt
// (as exactPaths numbers them) contain no scanning source (sourceFree).
func (x excl) freshBefore(body core.Node, alt int) bool {
	for _, n := range x.lookAlts(body)[:alt] {
		if !x.sourceFree(n) {
			return false
		}
	}
	return true
}

// lookAlts returns the alternatives of a lookahead body, through calls that make up the whole
// body.
func (x excl) lookAlts(body core.Node) []core.Node {
	for range exclInline {
		rule, ok := x.inlinable(body)
		if !ok {
			break
		}
		body = x.k.ruleBody(rule)
	}
	if c, ok := body.(*core.Choice); ok {
		return core.Children(c)
	}
	return []core.Node{body}
}

// exactPaths returns the paths of a lookahead body for which a match of the path is a match of the
// body: the alternatives of a top-level choice, through calls that make up the whole body, whose
// items are calls, literals, classes and any characters. A path through an option, a repetition
// or a nested choice can match where the body, which is greedy and ordered, does not. It stops
// after an alternative with a cut that commits the choice: that alternative can fail after its cut
// where a later one matches, and the body then fails without trying the later one.
func (x excl) exactPaths(body core.Node) (out [][]core.Node, index []int) {
	alts := x.lookAlts(body)
	for i, alt := range alts {
		if i > 0 && x.k.looseCutOf(alts[i-1]) {
			break
		}
		var p []core.Node
		ok := true
		var add func(n core.Node)
		add = func(n core.Node) {
			switch n := n.(type) {
			case *core.Drop:
				add(n.Body)
			case *core.Capture:
				add(n.Body)
			case *core.Text:
				add(n.Body)
			case *core.Seq:
				for _, it := range n.Items {
					add(it)
				}
			case *core.Call, *core.Lit, *core.ClassNode, *core.Any:
				p = append(p, n)
			case *core.Nest:
				if isRightOperand(n) {
					p = append(p, n)
				} else {
					ok = false
				}
			default:
				ok = false
			}
		}
		add(alt)
		if ok {
			out, index = append(out, p), append(index, i)
		}
	}
	return out, index
}

// matchesExact reports whether every evaluation that succeeds on q matches the exact path kp at the
// symbol j of q, where the symbols before j have matched what came before kp. In strict mode the
// symbols that both evaluate are cheap.
func (x excl) matchesExact(q []sym, j int, kp []core.Node, depth int) (end int, ok bool) {
	m := 0
	for m < len(kp) {
		var ok bool
		if j, ok = x.nextMatch(q, j); !ok || j == len(q) || q[j].kind != symMatch {
			return 0, false
		}
		a, b := q[j].n, kp[m]
		y := x
		for _, z := range q[:j] {
			switch {
			case z.kind == symBind:
				y.env = false
			case z.kind == symUp:
				y.up = true
			case z.kind == symEnv && !y.env:
				return 0, false
			}
		}
		if y.sameSym(a, b) {
			if y.strict && !y.cheap(a) || y.sourceless && x.k.containsSource(a) {
				return 0, false
			}
			j, m = j+1, m+1
			continue
		}
		la, aLit := a.(*core.Lit)
		lb, bLit := b.(*core.Lit)
		if aLit && bLit {
			ra, rb, excl, ok := x.litStep(la, lb)
			if !ok || excl {
				return 0, false
			}
			switch {
			case ra != nil:
				q = replaced(q, j, sym{symMatch, ra, q[j].item})
				m++
			case rb != nil:
				kp = append([]core.Node{rb}, kp[m+1:]...)
				m = 0
				j++
			default:
				j, m = j+1, m+1
			}
			continue
		}
		// A class of q that the class of the body contains matches it.
		if ca, ok := a.(*core.ClassNode); ok {
			if cb, ok := b.(*core.ClassNode); ok && !coreClassChars(ca.Class).intersects(coreClassChars(cb.Class).complement()) {
				j, m = j+1, m+1
				continue
			}
		}
		// A literal of q matches a class of the body that contains its first character.
		if rest, ok := x.litInChar(a, b); ok {
			if rest != nil {
				q = replaced(q, j, sym{symMatch, rest, q[j].item})
			} else {
				j++
			}
			m++
			continue
		}
		// Expand a call or a repetition of q: every path of it must match.
		if depth >= exclInline {
			return 0, false
		}
		body, ok := x.body(q[j])
		if !ok || x.spend(len(body)) {
			return 0, false
		}
		// The symbols before j have matched kp up to m; each path of the call goes on from j with
		// the rest.
		for _, bp := range body {
			if _, ok := x.matchesExact(replaced(q, j, bp...), j, kp[m:], depth+1); !ok {
				return 0, false
			}
		}
		// The match ends inside the call.
		return j, true
	}
	return max(j-1, 0), true
}

// altDecision is the result of the analysis for one alternative of a choice.
type altDecision struct {
	decided bool
	k       int // the most symbols that a decision examines
	// prefix is the number of top-level items of the alternative up to the one that holds the
	// decisive symbol: where they succeed, no later alternative can succeed at that position.
	prefix int
	items  int // the number of top-level items of the alternative
}

// topItems returns the top-level items of an alternative.
func topItems(alt core.Node) []core.Node {
	if s, ok := alt.(*core.Seq); ok {
		return s.Items
	}
	return []core.Node{alt}
}

// decideAlt decides whether the alternative i of ch excludes every later alternative after a
// prefix of its top-level items, examining at most maxK symbols. It is the analysis without the
// strict conditions: it tells which choices are exclusive, not what a later alternative costs.
func (k *classifier) decideAlt(ch *core.Choice, i, maxK int) altDecision {
	x := newExcl(k, false, maxK)
	items := topItems(ch.Alts[i].Body)
	d := altDecision{items: len(items)}
	ps := [][]sym{nil}
	for n, it := range items {
		ips, ok := x.paths(it, n)
		if !ok {
			return d
		}
		if ps, ok = x.concat(ps, ips); !ok {
			return d
		}
	}
	prefix, kk := 0, 0
	for _, later := range ch.Alts[i+1:] {
		qs, ok := x.paths(later.Body, 0)
		if !ok {
			return d
		}
		for _, p := range ps {
			for _, q := range qs {
				ok, item, n := x.excludes(exclState{p: p, q: q})
				if !ok {
					return d
				}
				prefix, kk = max(prefix, item+1), max(kk, n)
			}
		}
	}
	d.decided, d.k, d.prefix = true, kk, prefix
	return d
}

// enumerationWhy is the reason that a unit whose paths did not enumerate is not decided: the
// analysis ran out of exclBudget, which is a limit of the analysis rather than a property of the
// unit. It is empty when the enumeration failed for another reason (exclPaths).
func (x excl) enumerationWhy() string {
	if *x.work <= 0 {
		return "the analysis ran out of its step budget (exclBudget) before the paths were enumerated"
	}
	return ""
}

// unitDecided reports whether the strict analysis decides the unit against each of its
// continuations within decidedUnitsK symbols, or finds that the unit evaluates nothing but
// symbols that the continuation evaluates alike and cheap ones. The continuation then evaluates
// again only the symbols that both evaluate alike, which are cheap, and fails at the decisive one
// at its first character, or examines again only the constant input of the cheap symbols. When
// it does not decide the unit, why says so for a path of the unit that cannot succeed, or a
// comparison that stops where both fail, and is "" otherwise.
func (k *classifier) unitDecided(u *unit, conts []contSpec) (ok bool, why string) {
	if u.kind == unitLookahead {
		return false, ""
	}
	x := newExcl(k, true, decidedUnitsK)
	x.owner = u
	var ps [][]sym
	for _, c := range u.self {
		p, ok := x.followPaths(c)
		if !ok {
			return false, x.enumerationWhy()
		}
		ps = append(ps, p...)
	}
	if emptyUndecidedOn && len(ps) == 0 {
		return false, ""
	}
	for _, cs := range conts {
		for _, c := range cs.paths {
			qs, ok := x.followPaths(c)
			if !ok {
				return false, x.enumerationWhy()
			}
			if emptyUndecidedOn && len(qs) == 0 {
				return false, ""
			}
			for _, p := range ps {
				for _, q := range qs {
					if ok, _, _ := x.excludes(exclState{p: p, q: q}); !ok {
						switch {
						case *x.last == "dead":
							why = "both fail at one point after symbols that they evaluate alike, which does not part them"
						case len(p) > 0 && p[len(p)-1].kind == symDead:
							why = fmt.Sprintf("%s does not part from it on a path on which it cannot succeed", u.kind)
						}
						return false, why
					}
				}
			}
		}
	}
	return true, ""
}

// binds reports whether evaluating n can bind a variable in the scope that it is evaluated in: n
// contains a binding outside the rules that it calls, whose bindings end with the call.
func binds(n core.Node) bool {
	found := false
	walkNodes(n, func(y core.Node) {
		if _, ok := y.(*core.BindNode); ok {
			found = true
		}
	})
	return found
}

// exclTrace, when set, receives the reason for each comparison of paths that the analysis does not
// decide, with the symbols at which it stops. Tests use it to sort undecided units by cause.
var exclTrace func(tag string, a sym, b *sym)

// no reports an undecided comparison to exclTrace.
func (x excl) no(tag string, a sym, b *sym) (bool, int, int) {
	*x.last = tag
	if exclTrace != nil {
		exclTrace(tag, a, b)
	}
	return false, 0, 0
}

// oneChar reports whether n matches exactly one character wherever it succeeds: a character class
// or any character.
func oneChar(n core.Node) bool {
	switch n.(type) {
	case *core.ClassNode, *core.Any:
		return true
	}
	return false
}
