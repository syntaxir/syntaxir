// Package fastsubset decides which entry points of a generated Go parser get the fast tier of
// mechanism G480, and in what form its predicates, captures and left recursion run there (design
// records 092 and 098, stages F1 and F2). It is a pure analysis of the Core IR module of the
// recognizer's table: it reads the rules, their calls and their action expressions, and decides
// nothing at run time.
//
// An entry point is eligible when no rule that its start rule reaches has a construct outside the
// subset. Outside it are a left-recursion leader that is not eligible, an Operators Rule, a cut, a
// binding, a variable, #recover, a #missing literal and a predicate outside the in-place fragment. An entry point
// that is not eligible keeps the exact tier only, and the analysis names each construct that keeps it
// there (Blocker).
//
// A leader is eligible when its growth has the shape of core.GrowthShape, the inline form included, and
// none of its step rules is a start rule: the growth is then a loop that keeps the end of the current
// result in a local, which the left calls read (Leaders, Steps). A step rule that the parse enters as its
// start rule would make its left call outside any growth, which needs a second lowering of the rule.
//
// The in-place fragment is that of record 098: Boolean expressions over text($x), len($x) of a
// string node or a list node, $x == nil and $x != nil, literals, comparisons of two strings or two
// integers, Boolean == and !=, &&, || and !, and integer +, -, * and unary -, with / and % by a
// non-zero constant. Every capture that such a predicate reads is held as offsets, which requires
// that building its value runs no action at any depth (Offsets). A predicate that reads a capture
// that cannot be held so, or that has any other form, is outside the fragment: in stage F1 it keeps
// the entry point exact-only, since the evaluator path of record 098 comes with stage F3.
//
// The offsets stand for the value only where the value is a node over the whole match of the
// capture, never nil once the capture is set: a string node or a list node (Shape). So text($x) and
// the nil tests read only such captures; a capture of an option, a sequence or a rule whose value is
// an element of its match keeps its predicate outside the fragment. len($x) of a list node is the
// iteration count of the repetition, which the function that runs it counts: so it is in place only
// for a capture of a repetition itself, not of a rule that returns one.
package fastsubset

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
)

// Construct is a kind of construct outside the fast tier's subset.
type Construct string

// The constructs outside the subset of stages F1 and F2.
const (
	// LeftRecursion is a left-recursion leader that is not eligible, or the entry of a parse at a step
	// rule of an eligible one.
	LeftRecursion Construct = "left recursion"
	// OperatorsRule is an Operators Rule (stage 5 of record 092).
	OperatorsRule Construct = "Operators Rule"
	// Cut is #cut, which record 092 does not lower.
	Cut Construct = "#cut"
	// Binding is a binding of a variable (stage F4 of record 098).
	Binding Construct = "binding"
	// Variable is a read of a variable, by a rule or the rules it calls (stage F4 of record 098).
	Variable Construct = "variable"
	// Recover is an expression with #recover, whose errors are those of the exact tier.
	Recover Construct = "#recover"
	// Missing is a #missing literal, whose lowering without insertion no record states yet.
	Missing Construct = "#missing"
	// Predicate is a predicate outside the in-place fragment, or over a capture that cannot be held as
	// offsets (the evaluator path, stage F3 of record 098).
	Predicate Construct = "predicate outside the in-place fragment"
)

// Blocker is a construct that keeps an entry point exact-only.
type Blocker struct {
	// Rule is the name of the rule whose body holds the construct.
	Rule string
	// Construct is the kind of construct.
	Construct Construct
	// Detail says which occurrence and, for a predicate, why it is outside the fragment.
	Detail string
}

func (b Blocker) String() string {
	if b.Detail == "" {
		return fmt.Sprintf("%s in rule %s", b.Construct, b.Rule)
	}
	return fmt.Sprintf("%s in rule %s: %s", b.Construct, b.Rule, b.Detail)
}

// Verdict is the decision for one entry point.
type Verdict struct {
	// Start is the name of the start rule of the entry point.
	Start string
	// Blockers are the constructs that keep it exact-only, by rule ID and then in the preorder of each
	// rule's body; none for an eligible entry point.
	Blockers []Blocker
}

