// Package corepass holds the passes of Core IR and computes its grammar facts. The passes are
// rewrites that keep the meaning of a module (Pipeline). The facts are, per rule, its nullability,
// whether it always succeeds, its left calls and left-recursion cycles with their leaders, whether
// it is on a cycle of calls, whether its value may hold positions or recovered errors, the
// variables it reads and its memo policy; and, through core.Analyze, the node attributes that
// depend on them (first terminals and effects).
//
// The facts are those that spec/core-ir/attributes.md ("Rule Facts") defines. They are computed on
// the rules of the module and read nothing back from their Policy: Compute sets the Rec and Leader
// policies, which core.Analyze reads, from the facts it computed. A value-free twin has the facts
// of its rule, and a call of a twin counts as a call of its rule.
package corepass

import (
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
)

// Facts are the grammar facts of a module.
type Facts struct {
	// Rules holds the facts of each rule, by rule ID.
	Rules []Rule
	// c answers the node queries (see node.go) with the rule facts above.
	c *computer
}

// Rule holds the facts of one rule.
type Rule struct {
	// Nullable reports that the rule can succeed without consuming input when no token is
	// inserted; NullableIns, when token insertion is enabled.
	Nullable, NullableIns bool
	// NullableAtEnd reports that the rule can succeed without consuming input when the input is at
	// its end, and NullableBeforeEnd, at a position before its end (see nullableAt in end.go).
	// CanMatch reports that the rule can succeed at all.
	NullableAtEnd, NullableBeforeEnd, CanMatch bool
	// Succeeds reports a rule that is proven never to fail in a parse without token insertion: one
	// off every left-recursion cycle of that parse whose body always succeeds. SucceedsIns is the
	// same proof for a parse with token insertion enabled, off every cycle of that parse (CycleIns).
	Succeeds, SucceedsIns bool
	// Rec reports that the rule is on a cycle of calls.
	Rec bool
	// LeftCalls are the rules the body may call before it consumes input, in the order of the
	// body; a rule called at several such places is listed at each.
	LeftCalls []int
	// Cycle numbers the rule's left-recursion cycle, or is 0 for a rule on none: rules with the
	// same number call each other through left calls. The cycles have the numbers from 1 in the
	// order of the rules declared first on each, so that they depend on nothing but the cycles.
	Cycle int
	// Leader reports a left-recursion leader; Member, a rule on a cycle that is not one.
	Leader, Member bool
	// LeftCallsIns, CycleIns, LeaderIns and MemberIns are LeftCalls, Cycle, Leader and Member
	// for a parse with token insertion enabled, where an insertion consumes no input: a rule may
	// be left-recursive only through an insertion.
	LeftCallsIns []int
	CycleIns     int
	LeaderIns    bool
	MemberIns    bool
	// LeftCallsStrict, CycleStrict, LeaderStrict, MemberStrict and SucceedsStrict are LeftCalls,
	// Cycle, Leader, Member and Succeeds for the strict pass of a parse with recovery enabled, which
	// inserts no token and in which every #recover is inert: the skip of a recovery makes no left
	// call. They are the facts of the grammar with every #recover replaced by its expression.
	LeftCallsStrict []int
	CycleStrict     int
	LeaderStrict    bool
	MemberStrict    bool
	SucceedsStrict  bool
	// Positional reports that the rule's actions or predicates, or those of a rule it calls, read
	// positions.
	Positional bool
	// Recovering is a rule whose #recover can put an error value in the rule's value (the rule
	// itself or one it calls), or -1.
	Recovering int
	// Vars are the variables that the rule or a rule it calls reads, sorted.
	Vars []string
	// Memo reports that ordinary parses may memoize the rule; Transient, that only incremental
	// parses do.
	Memo, Transient bool
	// Missing reports that the rule or a rule it calls has a #missing insertion.
	Missing bool
	// Recovers reports that the rule or a rule it calls has a #recover whose expression is not
	// proven to succeed by the analysis of the recovery program without insertion (recoverCanFail),
	// anywhere in its body, lookaheads included: a parse from the rule without insertion may
	// recover, so its strict pass differs from its recovery pass. RecoversIns is the same fact for
	// the recovery program with insertion, by the insertion analysis; a parse from the rule with
	// insertion may also insert when the rule is Missing.
	Recovers, RecoversIns bool
	// Adoptable reports that a recovery pass without insertion of a batch parse or a stream may take
	// the strict pass's result of the rule for the evaluation that it replaces, with every later step
	// of the pass unchanged (adoptable); AdoptableIns is the same fact for a recovery pass with
	// insertion. The runtime still tests that the rule is linked to a rule of the strict program and
	// that the program memoizes it. The recovery passes of a Document do not read these facts.
	Adoptable, AdoptableIns bool
	// AnswersDeferred reports that such a pass may also take the strict pass's result, with a value,
	// for a call that it evaluates without storing the result: the rule is Adoptable and the grammar
	// has no left-recursion cycle in the pass (Cycle), whose comparisons of growing results could tell
	// one value taken twice from two values built. AnswersDeferredIns is the same fact for a pass
	// with insertion (AdoptableIns, CycleIns). A call that holds no value needs only Adoptable.
	AnswersDeferred, AnswersDeferredIns bool
}

// Cyclic reports a rule on a left-recursion cycle.
func (r *Rule) Cyclic() bool { return r.Cycle != 0 }

// Compute computes the facts of the module's rules. It sets the Rec and Leader policies of every
// rule to the computed facts and runs core.Analyze, so that the node attributes follow them. The
// rule references of the module must be valid. A non-nil control polls for cancellation.
func Compute(m *core.Module, control *cancel.Control) *Facts {
	c := newComputer(m, control)
	c.recursion()
	for _, r := range m.Rules {
		if r != nil {
			r.Policy.Rec, r.Policy.Leader = c.rules[c.canon[r.ID]].Rec, false
		}
	}
	core.Analyze(m)
	for _, id := range c.order {
		at := m.Rules[id].Body.Attrs()
		c.rules[id].Nullable, c.rules[id].NullableIns = at.Nullable, at.NullableIns
	}
	c.nullableEnd()
	c.canMatch()
	c.leftRecursion(insertionAnalysis)
	c.leftRecursion(strictAnalysis)
	c.leftRecursion(plainAnalysis)
	c.positional()
	c.recovering()
	c.vars()
	c.memo()
	c.adoptable()
	for _, r := range m.Rules {
		if r != nil {
			r.Policy.Leader = c.rules[c.canon[r.ID]].Leader
		}
	}
	core.Analyze(m)
	for _, r := range m.Rules {
		if r != nil && c.canon[r.ID] != r.ID {
			c.rules[r.ID] = c.rules[c.canon[r.ID]]
		}
	}
	return &Facts{Rules: c.rules, c: c}
}

// Query calls f with the facts of m, which Compute computes, and leaves m as it was: the Rec and
// Leader policies of its rules, and the node attributes that follow them (core.Analyze). The rules of
// a program derived for one kind of parse (the insertion and the strict program) have the leaders of
// that parse, which those of Compute, the leaders of a parse without insertion, would replace. f must
// ask the facts for what it needs, since they read the node attributes of Compute. A non-nil control
// polls for cancellation.
func Query(m *core.Module, control *cancel.Control, f func(*Facts)) {
	policies := make([]core.Policy, len(m.Rules))
	for i, r := range m.Rules {
		if r != nil {
			policies[i] = r.Policy
		}
	}
	defer func() { // also when control cancels the analysis
		changed := false
		for i, r := range m.Rules {
			if r == nil {
				continue
			}
			if p := policies[i]; r.Policy.Rec != p.Rec || r.Policy.Leader != p.Leader {
				r.Policy.Rec, r.Policy.Leader = p.Rec, p.Leader
				changed = true
			}
		}
		if changed {
			core.Analyze(m)
		}
	}()
	f(Compute(m, control))
}

// analysis is the parse that the left-recursion facts are computed for.
type analysis uint8

const (
	// plainAnalysis is a parse without token insertion, in which #recover recovers.
	plainAnalysis analysis = iota
	// insertionAnalysis is a parse with token insertion enabled.
	insertionAnalysis
	// strictAnalysis is the strict pass of a parse with recovery enabled: no token insertion, and
	// every #recover inert.
	strictAnalysis
)

// analysisOf returns the insertion analysis if ins holds and the plain one otherwise.
func analysisOf(ins bool) analysis {
	if ins {
		return insertionAnalysis
	}
	return plainAnalysis
}