// Eligible reports whether the entry point gets the fast tier.
func (v Verdict) Eligible() bool { return len(v.Blockers) == 0 }

// LenKind is how len($x) of a capture held as offsets is computed in place, and the shape of the
// value of a capture (Shape).
type LenKind uint8

const (
	// LenNone: len of the capture is not taken in place. Its value is a tuple or of another shape,
	// whose length counts its elements that have a value.
	LenNone LenKind = iota
	// LenString: the value is a string node. len is the end less the start in the position unit:
	// under CodePoints, less the continuation bytes between them.
	LenString
	// LenList: the value is a list node with one element per iteration. len is the number of
	// iterations.
	LenList
)

func (k LenKind) String() string {
	switch k {
	case LenString:
		return "string"
	case LenList:
		return "list"
	}
	return "none"
}

// Analysis is the result of Analyze.
type Analysis struct {
	m *core.Module
	// local holds the blockers of each rule's own body, by rule ID.
	local [][]Blocker
	// InPlace holds the predicates of the module that are in the fragment, each with the captures it
	// reads.
	InPlace map[*core.Pred][]*core.Capture
	// Offsets holds the captures that an in-place predicate reads, which the fast tier holds as
	// offsets, with how len of each is computed: LenNone for a capture whose len no predicate takes.
	Offsets map[*core.Capture]LenKind
	// Leaders holds the growth shapes of the eligible leaders, by rule ID, and Steps the leader of each of
	// their step rules, by the step rule's ID.
	Leaders map[int]core.GrowthShape
	Steps   map[int]int
}

// Analyze analyzes the module m, whose call graph and attributes are set (core.Analyze).
func Analyze(m *core.Module) *Analysis {
	a := &Analysis{m: m, local: make([][]Blocker, len(m.Rules)), InPlace: map[*core.Pred][]*core.Capture{}, Offsets: map[*core.Capture]LenKind{},
		Leaders: map[int]core.GrowthShape{}, Steps: map[int]int{}}
	shapes := m.GrowthShapes(true)
	for id, g := range shapes {
		if a.startStep(g) != nil {
			continue
		}
		a.Leaders[id] = g
		for _, b := range g.Steps {
			a.Steps[b] = id
		}
	}
	actions := a.actionClosure()
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		if r.Policy.Leader {
			a.leader(r, shapes)
		}
		a.rule(r, actions)
	}
	return a
}

// startStep returns a step rule of the growth g that is a start rule of the module, or nil.
func (a *Analysis) startStep(g core.GrowthShape) *core.Rule {
	for _, b := range g.Steps {
		if slices.Contains(a.m.Starts, b) {
			return a.m.Rules[b]
		}
	}
	return nil
}

// leader records the blocker of the leader r if it is not eligible, where shapes are the growth shapes
// of the leaders of the module.
func (a *Analysis) leader(r *core.Rule, shapes map[int]core.GrowthShape) {
	if _, ok := a.Leaders[r.ID]; ok {
		return
	}
	why := "the leader does not have the shape of an eligible growth"
	if g, ok := shapes[r.ID]; ok {
		why = fmt.Sprintf("the step rule %s of the leader is a start rule", a.startStep(g).Name)
	}
	a.local[r.ID] = append(a.local[r.ID], Blocker{Rule: r.Name, Construct: LeftRecursion, Detail: why})
}

// Entry returns the verdict for the entry point whose start rule is start: the blockers of every
// rule that start reaches through calls, itself included.
func (a *Analysis) Entry(start int) Verdict {
	v := Verdict{Start: a.m.Rules[start].Name}
	if l, ok := a.Steps[start]; ok {
		v.Blockers = append(v.Blockers, Blocker{Rule: v.Start, Construct: LeftRecursion,
			Detail: fmt.Sprintf("the parse enters a step rule of the leader %s", a.m.Rules[l].Name)})
	}
	for _, id := range a.reach(start) {
		v.Blockers = append(v.Blockers, a.local[id]...)
	}
	return v
}