type computer struct {
	m       *core.Module
	control *cancel.Control
	rules   []Rule
	// canon maps each rule ID to its rule: a twin's rule, or the rule itself.
	canon []int
	// order holds the IDs of the rules that are not twins, in order.
	order []int
	// calls holds, for each rule that is not a twin, the rules its body calls, at each call in
	// the order of the body (twins replaced by their rules).
	calls [][]int
	// sure holds the rules proven never to fail in a parse without token insertion, and sureIns
	// those in a parse with it (Rule.Succeeds and Rule.SucceedsIns). Without a Missing node the two
	// are one slice.
	sure, sureIns []bool
	// sureStrict holds those proven in the strict analysis (Rule.SucceedsStrict); without a Recover
	// node it is sure.
	sureStrict []bool
	// recovers reports that the module has a Recover node, so that the left calls of the strict
	// analysis may differ from those without token insertion.
	recovers bool
	// inserts reports that the module has a Missing node, so that the left calls with token
	// insertion enabled may differ from those without.
	inserts bool
}

func newComputer(m *core.Module, control *cancel.Control) *computer {
	c := &computer{m: m, control: control, rules: make([]Rule, len(m.Rules)), canon: make([]int, len(m.Rules)),
		calls: make([][]int, len(m.Rules)), sure: make([]bool, len(m.Rules))}
	for i := range c.canon {
		c.canon[i] = i
	}
	for _, r := range m.Rules {
		if r != nil && r.Twin != nil {
			c.canon[r.Twin.ID] = r.ID
		}
	}
	for _, r := range m.Rules {
		control.Poll()
		if r == nil || c.canon[r.ID] != r.ID {
			continue
		}
		c.order = append(c.order, r.ID)
		c.rules[r.ID].Recovering = -1
		core.Walk(r.Body, func(n core.Node) {
			if k, ok := c.callee(n); ok {
				c.calls[r.ID] = append(c.calls[r.ID], k)
			}
			switch n.(type) {
			case *core.Missing:
				c.inserts = true
			case *core.Recover:
				c.recovers = true
			}
		})
	}
	c.sureIns, c.sureStrict = c.sure, c.sure
	if c.inserts {
		c.sureIns = make([]bool, len(m.Rules))
	}
	if c.recovers {
		c.sureStrict = make([]bool, len(m.Rules))
	}
	return c
}

// proven returns the rules proven never to fail in a parse of the analysis a.
func (c *computer) proven(a analysis) []bool {
	switch a {
	case insertionAnalysis:
		return c.sureIns
	case strictAnalysis:
		return c.sureStrict
	}
	return c.sure
}

// callee returns the rule that n calls, if n is a call.
func (c *computer) callee(n core.Node) (int, bool) {
	switch n := n.(type) {
	case *core.Call:
		return c.canon[n.Rule], true
	case *core.Nest:
		return c.canon[n.Rule], true
	}
	return 0, false
}

// recursion sets Rec: a rule is on a cycle of calls when its component of the call graph has
// several rules or it calls itself.
func (c *computer) recursion() {
	for _, scc := range c.components(c.calls) {
		if len(scc) > 1 || slices.Contains(c.calls[scc[0]], scc[0]) {
			for _, id := range scc {
				c.rules[id].Rec = true
			}
		}
	}
}

// components returns the strongly connected components of the graph of edges, visiting the rules in
// order and their edges in order. A component comes after every component it reaches; the rules of
// a component are in the order they leave the stack.
func (c *computer) components(edges [][]int) [][]int {
	n := len(c.m.Rules)
	index, low := make([]int, n), make([]int, n)
	for i := range index {
		index[i] = -1
	}
	onStack := make([]bool, n)
	var stack []int
	var out [][]int
	next := 0
	var visit func(v int)
	visit = func(v int) {
		c.control.Poll()
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range edges[v] {
			if index[w] < 0 {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var scc []int
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			scc = append(scc, w)
			if w == v {
				break
			}
		}
		out = append(out, scc)
	}
	for _, id := range c.order {
		if index[id] < 0 {
			visit(id)
		}
	}
	return out
}

// leftRecursion computes the left calls, the rules that always succeed, the left-recursion cycles
// and their leaders of the analysis a. Left calls depend on which rules always succeed, and only a
// rule off every cycle is proven to; so the cycles and the proofs are refined together until the
// left calls no longer change. Each round only removes left calls, so the refinement ends. The
// insertion analysis computes the facts of a parse with token insertion enabled (LeftCallsIns,
// CycleIns, LeaderIns, MemberIns, SucceedsIns), the strict analysis those of a strict pass
// (LeftCallsStrict and the others), each with proofs of success of its own, and the plain analysis
// those of a parse without token insertion. Without a Missing node the insertion facts equal the
// plain ones, and without a Recover node the strict facts do; the plain run then copies them.
func (c *computer) leftRecursion(a analysis) {
	if a == insertionAnalysis && !c.inserts || a == strictAnalysis && !c.recovers {
		return // leftRecursion(plainAnalysis) copies its facts
	}
	sure := c.proven(a)
	clear(sure) // the analysis starts with no rule proven to succeed
	left := make([][]int, len(c.m.Rules))
	for _, id := range c.order {
		left[id] = c.leftCalls(c.m.Rules[id].Body, nil, a)
	}
	cyclic := make([]bool, len(c.m.Rules))
	var comps [][]int
	for {
		c.control.Poll()
		comps = c.components(left)
		clear(cyclic)
		for _, scc := range comps {
			if len(scc) > 1 || slices.Contains(left[scc[0]], scc[0]) {
				for _, id := range scc {
					cyclic[id] = true
				}
			}
		}
		c.succeeding(cyclic, a)
		changed := false
		next := make([][]int, len(c.m.Rules))
		for _, id := range c.order {
			next[id] = c.leftCalls(c.m.Rules[id].Body, nil, a)
			changed = changed || !slices.Equal(left[id], next[id])
		}
		if !changed {
			break
		}
		left = next
	}
	cycle := make([]int, len(c.m.Rules))
	leaders := make([]bool, len(c.m.Rules))
	for _, scc := range comps {
		if !cyclic[scc[0]] {
			continue
		}
		in := make([]bool, len(c.m.Rules))
		for _, id := range scc {
			in[id] = true
		}
		// Until every cycle passes through a leader, the rule declared first on any cycle that passes
		// through none becomes a leader.
		for {
			v := c.declaredFirstOnCycle(scc, left, in, leaders)
			if v < 0 {
				break
			}
			leaders[v] = true
		}
	}
	component := make([]int, len(c.m.Rules))
	for i, scc := range comps {
		for _, id := range scc {
			component[id] = i
		}
	}
	number := make([]int, len(comps)) // of the cycle of each component
	cycles := 0
	for _, id := range c.order { // declaration order
		if !cyclic[id] {
			continue
		}
		if number[component[id]] == 0 {
			cycles++
			number[component[id]] = cycles
		}
		cycle[id] = number[component[id]]
	}
	for _, id := range c.order {
		r := &c.rules[id]
		switch a {
		case insertionAnalysis:
			r.LeftCallsIns, r.CycleIns, r.LeaderIns, r.MemberIns = left[id], cycle[id], leaders[id], cyclic[id] && !leaders[id]
			r.SucceedsIns = sure[id]
			continue
		case strictAnalysis:
			r.LeftCallsStrict, r.CycleStrict, r.LeaderStrict, r.MemberStrict = left[id], cycle[id], leaders[id], cyclic[id] && !leaders[id]
			r.SucceedsStrict = sure[id]
			continue
		}
		r.LeftCalls, r.Cycle, r.Leader, r.Member = left[id], cycle[id], leaders[id], cyclic[id] && !leaders[id]
		r.Succeeds = sure[id]
		if !c.inserts {
			r.LeftCallsIns, r.CycleIns, r.LeaderIns, r.MemberIns = r.LeftCalls, r.Cycle, r.Leader, r.Member
			r.SucceedsIns = r.Succeeds
		}
		if !c.recovers {
			r.LeftCallsStrict, r.CycleStrict, r.LeaderStrict, r.MemberStrict = r.LeftCalls, r.Cycle, r.Leader, r.Member
			r.SucceedsStrict = r.Succeeds
		}
	}
}

// declaredFirstOnCycle returns the rule declared first among the rules of the component scc that lie
// on a cycle of left calls passing through no leader, or -1 if there is none. The cycles are those of
// the graph restricted to the component's rules that are not leaders.
func (c *computer) declaredFirstOnCycle(scc []int, edges [][]int, in, leaders []bool) int {
	sub := make([][]int, len(c.m.Rules))
	for _, v := range scc {
		if leaders[v] {
			continue
		}
		for _, w := range edges[v] {
			if in[w] && !leaders[w] {
				sub[v] = append(sub[v], w)
			}
		}
	}
	onCycle := make([]bool, len(c.m.Rules))
	for _, comp := range c.components(sub) {
		switch {
		case len(comp) > 1:
			for _, v := range comp {
				onCycle[v] = true
			}
		case slices.Contains(sub[comp[0]], comp[0]):
			onCycle[comp[0]] = true
		}
	}
	for _, v := range c.order { // declaration order
		if in[v] && onCycle[v] {
			return v
		}
	}
	return -1
}

// succeeding sets the rules proven to succeed in the analysis a (proven) to the rules off the
// cyclic ones whose bodies always succeed, the least fixed point.
func (c *computer) succeeding(cyclic []bool, a analysis) {
	sure := c.proven(a)
	clear(sure)
	for changed := true; changed; {
		c.control.Poll()
		changed = false
		for _, id := range c.order {
			if !cyclic[id] && !sure[id] && c.alwaysSucceeds(c.m.Rules[id].Body, a) {
				sure[id], changed = true, true
			}
		}
	}
}

// leftCalls appends to acc the rules that n may call before it consumes input in the analysis a. A
// sequence goes on past an item only if the item is nullable (NullableIns in the insertion
// analysis); a choice, past an alternative only if it can fail; a
// recovery's skip runs only if its body can fail, and never in the strict analysis, where a
// recovery is inert; a repetition of at most zero iterations calls
// nothing. An Operators Rule may call its skip line, its operands up to one that always succeeds and
// its prefix operators, and, when some operand is nullable (NullableIns in the insertion analysis),
// its infix and postfix operators: an operand that matched empty leaves them to be tried where the
// rule started.
func (c *computer) leftCalls(n core.Node, acc []int, a analysis) []int {
	c.atStart(n, a, func(x core.Node) {
		if k, ok := c.callee(x); ok {
			acc = append(acc, k)
		}
	})
	return acc
}

// atStart calls f for each call and each repetition that n may evaluate before it consumes input in
// the analysis a, in the order of leftCalls, which describes the walk; a repetition comes before what
// its element evaluates.
func (c *computer) atStart(n core.Node, a analysis, f func(core.Node)) {
	c.control.Poll()
	switch n := n.(type) {
	case *core.Call, *core.Nest:
		f(n)
	case *core.Seq:
		for _, it := range n.Items {
			c.atStart(it, a, f)
			if !c.nullable(it, a == insertionAnalysis) {
				break
			}
		}
	case *core.Choice:
		for _, alt := range n.Alts {
			c.atStart(alt.Body, a, f)
			if c.alwaysSucceeds(alt.Body, a) {
				break
			}
		}
	case *core.Repeat:
		f(n)
		if n.Max != 0 {
			c.atStart(n.Body, a, f)
		}
	case *core.Recover:
		c.atStart(n.Body, a, f)
		if a != strictAnalysis && !c.alwaysSucceeds(n.Body, a) {
			c.atStart(n.Skip, a, f)
		}
	case *core.OperatorsRule:
		if n.Skip != nil {
			c.atStart(n.Skip.Body, a, f)
		}
		for _, l := range n.Operands {
			c.atStart(l.Body, a, f)
			if c.alwaysSucceeds(l.Body, a) {
				break
			}
		}
		// The same nullability is read from the stored attributes in leftBindings (errors.go); the
		// corpus test TestOperatorLineAttributesAgreeWithFacts pins that they agree on every line.
		nullOperand := slices.ContainsFunc(n.Operands, func(l *core.OpLine) bool { return c.nullable(l.Body, a == insertionAnalysis) })
		for _, op := range n.Ops {
			if op.Kind == "prefix" || nullOperand {
				c.atStart(op.Line.Body, a, f)
			}
		}
	case *core.Opt, *core.Look, *core.Text, *core.Drop, *core.Capture, *core.Label, *core.Stream, *core.Terminal:
		for _, x := range core.Children(n) {
			c.atStart(x, a, f)
		}
	}
}

// alwaysSucceeds reports a proof that n cannot fail, at any position, in a parse of the analysis a,
// with the rules that proven(a) holds. A recovery succeeds by its skip in no analysis that the proof
// relies on, so the proof holds in the strict analysis too. Errors
// that end the parse are not failures.
func (c *computer) alwaysSucceeds(n core.Node, a analysis) bool {
	c.control.Poll()
	switch n := n.(type) {
	case *core.Lit:
		return n.Text == ""
	case *core.Succeed, *core.Cut:
		return true
	case *core.Call:
		// A call that names a level (Call.Level) is sure exactly when the rule's operand is: the
		// operators only extend an operand that has already succeeded, and a prefix operator needs
		// its token, so the rule's fact holds at every level.
		return c.proven(a)[c.canon[n.Rule]]
	case *core.Seq:
		for _, it := range n.Items {
			if !c.alwaysSucceeds(it, a) {
				return false
			}
		}
		return true
	case *core.Choice:
		for _, alt := range n.Alts {
			if c.alwaysSucceeds(alt.Body, a) {
				return true
			}
			if c.looseCut(alt.Body) {
				return false // it may fail after committing the choice
			}
		}
	case *core.Opt:
		return !c.looseCut(n.Body) || c.alwaysSucceeds(n.Body, a)
	case *core.Repeat:
		if n.Max == 0 {
			return n.Min == 0
		}
		if n.Min == 0 {
			return !c.looseCut(n.Body) || c.alwaysSucceeds(n.Body, a)
		}
		// A repetition ends at its first empty iteration, so a body that always succeeds proves
		// no minimum above one.
		return n.Min == 1 && c.alwaysSucceeds(n.Body, a)
	case *core.Look:
		if n.Neg {
			return c.alwaysFails(n.Body, a)
		}
		return c.alwaysSucceeds(n.Body, a)
	case *core.Capture:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Text:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Drop:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Label:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Recover:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Stream:
		return c.alwaysSucceeds(n.Repeat, a)
	case *core.Terminal:
		return c.alwaysSucceeds(n.Body, a)
	case *core.Scan:
		// A scan is a repetition of a node that consumes a character (Repeat above).
		return n.Min == 0
	}
	return false
}

// recoverCanFail reports that the expression of the recovery n is not proven to succeed by the
// analysis a of a recovery program, without insertion or with it. Those analyses count the calls of
// skips as left calls, since a skip can close a left-recursion cycle that only the recovery pass
// grows, on which the expression can read a failing seed; the strict analysis, in which the skip
// makes no call, may prove more.
func (c *computer) recoverCanFail(n *core.Recover, a analysis) bool {
	return !c.alwaysSucceeds(n.Body, a)
}

// succeedsEveryMode reports a proof that n cannot fail at any position in a parse with token
// insertion enabled and in one without it: the proof that a fact holding for both parses needs.
func (c *computer) succeedsEveryMode(n core.Node) bool {
	return c.alwaysSucceeds(n, plainAnalysis) && (!c.inserts || c.alwaysSucceeds(n, insertionAnalysis))
}

// alwaysFails reports a proof that n cannot succeed, in a parse of the analysis a (alwaysSucceeds).
func (c *computer) alwaysFails(n core.Node, a analysis) bool {
	c.control.Poll()
	switch n := n.(type) {
	case *core.FailNode:
		return true
	case *core.Look:
		if n.Neg {
			return c.alwaysSucceeds(n.Body, a)
		}
		return c.alwaysFails(n.Body, a)
	case *core.Seq:
		for _, it := range n.Items {
			if c.alwaysFails(it, a) {
				return true
			}
		}
	case *core.Choice:
		for _, alt := range n.Alts {
			if !c.alwaysFails(alt.Body, a) {
				return false
			}
		}
		return true
	case *core.Capture:
		return c.alwaysFails(n.Body, a)
	case *core.Text:
		return c.alwaysFails(n.Body, a)
	case *core.Drop:
		return c.alwaysFails(n.Body, a)
	case *core.Label:
		return c.alwaysFails(n.Body, a)
	case *core.Stream:
		return c.alwaysFails(n.Repeat, a)
	case *core.Terminal:
		return c.alwaysFails(n.Body, a)
	}
	return false
}

// looseCut reports a cut in n that can commit the enclosing choice, option or repetition: one
// outside nested choices, options, repetitions, lookaheads and calls. A recovery's skip runs in the
// scope of its body. It does not poll; see computer.looseCut.
func looseCut(n core.Node) bool {
	var c computer
	return c.looseCut(n)
}

// looseCut is the package's looseCut, polling the control of c at each node it visits.
func (c *computer) looseCut(n core.Node) bool {
	c.control.Poll()
	switch n := n.(type) {
	case *core.Cut:
		return true
	case *core.Seq:
		return slices.ContainsFunc(n.Items, c.looseCut)
	case *core.Capture, *core.Text, *core.Drop, *core.Label, *core.Recover, *core.Terminal:
		return slices.ContainsFunc(core.Children(n), c.looseCut)
	}
	return false
}

// positional sets Positional: a rule whose actions or predicates read .Start or .End, or that calls
// such a rule.
func (c *computer) positional() {
	set := make([]bool, len(c.m.Rules))
	for _, id := range c.order {
		c.actionExprs(c.m.Rules[id], func(t core.ActionExpr) {
			if m, ok := t.(*core.Member); ok && (m.Name == "Start" || m.Name == "End") {
				set[id] = true
			}
		})
	}
	c.propagate(set)
	for _, id := range c.order {
		c.rules[id].Positional = set[id]
	}
}

// action expressions calls f for every action expression of the rule: its action, its predicates and bindings, and the actions
// of its Operators Rule lines, with their subexpressions.
func (c *computer) actionExprs(r *core.Rule, f func(core.ActionExpr)) {
	core.WalkActionExpr(r.Finish.Action, f)
	core.Walk(r.Body, func(n core.Node) {
		c.control.Poll()
		switch n := n.(type) {
		case *core.Pred:
			core.WalkActionExpr(n.Action, f)
		case *core.BindNode:
			core.WalkActionExpr(n.Action, f)
		case *core.OperatorsRule:
			for _, l := range n.Lines() {
				core.WalkActionExpr(l.Action, f)
			}
		}
	})
}

// propagate adds to set every rule that calls a rule of set, directly or not.
func (c *computer) propagate(set []bool) {
	for changed := true; changed; {
		c.control.Poll()
		changed = false
		for _, id := range c.order {
			if !set[id] && slices.ContainsFunc(c.calls[id], func(k int) bool { return set[k] }) {
				set[id], changed = true, true
			}
		}
	}
}

// recovering sets Recovering: a rule with a #recover whose error value can reach its value, or a
// rule it calls where the value can reach it. Recoveries and calls inside lookaheads and Operators
// Rule skip lines do not count: their values do not reach the rule's value, and their ends discard
// the recovered errors. Neither does #missing, which a lookahead disables.
func (c *computer) recovering() {
	calls := make([][]int, len(c.m.Rules))
	for _, id := range c.order {
		var walk func(n core.Node)
		walk = func(n core.Node) {
			c.control.Poll()
			switch n := n.(type) {
			case *core.Look:
				return
			case *core.Recover:
				c.rules[id].Recovering = id
			case *core.OperatorsRule:
				for _, l := range n.Operands {
					walk(l.Body)
				}
				for _, op := range n.Ops {
					walk(op.Line.Body)
				}
				return
			}
			if k, ok := c.callee(n); ok {
				calls[id] = append(calls[id], k)
			}
			for _, x := range core.Children(n) {
				walk(x)
			}
		}
		walk(c.m.Rules[id].Body)
	}
	for changed := true; changed; {
		c.control.Poll()
		changed = false
		for _, id := range c.order {
			if c.rules[id].Recovering >= 0 {
				continue
			}
			for _, k := range calls[id] {
				if w := c.rules[k].Recovering; w >= 0 {
					c.rules[id].Recovering, changed = w, true
					break
				}
			}
		}
	}
}

// vars sets Vars: the variables that the action expressions of the rule or of a rule it calls read.
func (c *computer) vars() {
	direct := make([]map[string]bool, len(c.m.Rules))
	some := false
	for _, id := range c.order {
		c.actionExprs(c.m.Rules[id], func(t core.ActionExpr) {
			if v, ok := t.(*core.VarRef); ok {
				if direct[id] == nil {
					direct[id] = map[string]bool{}
				}
				direct[id][v.Name], some = true, true
			}
		})
	}
	if !some {
		return
	}
	// Components come after the components they reach, so the variables of the callees outside a
	// component are known when it is reached; the rules of a component read the same variables.
	for _, scc := range c.components(c.calls) {
		all := map[string]bool{}
		for _, id := range scc {
			for v := range direct[id] {
				all[v] = true
			}
			for _, k := range c.calls[id] {
				for _, v := range c.rules[k].Vars {
					all[v] = true
				}
			}
		}
		if len(all) == 0 {
			continue
		}
		names := make([]string, 0, len(all))
		for v := range all {
			names = append(names, v)
		}
		slices.Sort(names)
		for _, id := range scc {
			c.rules[id].Vars = names
		}
	}
}

// memo sets the memo policy. Every rule but a leader, whose growth the runtime owns, may be
// memoized. Ordinary parses do not memoize a transient rule: one that calls no rule, or that is
// called at fewer than two places, unless it is a start rule on a cycle of rules that are each
// called at one place, which a parse can enter without a call. A rule is Missing when it or a
// rule it calls has a #missing insertion, and Recovers when it or a rule it calls has a #recover
// whose expression can fail.
func (c *computer) memo() {
	refs := make([]int, len(c.m.Rules))
	caller := make([]int, len(c.m.Rules))
	for _, id := range c.order {
		for _, k := range c.calls[id] {
			refs[k]++
			caller[k] = id
		}
	}
	start := make([]bool, len(c.m.Rules))
	for _, id := range c.m.Starts {
		start[c.canon[id]] = true
	}
	// selfCalled reports that following the one caller of each rule from id leads back to id.
	selfCalled := func(id int) bool {
		seen := map[int]bool{}
		for r := id; refs[r] == 1 && !seen[r]; r = caller[r] {
			seen[r] = true
			if caller[r] == id {
				return true
			}
		}
		return false
	}
	missing, recovers, recoversIns := make([]bool, len(c.m.Rules)), make([]bool, len(c.m.Rules)), make([]bool, len(c.m.Rules))
	for _, id := range c.order {
		r := &c.rules[id]
		r.Memo = !r.Leader
		r.Transient = len(c.calls[id]) == 0 || refs[id] < 2 && !(start[id] && selfCalled(id))
		core.Walk(c.m.Rules[id].Body, func(n core.Node) {
			switch n := n.(type) {
			case *core.Missing:
				missing[id] = true
			case *core.Recover:
				recovers[id] = recovers[id] || c.recoverCanFail(n, plainAnalysis)
				recoversIns[id] = recoversIns[id] || c.recoverCanFail(n, insertionAnalysis)
			}
		})
	}
	c.propagate(missing)
	c.propagate(recovers)
	c.propagate(recoversIns)
	for _, id := range c.order {
		c.rules[id].Missing, c.rules[id].Recovers, c.rules[id].RecoversIns = missing[id], recovers[id], recoversIns[id]
	}
}

// adoptable sets Adoptable, AnswersDeferred and their forms with insertion. A rule is adoptable in a recovery pass when
//
//   - it is pass-independent there: it does not recover (Recovers, RecoversIns) and, with insertion,
//     is not Missing;
//   - the pass memoizes it;
//   - it is quiet in the pass: its evaluation makes no call of a rule that the pass memoizes, which
//     would store an entry or record a first call, and, in a pass without insertion, holds no
//     repetition, which could record a walk. A pass with insertion keeps no such records;
//   - if the recovery program has a left-recursion cycle, it is also quiet in the strict program,
//     with no repetition. The strict result then shares no object with another value, so the
//     comparisons of growing results see it as they see a value that the pass builds.
//
// The test reads the text of the rules alone: a skip that never runs counts, and so does a
// repetition that keeps no record. It is therefore the same on every backend, as the units of a
// recovery pass depend on it.
func (c *computer) adoptable() {
	memo, memoIns, memoStrict := make([]bool, len(c.m.Rules)), make([]bool, len(c.m.Rules)), make([]bool, len(c.m.Rules))
	cycle, cycleIns := false, false
	for _, id := range c.order {
		r := &c.rules[id]
		memo[id], memoIns[id] = r.Leader || !r.Transient, r.LeaderIns || !r.Transient
		// The strict program memoizes the leaders of the program without insertion too, which the
		// strict analysis may not make leaders (check.Options.StrictPass).
		memoStrict[id] = memo[id] || r.LeaderStrict
		cycle, cycleIns = cycle || r.Cycle != 0, cycleIns || r.CycleIns != 0
	}
	quiet, quietIns, quietStrict := c.quiet(memo, false), c.quiet(memoIns, true), c.quiet(memoStrict, false)
	for _, id := range c.order {
		r := &c.rules[id]
		r.Adoptable = !r.Recovers && memo[id] && quiet[id] && (!cycle || quietStrict[id])
		r.AdoptableIns = !r.RecoversIns && !r.Missing && memoIns[id] && quietIns[id] && (!cycleIns || quietStrict[id])
		r.AnswersDeferred, r.AnswersDeferredIns = r.Adoptable && !cycle, r.AdoptableIns && !cycleIns
	}
}

// quiet returns the rules whose bodies, with those of the rules that they reach through calls of
// rules outside memo, hold no call of a rule of memo and, unless repeats, no repetition (*, + or
// #repeat; an option is none).
func (c *computer) quiet(memo []bool, repeats bool) []bool {
	loud := make([]bool, len(c.m.Rules))
	for _, id := range c.order {
		loud[id] = slices.ContainsFunc(c.calls[id], func(k int) bool { return memo[k] })
		if !repeats && !loud[id] {
			core.Walk(c.m.Rules[id].Body, func(n core.Node) {
				switch n.(type) {
				case *core.Repeat, *core.Scan:
					loud[id] = true
				}
			})
		}
	}
	// A rule that calls a loud rule is loud: the called rule is memoized, or its body is part of
	// the evaluation.
	c.propagate(loud)
	for id := range loud {
		loud[id] = !loud[id]
	}
	return loud
}