// reach returns the IDs of the rules that start reaches through calls, itself included, in
// increasing order.
func (a *Analysis) reach(start int) []int {
	seen := make([]bool, len(a.m.Rules))
	stack := []int{start}
	seen[start] = true
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, c := range a.m.Calls[r] {
			if !seen[c] {
				seen[c] = true
				stack = append(stack, c)
			}
		}
	}
	var ids []int
	for id, ok := range seen {
		if ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// actionClosure reports, for each rule by ID, whether evaluating it can run an action at any depth:
// the rule has a value action, an Operators Rule line of it has one, or a rule that it calls,
// directly or not, can. An inline action is the call of a hidden rule with a value action, so it is
// covered as such.
func (a *Analysis) actionClosure() []bool {
	m := a.m
	acts := make([]bool, len(m.Rules))
	for i, r := range m.Rules {
		if r == nil {
			continue
		}
		if r.Finish.Kind == core.FinishAction {
			acts[i] = true
		}
		if o, ok := r.Body.(*core.OperatorsRule); ok {
			for _, l := range o.Lines() {
				if l.Action != nil {
					acts[i] = true
				}
			}
		}
	}
	// A fixpoint over the reverse call graph: a rule that calls one that runs an action runs one.
	for changed := true; changed; {
		changed = false
		for i := range m.Rules {
			if acts[i] {
				continue
			}
			for _, c := range m.Calls[i] {
				if acts[c] {
					acts[i], changed = true, true
					break
				}
			}
		}
	}
	return acts
}

// scope is a capture scope of the walk of a rule: the rule body, a Nest or one iteration of a
// repetition. caps holds the captures made in it, by slot.
type scope struct {
	caps map[int][]*core.Capture
}

// rule records the blockers of r's own body and the in-place predicates and offset captures in it.
func (a *Analysis) rule(r *core.Rule, actions []bool) {
	add := func(c Construct, detail string) {
		a.local[r.ID] = append(a.local[r.ID], Blocker{Rule: r.Name, Construct: c, Detail: detail})
	}
	if len(r.Policy.Vars) > 0 {
		add(Variable, fmt.Sprintf("reads %v", r.Policy.Vars))
	}
	if _, ok := r.Body.(*core.OperatorsRule); ok {
		add(OperatorsRule, "")
		return
	}
	// The captures of each scope are collected first, so that a predicate can read a capture made
	// after it in the body (one of an earlier iteration never: each iteration is a scope).
	var preds []struct {
		p *core.Pred
		s *scope
	}
	var walk func(n core.Node, s *scope)
	walk = func(n core.Node, s *scope) {
		switch x := n.(type) {
		case *core.Cut:
			add(Cut, "")
		case *core.BindNode:
			add(Binding, fmt.Sprintf("binds %s", x.Var))
		case *core.Recover:
			add(Recover, "")
		case *core.Missing:
			add(Missing, fmt.Sprintf("the literal %q", x.Lit.Text))
		case *core.Call:
			if x.Level != 0 {
				add(OperatorsRule, "a call restricted to a binding level")
			}
		case *core.Pred:
			preds = append(preds, struct {
				p *core.Pred
				s *scope
			}{x, s})
		case *core.Capture:
			s.caps[x.Slot] = append(s.caps[x.Slot], x)
		case *core.Repeat:
			walk(x.Body, &scope{caps: map[int][]*core.Capture{}})
			return
		case *core.Nest:
			walk(x.Body, &scope{caps: map[int][]*core.Capture{}})
			return
		}
		for _, c := range core.Children(n) {
			walk(c, s)
		}
	}
	walk(r.Body, &scope{caps: map[int][]*core.Capture{}})
	for _, ps := range preds {
		caps, why := a.fragment(ps.p, ps.s, actions)
		if why != "" {
			add(Predicate, fmt.Sprintf("{%s}: %s", core.ActionExprString(ps.p.Action), why))
			continue
		}
		a.InPlace[ps.p] = caps
	}
}

// kind is the type of an expression of the fragment.
type kind uint8

const (
	kindNone kind = iota
	kindString
	kindInt
	kindBool
	kindNil
)

// fragment decides whether the predicate p, whose captures are those of the scope s, is in the
// in-place fragment. It returns the captures that p reads, which it adds to Offsets, or the reason
// why p is outside the fragment.
func (a *Analysis) fragment(p *core.Pred, s *scope, actions []bool) ([]*core.Capture, string) {
	f := &fragmentCheck{a: a, s: s, actions: actions, lens: map[*core.Capture]LenKind{}}
	if k := f.expr(p.Action); f.why == "" && k != kindBool {
		f.why = "its value is not a Boolean of the fragment"
	}
	if f.why != "" {
		return nil, f.why
	}
	for _, c := range f.caps {
		k := a.Offsets[c]
		if l, ok := f.lens[c]; ok {
			k = l
		}
		a.Offsets[c] = k
	}
	return f.caps, ""
}

// fragmentCheck is the check of one predicate against the fragment.
type fragmentCheck struct {
	a       *Analysis
	s       *scope
	actions []bool
	caps    []*core.Capture
	lens    map[*core.Capture]LenKind
	why     string
}

func (f *fragmentCheck) fail(format string, args ...any) kind {
	if f.why == "" {
		f.why = fmt.Sprintf(format, args...)
	}
	return kindNone
}

// slot returns the captures of the slot that t reads, after checking that each can be held as
// offsets, or nil with the reason set.
func (f *fragmentCheck) slot(t core.ActionExpr) []*core.Capture {
	ref, ok := t.(*core.SlotRef)
	if !ok {
		f.fail("%s is not a capture", core.ActionExprString(t))
		return nil
	}
	caps := f.s.caps[ref.Slot]
	if len(caps) == 0 {
		f.fail("no capture of $%s in its scope", ref.Name)
		return nil
	}
	for _, c := range caps {
		if f.a.runsAction(c, f.actions) {
			f.fail("building $%s runs an action", ref.Name)
			return nil
		}
		if c.Project != "" {
			f.fail("$%s is a projected repetition", ref.Name)
			return nil
		}
		if !slices.Contains(f.caps, c) {
			f.caps = append(f.caps, c)
		}
	}
	return caps
}

// whole reports whether each capture of caps, which slot returned, has a value that its offsets stand
// for, a node over its whole match that is never nil (Shape), for the operation op; it sets the
// reason if not, or if caps is nil.
func (f *fragmentCheck) whole(caps []*core.Capture, op string) bool {
	if caps == nil {
		return false
	}
	for _, c := range caps {
		if Shape(f.a.m, c) == LenNone {
			f.fail("%s of $%s, whose value is no string node or list node", op, c.Name)
			return false
		}
	}
	return true
}

// expr returns the kind of t in the fragment, or kindNone with the reason set.
func (f *fragmentCheck) expr(t core.ActionExpr) kind {
	if f.why != "" {
		return kindNone
	}
	switch t := t.(type) {
	case *core.Const:
		switch t.Value.(type) {
		case string:
			return kindString
		case int:
			return kindInt
		case bool:
			return kindBool
		case nil:
			return kindNil
		}
		return f.fail("the constant %v", t.Value)
	case *core.Builtin:
		if len(t.Args) != 1 {
			return f.fail("the call of %s", t.Func)
		}
		switch t.Func {
		case "text":
			if !f.whole(f.slot(t.Args[0]), "text") {
				return kindNone
			}
			return kindString
		case "len":
			caps := f.slot(t.Args[0])
			if caps == nil {
				return kindNone
			}
			var k LenKind
			for i, c := range caps {
				l := Shape(f.a.m, c)
				if l == LenNone {
					return f.fail("len of $%s, whose value is no string node or list node", c.Name)
				}
				if _, direct := c.Body.(*core.Repeat); l == LenList && (!direct || c.Text) {
					return f.fail("len of $%s, a list node that no repetition of the capture itself builds, whose iterations the fast tier does not count", c.Name)
				}
				if i > 0 && l != k {
					return f.fail("len of $%s, whose captures differ in kind", c.Name)
				}
				k = l
			}
			for _, c := range caps {
				f.lens[c] = k
			}
			return kindInt
		}
		return f.fail("the built-in %s", t.Func)
	case *core.Unary:
		x := f.expr(t.X)
		switch {
		case t.Op == "!" && x == kindBool:
			return kindBool
		case t.Op == "-" && x == kindInt:
			return kindInt
		}
		return f.fail("the operator %s", t.Op)
	case *core.Binary:
		return f.binary(t)
	}
	return f.fail("%s", core.ActionExprString(t))
}

// binary returns the kind of the binary operation t in the fragment.
func (f *fragmentCheck) binary(t *core.Binary) kind {
	// $x == nil and $x != nil compare a capture, not its value.
	if t.Op == "==" || t.Op == "!=" {
		if isNil(t.R) {
			if !f.whole(f.slot(t.L), "the nil test") {
				return kindNone
			}
			return kindBool
		}
		if isNil(t.L) {
			if !f.whole(f.slot(t.R), "the nil test") {
				return kindNone
			}
			return kindBool
		}
	}
	l, r := f.expr(t.L), f.expr(t.R)
	if f.why != "" {
		return kindNone
	}
	switch t.Op {
	case "&&", "||":
		if l == kindBool && r == kindBool {
			return kindBool
		}
	case "==", "!=":
		if l == r && (l == kindString || l == kindInt || l == kindBool) {
			return kindBool
		}
	case "<", "<=", ">", ">=":
		if l == r && (l == kindString || l == kindInt) {
			return kindBool
		}
	case "+", "-", "*":
		if l == kindInt && r == kindInt {
			return kindInt
		}
	case "/", "%":
		// Only by a non-zero constant, so that the operation cannot fail.
		if c, ok := t.R.(*core.Const); ok && l == kindInt && r == kindInt && c.Value != 0 {
			return kindInt
		}
	}
	return f.fail("the operator %s", t.Op)
}

func isNil(t core.ActionExpr) bool {
	c, ok := t.(*core.Const)
	return ok && c.Value == nil
}

// runsAction reports whether building the value of the capture c can run an action: an inline
// action in its body, or a rule that the body calls, directly or not, with an action.
func (a *Analysis) runsAction(c *core.Capture, actions []bool) bool {
	runs := false
	core.Walk(c.Body, func(n core.Node) {
		switch x := n.(type) {
		case *core.Call:
			runs = runs || actions[x.Rule]
		case *core.Nest:
			runs = runs || actions[x.Rule]
		}
	})
	return runs
}

// Shape returns the shape of the value of the capture c of a rule of m, from its captured expression:
// LenString for a string node, LenList for a list node, and LenNone for any other value, or one that
// may be nil.
func Shape(m *core.Module, c *core.Capture) LenKind {
	if c.Text {
		return LenString
	}
	if c.Project != "" {
		return LenNone
	}
	return valueLen(m, c.Body, map[int]bool{})
}

// valueLen returns the shape of the value of n: a string node for a literal, a class, ., an #atomic
// expression, or a call of a rule without an action whose body's value is one, through any number
// of such calls; a list node for a repetition, directly or through such calls. visiting guards
// against a cycle of calls.
func valueLen(m *core.Module, n core.Node, visiting map[int]bool) LenKind {
	switch x := n.(type) {
	case *core.Lit, *core.ClassNode, *core.Any, *core.Text:
		return LenString
	case *core.Repeat:
		return LenList
	case *core.Stream:
		return LenList
	case *core.Call:
		return ruleLen(m, x.Rule, visiting)
	}
	return LenNone
}

// ruleLen returns the LenKind of the value of the rule id: that of its body when the rule has no
// action and its value is its body's value, unwrapped.
func ruleLen(m *core.Module, id int, visiting map[int]bool) LenKind {
	r := m.Rules[id]
	if r == nil || visiting[id] || r.Policy.NoValue {
		return LenNone
	}
	// A rule with a named node type (Finish.NodeType) converts its value, which is a string, tuple or
	// list node, to that type: a copy with the same base, range and content (node.convert), never
	// nil. So the conversion changes neither the kind returned here nor the width, count, text and
	// nil-ness that the fast tier reads from the offsets.
	switch r.Finish.Kind {
	case core.FinishSplice:
	case core.FinishScope:
		// A scope whose value is its one element itself, not a tuple of it.
		if sh := r.Finish.Shape; sh.Elems || sh.Tuple || sh.K != 1 || sh.Mode != core.SinglePass || len(r.Scope) > 0 {
			return LenNone
		}
	default:
		return LenNone
	}
	visiting[id] = true
	defer delete(visiting, id)
	return valueLen(m, r.Body, visiting)
}
