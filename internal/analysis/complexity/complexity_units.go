package complexity

import (
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// endKind says what an evaluation examines after the last item of a continuation.
type endKind uint8

const (
	// endNone: nothing more, as at the end of a lookahead or of a unit's own extent.
	endNone endKind = iota
	// endRule: what follows the calls of the rule (its FOLLOW).
	endRule
	// endOps: the operator parts of the Operators Rule of the rule, then what follows its calls.
	endOps
)

// cont is a continuation: the nodes that an evaluation evaluates next, in order. After its items
// it continues with next, or, when next is nil, as end says.
type cont struct {
	items []core.Node
	next  *cont
	// end and rule mark the end of the body of rule after items. With a next, the path goes on
	// after the call of rule with next (bodyThen), and the walkers pass the mark; without one, as
	// at the end of the body of a leader, it goes on as end tells.
	end  endKind
	rule string
	// inner marks the end of a body that a path entered by looking through a call of the rule,
	// after which the path continues after that call: it does not leave the body in which the
	// path started.
	inner bool
}

// then returns the continuation that evaluates items and then c.
func (c *cont) then(items ...core.Node) *cont { return &cont{items: items, next: c} }

// rest returns the continuation after the first item of c.
func (c *cont) rest() *cont {
	return &cont{items: c.items[1:], next: c.next, end: c.end, rule: c.rule, inner: c.inner}
}

// source is a scanning source.
type source struct {
	rule string
	pos  ast.Pos
	what string
	kind ComplexityCauseKind // the pattern of a cause that restarts the source
	scan *core.Repeat        // the repetition that is the source, if one is
	// copies reports a copying operation, whose cost is what it copies, not what it examines.
	copies bool
}

func (s *source) String() string { return fmt.Sprintf("%s at %s", s.what, at(s.rule, s.pos)) }

// site is a call of a rule.
type site struct {
	caller, callee string
	call           *core.Call
	cont           *cont // what follows the call
	// mayStart: the call can run before its caller's body consumes input; mustStart: it always
	// does.
	mayStart, mustStart bool
	repeated            string      // why the call is evaluated repeatedly within its caller, or ""
	seqs                []seqFrame  // the sequences around the call
	units               []*unit     // the units around the call in its caller, outermost first
	caps                []core.Node // the captures around the call in its caller
}

// unitKind is the kind of a unit (an expression after whose failure the parser continues where
// it started).
type unitKind uint8

const (
	unitAlt unitKind = iota
	unitIteration
	unitOption
	unitLookahead
	unitRecover
	unitOperand
	unitOperator
	unitStep
)

func (u unitKind) String() string {
	return [...]string{"the alternative", "an iteration of the repetition", "the option", "the lookahead",
		"the base of the #recover", "the operand", "the operator part", "a step of the growth"}[u]
}

// witness describes the continuation against which a unit is not committing.
type witness struct {
	what string  // the continuation
	copy *source // the copying operation that the unit and the continuation repeat (repeatedCopy), or nil
}

func (w witness) String() string {
	if w.copy != nil {
		return fmt.Sprintf("%s (where %s repeats)", w.what, w.copy)
	}
	return w.what
}

// contSpec is one continuation of a unit, with a description for witnesses.
type contSpec struct {
	paths []*cont
	what  string
	// ended marks a path that reentryPaths ended where it reached the alternative again or a
	// leader whose body it was already in, after a prefix that can match nothing. A call that the
	// comparison removes from it as shared can consume input, and the path then runs the
	// alternative again at the next position; committing refuses it when such a call can begin
	// with a character with which the rest of the alternative can begin.
	ended bool
	// refused marks a continuation that the parser reaches after an operator part of an Operators
	// Rule is refused by its binding level: what follows the rule. The enclosing levels that end at
	// the same position take the outcome of the part from the carry of the activation instead of
	// trying the parts again (spec/runtime/parsing.md, "Expressions That Repeat Cost"), so that is no
	// continuation. The other continuations of such a part, its sibling parts, are reached when the
	// part or its right operand fails. operatorFailure drops them for a part that cannot fail after a
	// source of its own and whose right operand cannot fail, also when the part fails after a source
	// in the skip: the siblings start after the same evaluation of the skip, within the round, and
	// examine none of its input again. It keeps them for a part whose sources can examine input
	// beyond its match (overruns), which a sibling that wins the selection abandons.
	refused bool
	// sibling marks a continuation that goes on with another operator part of the round.
	sibling bool
}

type unit struct {
	id    int
	kind  unitKind
	rule  string
	expr  core.Node // the node that holds the unit, for its position
	pos   ast.Pos
	self  []*cont
	conts []contSpec
	// repeated says why the construct that holds the unit is evaluated more than once in a parse,
	// or is "".
	repeated string
	// growing marks an alternative that begins with a left call; choice and index locate it.
	growing bool
	// afterInput marks a growing unit that the expressions before it can reach after consuming
	// input, where its left call is an ordinary call and nothing grows.
	afterInput bool
	choice     *core.Choice
	index      int
	after      *cont // what follows the choice
	cycle      int
	// unsupported is set for a unit whose shape the classifier does not analyze.
	unsupported string

	src   *source         // the first scanning source inside the unit itself
	srcs  []*source       // the scanning sources that the walk found inside the unit itself
	calls map[string]bool // the rules that the unit calls
	inner []*unit         // the units inside it, in the same rule

	// op is the operator part of a unit of kind unitOperator.
	op *core.Operator

	hasSource bool
	nc        bool // contains a scanning source and is not committing
	witness   witness
}

type wctx struct {
	rule                string
	cont                *cont
	mayStart, mustStart bool
	repeated            string
	skipSites           bool // inside a skip expression whose unbounded repetitions are reused skip-run sites
	open                []*unit
	caps                []core.Node // the captures around the expression
	inNot               bool
	seqs                []seqFrame // the sequences around the expression, for bindings
	inRepeat            bool       // inside the element of a repetition of the rule, with no negative lookahead between
	ops                 bool       // inside an Operators Rule, with no negative lookahead between
	// strictFrom is the first of seqs that the node is in through options, choices, captures,
	// discards, atomic expressions, calls, predicates and positive lookaheads only, for the
	// growing-variable check.
	strictFrom int
}

type seqFrame struct {
	seq   *core.Seq
	index int
}

func (c wctx) with(cn *cont) wctx { c.cont = cn; return c }

// againOf returns the repetition that stands, in a path, for the iterations of n after one: n
// again, without a minimum. It is a scanning source when n is one, so a path that has entered an
// iteration of a scanning repetition still contains the source. Each repetition has one. The
// walk marks n as a source before it first calls againOf(n), and leads and wordExcludes run after
// every rule is walked, so the mark is never missed.
func (k *classifier) againOf(n *core.Repeat) *core.Repeat {
	a := k.again[n]
	if a == nil {
		a = &core.Repeat{Body: n.Body, Min: 0, Max: -1}
		e := k.spelling(n).(*ast.Repeat)
		k.spell(a, &ast.Repeat{SourceInfo: e.SourceInfo, Expr: e.Expr, Min: 0, Max: -1})
		k.again[n] = a
	}
	if k.srcNodes[n] {
		k.srcNodes[a] = true
	}
	return a
}

// walkRule walks the body and the action of a reachable rule, collecting call sites, scanning
// sources, units, bindings and copying operations.
func (k *classifier) walkRule(r *core.Rule) {
	c := wctx{rule: r.Name, cont: &cont{end: endRule, rule: r.Name}, mayStart: true, mustStart: true}
	k.walk(k.ruleBody(r.Name), c)
	if a := k.ruleAction(r.Name); a != nil {
		k.walkAction(a, actionCtx{rule: r.Name, c: c, action: true, value: true})
	}
}

// collectCaptures records the captures of the body of rule, by name.
func (k *classifier) collectCaptures(rule string) {
	m := map[string][]core.Node{}
	walkNodes(k.ruleBody(rule), func(n core.Node) {
		if cp, ok := n.(*core.Capture); ok {
			m[cp.Name] = append(m[cp.Name], cp.Body)
		}
	})
	k.captures[rule] = m
}

// addSource records a scanning source found in the walk.
func (k *classifier) addSource(c wctx, pos ast.Pos, kind ComplexityCauseKind, what string) *source {
	s := &source{rule: c.rule, pos: pos, what: what, kind: kind}
	k.walked[c.rule] = append(k.walked[c.rule], s)
	for _, u := range c.open {
		u.srcs = append(u.srcs, s)
	}
	return s
}

// settleSources keeps the first of the sources that the walk found in each rule and unit, among
// those that remain scanning sources.
func (k *classifier) settleSources() {
	live := func(ss []*source) *source {
		for _, s := range ss {
			if s.scan == nil || k.srcNodes[s.scan] {
				return s
			}
		}
		return nil
	}
	for r, ss := range k.walked {
		if s := live(ss); s != nil {
			k.local[r] = s
		}
	}
	for _, u := range k.units {
		if u.src == nil {
			u.src = live(u.srcs)
		}
	}
}

func (k *classifier) newUnit(kind unitKind, c wctx, n core.Node, self []*cont, conts []contSpec) *unit {
	u := &unit{id: len(k.units), kind: kind, rule: c.rule, expr: n, pos: k.posOf(n), self: self, conts: conts,
		repeated: c.repeated, calls: map[string]bool{}}
	for _, o := range c.open {
		o.inner = append(o.inner, u)
	}
	k.units = append(k.units, u)
	return u
}

func (c wctx) push(u *unit) wctx {
	c.open = append(c.open[:len(c.open):len(c.open)], u)
	return c
}

// consumesNothing reports whether n never consumes input.
func (k *classifier) consumesNothing(n core.Node) bool {
	switch n := n.(type) {
	case *core.Pred, *core.BindNode, *core.Cut, *core.Succeed, *core.FailNode, *core.Anchor, *core.Look:
		return true
	case *core.Lit:
		return n.Text == ""
	case *core.Seq:
		for _, it := range n.Items {
			if !k.consumesNothing(it) {
				return false
			}
		}
		return true
	}
	return false
}

func (k *classifier) walk(n core.Node, c wctx) {
	k.control.Poll()
	switch n := n.(type) {
	case *core.Seq, *core.Choice, *core.Opt, *core.Capture, *core.Drop, *core.Text, *core.Call,
		*core.Pred, *core.BindNode:
	case *core.Look:
		if n.Neg {
			c.strictFrom = len(c.seqs)
		}
	default:
		c.strictFrom = len(c.seqs)
	}
	switch n := n.(type) {
	case *core.Call:
		k.walkRef(n, c)
	case *core.Seq:
		may, must := c.mayStart, c.mustStart
		for i, it := range n.Items {
			cc := c.with(c.cont.then(n.Items[i+1:]...))
			cc.mayStart, cc.mustStart = may, must
			cc.seqs = append(c.seqs[:len(c.seqs):len(c.seqs)], seqFrame{n, i})
			k.walk(it, cc)
			may = may && k.nullableOf(it)
			must = must && k.consumesNothing(it)
		}
	case *core.Choice:
		for i, a := range n.Alts {
			alt := a.Body
			cc := c
			if i < len(n.Alts)-1 {
				var conts []contSpec
				if !k.cutCommits(alt) {
					for _, later := range n.Alts[i+1:] {
						conts = append(conts, contSpec{paths: []*cont{c.cont.then(later.Body)},
							what: fmt.Sprintf("the later alternative %s at %s", k.showOf(later.Body), at(c.rule, k.posOf(later.Body)))})
					}
				}
				growing := false
				if k.an.Cyclic[c.rule] && c.mayStart {
					growing = k.startsWithLeftCall(c.rule, alt, leftExamine)
				}
				if s, cut := topCut(alt); cutPrefixesOn && !growing && len(conts) > 0 && cut > 0 {
					prefix := k.prefixOf(s, cut)
					u := k.newUnit(unitAlt, c, prefix, []*cont{{items: prefix.Items}}, conts)
					u.choice, u.index, u.after = n, i, c.cont
					k.walkCutSeq(s, c, u, cut)
					continue
				}
				u := k.newUnit(unitAlt, c, alt, []*cont{{items: []core.Node{alt}}}, conts)
				u.choice, u.index, u.after = n, i, c.cont
				if growing {
					u.growing, u.cycle = true, k.an.Cycle[c.rule]
					u.afterInput = !c.mustStart
				}
				cc = c.push(u)
			}
			k.walk(alt, cc)
		}
	case *core.Repeat:
		if n.Max == 0 {
			return
		}
		if n.Max < 0 && !c.skipSites && !k.runSiteOf(n) {
			k.addSource(c, k.posOf(n), CauseRestartedRepetition, "the repetition "+k.showOf(n)).scan = n
			k.srcNodes[n] = true
		}
		u := k.newUnit(unitIteration, c, n, []*cont{{items: []core.Node{n.Body}}},
			[]contSpec{{paths: []*cont{c.cont}, what: "what follows the repetition " + k.showOf(n)}})
		k.leftUnit(u, c, n.Body)
		again := k.againOf(n)
		cc := c.push(u).with(c.cont.then(again))
		cc.mustStart = false
		cc.inRepeat = true
		if n.Max < 0 || n.Max > 1 {
			cc.repeated = "the repetition " + k.showOf(n) + " at " + at(c.rule, k.posOf(n))
		}
		k.walk(n.Body, cc)
	case *core.Opt:
		u := k.newUnit(unitOption, c, n, []*cont{{items: []core.Node{n.Body}}},
			[]contSpec{{paths: []*cont{c.cont}, what: "what follows the option " + k.showOf(n)}})
		k.leftUnit(u, c, n.Body)
		k.walk(n.Body, c.push(u))
	case *core.Look:
		k.walkLookahead(n, n.Body, c, n.Neg)
	case *core.Label, *core.Recover, *core.Missing, *core.Stream:
		operand, rec, _ := attributes(n)
		if rec != nil {
			k.walkRecovery(n, operand, rec.Skip, c)
			return
		}
		k.walk(operand, c)
	case *core.Capture:
		c.caps = append(c.caps[:len(c.caps):len(c.caps)], n)
		k.walk(n.Body, c)
	case *core.Drop:
		k.walk(n.Body, c)
	case *core.Text:
		k.walk(n.Body, c)
	case *core.Pred, *core.BindNode:
		k.walkPredicate(n, c)
	case *core.OperatorsRule:
		k.walkOperators(n, c)
	}
}

// attributes returns the operand of the attribute nodes from n down: the nodes of @error,
// @diagnostic, #recover, #missing and #stream, which the module builds one into another, the last
// attribute outermost, for the attributes of one expression. The front end writes attributes
// written around an expression of attributes as attributes of that expression, so the nodes from n
// down are those of one expression. It returns the innermost #recover among them, the one that
// recovers the operand, and whether one is a #missing. For a node of no attribute it returns n.
func attributes(n core.Node) (operand core.Node, rec *core.Recover, missing bool) {
	for {
		switch x := n.(type) {
		case *core.Label:
			n = x.Body
		case *core.Recover:
			n, rec = x.Body, x
		case *core.Missing:
			n, missing = x.Body, true
		case *core.Stream:
			n = x.Repeat
		default:
			return n, rec, missing
		}
	}
}

// leftUnit marks a unit other than an alternative that begins with a left call: the classifier
// analyzes growing units only as alternatives.
func (k *classifier) leftUnit(u *unit, c wctx, n core.Node) {
	if k.an.Cyclic[c.rule] && c.mayStart {
		if k.startsWithLeftCall(c.rule, n, leftExamine) {
			u.unsupported = u.kind.String() + " begins with a left call"
		}
	}
}

// lookaheadBindsOn makes the bindings in a positive lookahead reach the calls after it, as
// condition 1 requires: a positive lookahead keeps the bindings made in it. It is on by default;
// the variable is a test hook, whose off setting is the classifier that hid them, which classified
// r = (&({x := x + x}) "y" v:r => $v) / ("z" => x) linear given an environment bound.
var lookaheadBindsOn = true

func (k *classifier) walkLookahead(n, body core.Node, c wctx, not bool) {
	u := k.newUnit(unitLookahead, c, n, []*cont{{items: []core.Node{body}}},
		[]contSpec{{paths: []*cont{c.cont}, what: "what follows the lookahead " + k.showOf(n)}})
	k.leftUnit(u, c, body)
	cc := c.push(u).with(&cont{})
	cc.inNot = c.inNot || not
	if not || !lookaheadBindsOn {
		cc.seqs, cc.strictFrom = nil, 0
	}
	if not {
		// A negative lookahead undoes the bindings made in it, so a binding inside it reaches
		// only the later elements, iterations and operator parts inside it too.
		cc.inRepeat, cc.ops = false, false
	}
	k.walk(body, cc)
}

// walkRecovery walks n, the outermost node of an expression with a #recover, whose operand is base
// and whose skip is skip.
func (k *classifier) walkRecovery(n, base, skip core.Node, c wctx) {
	shared := k.reused(skip)
	if !shared {
		k.addSource(c, k.posOf(n), CauseRecoverySkip, "the skip expression "+k.showOf(skip)+" of #recover")
		k.srcNodes[n] = true
	}
	u := k.newUnit(unitRecover, c, n, []*cont{{items: []core.Node{base}}},
		[]contSpec{{paths: []*cont{c.cont.then(skip)}, what: "the skip expression " + k.showOf(skip)}})
	k.leftUnit(u, c, base)
	k.walk(base, c.push(u))
	if shared {
		c.skipSites = true
	}
	k.walk(skip, c)
}

// leaderSourceOn makes the growth of a leader a scanning source at a call of the leader in the
// body of another rule, a left call included (walkRef). It is on by default; the variable is a
// test hook, whose off setting is the classifier that counted a growth only at calls that are not
// left calls, which classified main = (S "b")* $$; S = R "z" / "a"; R = R [ab] / S "b" linear.
var leaderSourceOn = true

func (k *classifier) walkRef(n *core.Call, c wctx) {
	name := k.rules[n.Rule].Name
	if k.byName[name] == nil {
		return
	}
	for _, u := range c.open {
		u.calls[name] = true
	}
	k.sites = append(k.sites, &site{caller: c.rule, callee: name, call: n, cont: c.cont, mayStart: c.mayStart,
		mustStart: c.mustStart, repeated: c.repeated, seqs: c.seqs, units: c.open, caps: c.caps})
	// A growth of the callee's cycle at the position of the call encloses the evaluation of the
	// caller, so the caller is on the cycle and the call is a left call of its body.
	if !k.sameCycle(c.rule, name) || !c.mayStart {
		k.outside[n] = true
	}
	// The growth of a cycle is a scanning source at every call of its rules other than a left call,
	// and at a call of a leader in the body of another rule: the growth that starts at a left call
	// in a rule of the cycle that is not a leader, or in a step of another leader, goes on past
	// what the unit around it keeps.
	if k.an.Cyclic[name] && (!k.sameCycle(c.rule, name) || !c.mustStart ||
		(leaderSourceOn && k.an.Leaders[name] && c.rule != name)) {
		k.addSource(c, k.posOf(n), CauseRegrowth, "the growth of the left-recursive rule "+name+" at a new position")
		k.srcNodes[n] = true
	}
}

// topCut returns the top-level sequence of an alternative and the index of the first #cut in it,
// or 0.
func topCut(alt core.Node) (*core.Seq, int) {
	s, ok := alt.(*core.Seq)
	if !ok {
		return nil, 0
	}
	for i, it := range s.Items {
		if _, ok := it.(*core.Cut); ok {
			return s, i
		}
	}
	return nil, 0
}

// walkCutSeq walks the top-level sequence of an alternative with a #cut at index cut: the items
// before the cut are in the unit u, and the items after it are not, as a failure after the cut
// fails the choice.
func (k *classifier) walkCutSeq(s *core.Seq, c wctx, u *unit, cut int) {
	may, must := c.mayStart, c.mustStart
	inside := c.push(u)
	for i, it := range s.Items {
		base := c
		if i < cut {
			base = inside
		}
		cc := base.with(c.cont.then(s.Items[i+1:]...))
		cc.mayStart, cc.mustStart = may, must
		cc.seqs = append(c.seqs[:len(c.seqs):len(c.seqs)], seqFrame{s, i})
		k.walk(it, cc)
		may = may && k.nullableOf(it)
		must = must && k.consumesNothing(it)
	}
}

// cutCommits reports whether every way in which the alternative can fail lies after a #cut in it,
// so that the later alternatives are not tried after it fails.
func (k *classifier) cutCommits(alt core.Node) bool {
	s, ok := alt.(*core.Seq)
	if !ok {
		return false
	}
	for _, it := range s.Items {
		if _, ok := it.(*core.Cut); ok {
			return true
		}
		if !k.succeedsOf(it) {
			return false
		}
	}
	return false
}

// walkOperators walks an Operators Rule. The rule applies operators, which is a scanning source;
// each operand item other than the last, and each operator part with its right operand, is a
// unit. Its continuations are approximated by the other operand items or operator parts that the
// rule can try at the same position, and by what follows the Operators Rule expression. Each of
// those other items or parts goes on with its right operand, the operator parts and what follows
// the rule.
func (k *classifier) walkOperators(pr *core.OperatorsRule, c wctx) {
	hasOps := len(pr.Ops) > 0
	if hasOps {
		k.addSource(c, k.posOf(pr), CauseRegrowth, "the operators that the Operators Rule applies")
		k.srcNodes[pr] = true
	}
	end := &cont{end: endOps, rule: c.rule}
	inside := c.with(end)
	inside.mustStart = false
	inside.ops = true
	inside.seqs, inside.strictFrom = nil, 0
	if hasOps {
		inside.repeated = "the Operators Rule at " + at(c.rule, k.posOf(pr))
	}
	withSkip := func(n core.Node, more ...core.Node) *cont {
		items := []core.Node{}
		if pr.Skip != nil {
			items = append(items, k.skipItem(pr))
		}
		return &cont{items: append(append(items, n), more...)}
	}
	// instead is a path that the rule tries in place of a failed operand or operator part: after
	// it, the rule goes on with its operator parts and then with what follows it, as end says.
	instead := func(n core.Node, more ...core.Node) *cont {
		c := withSkip(n, more...)
		c.next = end
		return c
	}
	// An Operators Rule is a whole rule body: what follows it is what follows the rule. The other
	// operator parts that the rule can try after an operand are continuations of their own.
	follow := contSpec{paths: []*cont{{end: endRule, rule: c.rule}}, what: "what follows the Operators Rule", refused: true}
	rhs := k.rightOperand(c.rule)
	skipCalls := map[string]bool{}
	if pr.Skip != nil {
		walkNodes(pr.Skip.Body, func(x core.Node) {
			if name, ok := k.calledRule(x); ok {
				skipCalls[name] = true
			}
		})
		k.walk(pr.Skip.Body, inside)
	}
	enter := func(u *unit) wctx {
		for n := range skipCalls {
			u.calls[n] = true
		}
		return inside.push(u)
	}
	skipSource := pr.Skip != nil && k.containsSourceSyntactic(pr.Skip.Body)
	var operandUnits []*unit
	operandCalls := map[string]bool{}
	for i, o := range pr.Operands {
		walkNodes(o.Body, func(x core.Node) {
			if name, ok := k.calledRule(x); ok {
				operandCalls[name] = true
			}
		})
		cc := inside
		if i < len(pr.Operands)-1 {
			var conts []contSpec
			for _, later := range pr.Operands[i+1:] {
				conts = append(conts, contSpec{paths: []*cont{instead(later.Body)},
					what: fmt.Sprintf("the later operand %s at %s", k.showOf(later.Body), at(c.rule, k.posOf(later.Body)))})
			}
			u := k.newUnit(unitOperand, c, o.Body, []*cont{withSkip(o.Body)}, append(conts, follow))
			if skipSource {
				u.src = &source{rule: c.rule, pos: k.posOf(pr.Skip.Body), what: "the skip expression " + k.showOf(pr.Skip.Body)}
			}
			cc = enter(u)
		}
		cc.mayStart = c.mayStart
		before := len(k.units)
		k.walk(o.Body, cc)
		for _, v := range k.units[before:] {
			if v.rule == c.rule {
				operandUnits = append(operandUnits, v)
			}
		}
		if i < len(pr.Operands)-1 {
			operandUnits = append(operandUnits, k.units[before-1])
		}
		if a := o.Action; a != nil {
			k.walkAction(a, actionCtx{rule: c.rule, c: inside, action: true, value: true})
		}
	}
	prefixes := false
	for _, op := range pr.Ops {
		prefixes = prefixes || op.Kind == ast.Prefix
	}
	for _, p := range pr.Ops {
		var self *cont
		if p.Kind == ast.Postfix {
			self = withSkip(p.Line.Body)
		} else {
			self = withSkip(p.Line.Body, rhs)
		}
		var conts []contSpec
		for _, q := range pr.Ops {
			if q == p || (q.Kind == ast.Prefix) != (p.Kind == ast.Prefix) {
				continue
			}
			// A sibling that succeeds is followed by its right operand and then by the operator
			// parts that the rule tries again at its end, which can be inside the input that the
			// failed part examined, even when no call nests: with `postfix "[" R "x"` and
			// `postfix "["`, R scans again after each "[". So the sibling is continued as far as
			// the rule goes, then with what follows the rule.
			sibling := instead(q.Line.Body, rhs)
			if q.Kind == ast.Postfix {
				sibling = instead(q.Line.Body)
			}
			conts = append(conts, contSpec{paths: []*cont{sibling}, sibling: true,
				what: fmt.Sprintf("the operator part %s at %s", k.showOf(q.Line.Body), at(c.rule, k.posOf(q.Line.Body)))})
		}
		if p.Kind == ast.Prefix {
			for _, o := range pr.Operands {
				conts = append(conts, contSpec{paths: []*cont{instead(o.Body)},
					what: fmt.Sprintf("the operand %s at %s", k.showOf(o.Body), at(c.rule, k.posOf(o.Body)))})
			}
		}
		u := k.newUnit(unitOperator, c, p.Line.Body, []*cont{self}, append(conts, follow))
		u.op = p
		applies := false
		switch p.Kind {
		case ast.Prefix:
			applies = true
		case ast.Infix:
			applies = prefixes
			for _, q := range pr.Ops {
				if q.Kind != ast.Prefix && (q.Level > p.Level || q.Level == p.Level && p.Assoc == ast.AssocRight) {
					applies = true
				}
			}
		}
		if p.Kind != ast.Postfix {
			// The right operand parses operands again, and operators too when it can apply them.
			if applies {
				u.calls[c.rule] = true
			} else {
				for n := range operandCalls {
					u.calls[n] = true
				}
				u.inner = append(u.inner, operandUnits...)
			}
		}
		if applies {
			u.src = &source{rule: c.rule, pos: k.posOf(p.Line.Body), kind: CauseRegrowth, what: "the right operand of the operator part " + k.showOf(p.Line.Body) + ", which can apply operators"}
		} else if skipSource {
			u.src = &source{rule: c.rule, pos: k.posOf(pr.Skip.Body), what: "the skip expression " + k.showOf(pr.Skip.Body)}
		}
		cc := enter(u)
		cc.mayStart = c.mayStart && (p.Kind == ast.Prefix || k.operandsNullable(c.rule))
		if p.Kind == ast.Postfix {
			cc.cont = end
		} else {
			cc.cont = end.then(rhs)
		}
		k.walk(p.Line.Body, cc)
		if a := p.Line.Action; a != nil {
			k.walkAction(a, actionCtx{rule: c.rule, c: inside, action: true, value: true})
		}
	}
}

// containsSourceSyntactic reports whether n has a repetition without an upper bound, a #recover
// or an Operators Rule in it, without following calls.
func (k *classifier) containsSourceSyntactic(n core.Node) bool {
	found := false
	walkNodes(n, func(x core.Node) {
		switch x := x.(type) {
		case *core.Repeat:
			found = found || x.Max < 0
		case *core.Recover, *core.OperatorsRule:
			found = true
		}
	})
	return found
}

// computeRuleSources finds, for each rule, a scanning source that it contains through calls.
func (k *classifier) computeRuleSources() {
	for n, s := range k.local {
		k.ruleSrc[n] = s
	}
	for changed := true; changed; {
		changed = false
		for _, r := range k.rules {
			if !k.reach[r.Name] || k.ruleSrc[r.Name] != nil {
				continue
			}
			for _, c := range k.calls[r.Name] {
				if s := k.ruleSrc[c]; s != nil {
					k.ruleSrc[r.Name] = s
					changed = true
					break
				}
			}
		}
	}
	for _, u := range k.units {
		if u.src != nil {
			u.hasSource = true
			continue
		}
		for _, c := range slices.Sorted(maps.Keys(u.calls)) {
			if s := k.ruleSrc[c]; s != nil {
				u.src, u.hasSource = s, true
				break
			}
		}
	}
}

// --- First characters of continuations and FOLLOW ---

// opsAfter is the first characters of the operator parts of the Operators Rule of rule, which
// can follow an operand.
func (k *classifier) opsAfter(rule string) charset {
	pr := k.operatorsOf(rule)
	if pr == nil {
		return nil
	}
	var s charset
	for _, op := range pr.Ops {
		if op.Kind == ast.Prefix {
			continue
		}
		items := []core.Node{k.skipItem(pr), op.Line.Body}
		if op.Kind == ast.Infix {
			items = append(items, k.rightOperand(rule))
		}
		t, _ := k.firstItems(items)
		s = s.union(t)
	}
	return s
}

// firstItems returns the first characters of the items in sequence and whether all can match
// without consuming input.
func (k *classifier) firstItems(items []core.Node) (charset, bool) {
	var s charset
	for _, it := range items {
		if it == nil {
			continue
		}
		s = s.union(k.firstOf(it))
		if !k.nullableOf(it) {
			return s, false
		}
	}
	return s, true
}

// firstCont returns the first characters of a continuation, with follow giving the FOLLOW set of a
// rule. ends receives the rules whose FOLLOW it reaches, if not nil.
func (k *classifier) firstCont(c *cont, follow func(string) charset, ends map[string]bool) charset {
	var s charset
	for c != nil {
		k.control.Poll()
		t, null := k.firstItems(c.items)
		s = s.union(t)
		if !null {
			return s
		}
		if c.next != nil {
			c = c.next
			continue
		}
		switch c.end {
		case endOps:
			s = s.union(k.opsAfter(c.rule))
			fallthrough
		case endRule:
			if ends != nil {
				ends[c.rule] = true
			}
			if follow != nil {
				s = s.union(follow(c.rule))
			}
		}
		return s
	}
	return s
}

func (k *classifier) firstPaths(paths []*cont, follow func(string) charset) charset {
	var s charset
	for _, p := range paths {
		s = s.union(k.firstCont(p, follow, nil))
	}
	return s
}

// computeFollow computes FOLLOW(r) for every reachable rule r: the first characters of what the
// parser can evaluate after a call of r, through the ends of the callers' bodies. The start rule
// is followed by the end of the input, which examines nothing.
func (k *classifier) computeFollow() {
	k.follow = k.followSets(func(*site) bool { return true })
}

// followSets computes FOLLOW over the call sites that keep accepts.
func (k *classifier) followSets(keep func(*site) bool) map[string]charset {
	type contrib struct {
		static charset
		ends   map[string]bool
	}
	byCallee := map[string][]contrib{}
	for _, s := range k.sites {
		if !keep(s) {
			continue
		}
		ends := map[string]bool{}
		st := k.firstCont(s.cont, nil, ends)
		byCallee[s.callee] = append(byCallee[s.callee], contrib{st, ends})
	}
	out := map[string]charset{}
	for changed := true; changed; {
		changed = false
		for callee, cs := range byCallee {
			k.control.Poll()
			s := out[callee]
			for _, c := range cs {
				s = s.union(c.static)
				for e := range c.ends {
					s = s.union(out[e])
				}
			}
			if !s.equal(out[callee]) {
				out[callee] = s
				changed = true
			}
		}
	}
	return out
}

// keepFor returns the call sites through which a later step of a growth of the cycle continues at
// the end of a rule body (growthGoesOn): every site, or, with growth, the sites other than the
// seed reads of the cycle. A call of a leader of the cycle at the position where it grows reads
// the seed and is part of the growth; the step goes on after the call that started it, which is
// such a call in the body of a rule of the cycle other than a leader that starts growths
// (startsGrowth).
//
// The continuations of units do not drop the seed reads: after a growth that a call in the body
// of a leader of the cycle started, the end of that body is followed by the next step of the
// leader's own growth, which reads its seed there.
func (k *classifier) keepFor(cycle int, growth bool) func(*site) bool {
	if !growth {
		return nil
	}
	return func(s *site) bool {
		return !(k.an.Cyclic[s.caller] && k.an.Cycle[s.caller] == cycle && k.an.Leaders[s.callee] &&
			k.an.Cycle[s.callee] == cycle && s.mustStart) || k.startsGrowth(s.caller)
	}
}

// followFor returns the FOLLOW function of the sites that keepFor keeps.
func (k *classifier) followFor(cycle int, growth bool) func(string) charset {
	if !growth {
		return func(r string) charset { return k.follow[r] }
	}
	m := k.growing[cycle]
	if m == nil {
		m = k.followSets(k.keepFor(cycle, true))
		k.growing[cycle] = m
	}
	return func(r string) charset { return m[r] }
}

// --- Shared calls ---

// lead is the first call that a path evaluates before it examines input, with the rest of the path
// after the call. A lead without a call is a path that examines input first or cannot be followed;
// a lead that is done examines nothing more.
type lead struct {
	call *core.Call
	lit  *core.Lit
	rest *cont
	done bool
	// up: the path reaches the lead after the end of a rule body, in what follows a call whose
	// evaluations can nest without a bound and end at one position (nestsEnd, nestsOps).
	up bool
	// via: the calls whose bodies the path looked through to reach the lead.
	via *callList
	// left: the cycles (bit i for cycle i) of the rules whose body ends the path passed.
	left uint64
}

// sameGrowths reports whether a call of rule, reached through via and after leaving the bodies in
// left, lies in the same growths of its cycle as the start of the path.
func (k *classifier) sameGrowths(rule string, via *callList, left uint64) bool {
	if !k.an.Cyclic[rule] {
		return true
	}
	if c := k.an.Cycle[rule]; c >= 64 || left&(1<<c) != 0 {
		return false
	}
	for v := via; v != nil; v = v.next {
		if k.sameCycle(k.rules[v.call.Rule].Name, rule) {
			return false
		}
	}
	return true
}

// callList is a list of calls, the last one looked through first.
type callList struct {
	call *core.Call
	next *callList
}

type endKey struct {
	end  endKind
	rule string
}

const (
	leadBudget = 4096 // steps to find the leads of one set of paths
	leadMax    = 256  // the most leads of one set of paths
)

// leads finds the first calls of the paths. It looks through calls that are not shared, by
// evaluating their bodies, through expressions that examine no input, and through the ends of rule
// bodies, by every call site of the rule. With only set, it looks through every call but one
// of that rule, and records in seen the shareable calls that it looks through. When from is set,
// each path is the rest after the lead in from at the same index, and starts with what that lead
// carries: whether the path left a body through a call that nests (see lead.up), and the calls
// that it looked through, before the shared calls that strip removed from it. It records in passed,
// when set, the captures, the anchors, the calls, the predicates, the bindings and the marks of
// actions (actionMark) that it looks through, and the captures around the calls after which it goes
// on at the end of a rule body.
func (k *classifier) leads(paths []*cont, from []lead, only *string, seen map[string]bool, passed map[core.Node]bool) []lead {
	budget := leadBudget
	var out []lead
	// ended are the rule ends already followed: the paths after them are the same each time. The
	// end of a body that the path looked into is followed once for each list of calls through
	// which the path entered it, which the leads after it carry.
	type upKey struct {
		endKey
		up   bool
		via  *callList
		left uint64
	}
	ended := map[upKey]bool{}
	type state struct {
		up   bool
		via  *callList
		left uint64
	}
	leave := func(s *site) {
		if passed != nil && s != nil {
			for _, c := range s.caps {
				passed[c] = true
			}
		}
	}
	var visit func(p *cont, st state)
	visit = func(p *cont, st state) {
		up := st.up
		for {
			k.control.Poll()
			budget--
			if budget < 0 || len(out) > leadMax {
				out = append(out, lead{})
				return
			}
			if p == nil {
				out = append(out, lead{done: true, up: up, via: st.via, left: st.left})
				return
			}
			if len(p.items) == 0 {
				if p.next != nil {
					p = p.next
					continue
				}
				if p.end != endNone {
					key := upKey{endKey: endKey{p.end, p.rule}, up: up}
					if p.inner {
						key.via = st.via
					}
					key.left = st.left
					if ended[key] {
						return
					}
					ended[key] = true
				}
				if p.end != endNone && k.an.Cyclic[p.rule] {
					if c := k.an.Cycle[p.rule]; c < 64 {
						st.left |= 1 << c
					}
				}
				switch p.end {
				case endNone:
					out = append(out, lead{done: true, up: up, via: st.via, left: st.left})
				case endOps:
					k.opsLeads(p.rule, p.inner, func(c *cont) { visit(c, state{k.nestsOps(p.rule), st.via, st.left}) })
					k.endLeads(p.rule, func(c *cont, s *site) { leave(s); visit(c, state{k.nestsEnd(s), st.via, st.left}) })
				case endRule:
					k.endLeads(p.rule, func(c *cont, s *site) { leave(s); visit(c, state{k.nestsEnd(s), st.via, st.left}) })
				}
				return
			}
			rest := p.rest()
			if passed != nil {
				switch n := p.items[0].(type) {
				case *core.Capture, *core.Anchor, *core.Call, *core.Pred, *core.BindNode, *core.Succeed:
					passed[n] = true
				}
			}
			switch n := p.items[0].(type) {
			case nil:
				p = rest
			case *core.Capture:
				p = rest.then(n.Body)
			case *core.Drop:
				p = rest.then(n.Body)
			case *core.Text:
				p = rest.then(n.Body)
			case *core.Seq:
				p = rest.then(n.Items...)
			case *core.Label, *core.Recover, *core.Missing, *core.Stream:
				operand, rec, missing := attributes(n)
				if rec != nil || missing {
					out = append(out, lead{})
					return
				}
				p = rest.then(operand)
			case *core.Pred, *core.BindNode, *core.Cut, *core.Succeed:
				p = rest
			case *core.Anchor:
				switch n.Kind {
				case core.BeginInput, core.BeginLine:
					p = rest
				case core.EndInput:
					// At the end of the input nothing more is examined.
					out = append(out, lead{done: true, up: up, via: st.via, left: st.left})
					return
				default:
					out = append(out, lead{})
					return
				}
			case *core.Lit:
				if n.Text != "" {
					if only == nil {
						out = append(out, lead{lit: n, rest: rest, up: up, via: st.via, left: st.left})
					} else {
						out = append(out, lead{})
					}
					return
				}
				p = rest
			case *core.Choice:
				for _, alt := range n.Alts {
					visit(rest.then(alt.Body), st)
				}
				return
			case *core.Opt:
				visit(rest.then(n.Body), st)
				visit(rest, st)
				return
			case *core.Repeat:
				if n.Max == 0 {
					p = rest
					continue
				}
				again := k.againOf(n)
				visit(rest.then(n.Body, again), st)
				if n.Min == 0 {
					visit(rest, st)
				}
				return
			case *core.Call:
				name := k.rules[n.Rule].Name
				if k.byName[name] == nil {
					out = append(out, lead{})
					return
				}
				share := k.shareable(n) && k.sameGrowths(name, st.via, st.left)
				if share && (only == nil || *only == name) {
					out = append(out, lead{call: n, rest: rest, up: up, via: st.via, left: st.left})
					return
				}
				if share && seen != nil {
					seen[name] = true
				}
				st.via = &callList{n, st.via}
				if pr := k.operatorsBody(name); pr != nil {
					k.operatorsLeads(pr, name, func(c *cont) { visit(c, st) })
					return
				}
				p = rest.then(k.bodyItems(name)...)
			default:
				// A right operand of an operator part (isRightOperand) is not followed.
				out = append(out, lead{})
				return
			}
		}
	}
	for i, p := range paths {
		var st state
		if from != nil {
			st = state{from[i].up, from[i].via, from[i].left}
		}
		visit(p, st)
	}
	return out
}

// endLeads continues a path at the end of the body of rule, after each call of the rule, with the
// call site; at the end of the start rule the parse ends, without a site.
func (k *classifier) endLeads(rule string, visit func(*cont, *site)) {
	if rule == k.start {
		visit(nil, nil)
	}
	for _, s := range k.sites {
		if s.callee == rule {
			visit(s.cont, s)
		}
	}
}

// endsEmpty reports whether the path c can reach its end without consuming input.
func (k *classifier) endsEmpty(c *cont) bool {
	for ; c != nil; c = c.next {
		k.control.Poll()
		if _, null := k.firstItems(c.items); !null {
			return false
		}
	}
	return true
}

// nestsOps reports whether the evaluations of the Operators Rule of rule nest without a bound that
// the grammar sets and end at one position in activations of their own, so that each enclosing
// activation tries its operator parts after an operand again where the inner ones end: an operand
// or an operator part that ends with a call that nests at one end (nestsAt), directly or through
// other rules, parses the rule again at its end. The levels of one activation, the right operands
// of its prefix and right-associative infix parts, share one evaluation of the operator parts at a
// position through the carry (spec/runtime/parsing.md, "Expressions That Repeat Cost").
func (k *classifier) nestsOps(rule string) bool {
	if k.operatorsOf(rule) == nil {
		return false
	}
	for _, s := range k.sites {
		if s.caller == rule && k.nestsAt(s) {
			return true
		}
	}
	return false
}

// opsLeads continues a path after an operand of the Operators Rule of rule, with its operator
// parts. inner tells that the path looked into the rule through a call (cont.inner).
func (k *classifier) opsLeads(rule string, inner bool, visit func(*cont)) {
	pr := k.operatorsOf(rule)
	if pr == nil {
		return
	}
	end := &cont{end: endOps, rule: rule, inner: inner}
	for _, op := range pr.Ops {
		if op.Kind == ast.Prefix {
			continue
		}
		items := []core.Node{k.skipItem(pr), op.Line.Body}
		if op.Kind == ast.Infix {
			items = append(items, k.rightOperand(rule))
		}
		visit(&cont{items: items, next: end})
	}
}

// operatorsBody returns the Operators Rule that is the body of rule, alone or under attributes
// that change neither what it evaluates first nor where the parser continues after it fails, or
// nil.
func (k *classifier) operatorsBody(rule string) *core.OperatorsRule {
	body, rec, missing := attributes(k.ruleBody(rule))
	if rec != nil || missing {
		return nil
	}
	pr, _ := body.(*core.OperatorsRule)
	return pr
}

// operatorsOf returns the Operators Rule that is the body of rule, alone or under attributes, or
// nil.
func (k *classifier) operatorsOf(rule string) *core.OperatorsRule {
	r := k.byName[rule]
	if r == nil {
		return nil
	}
	body, _, _ := attributes(r.Body)
	pr, _ := body.(*core.OperatorsRule)
	return pr
}

// skipItem is the skip of pr as an item of a path. The rule evaluates its skip before each operand
// and operator part, and continues at the same position when the skip does not match, so a skip
// that can match nothing stands for itself, and the first call that it evaluates is a call that the
// path evaluates first; any other skip is optional. It is nil when pr has no skip.
func (k *classifier) skipItem(pr *core.OperatorsRule) core.Node {
	if pr.Skip == nil {
		return nil
	}
	skip := pr.Skip.Body
	if k.nullableOf(skip) {
		return skip
	}
	opt := &core.Opt{Body: skip}
	k.spell(opt, &ast.Optional{Expr: k.spelling(skip)})
	return opt
}

// operatorsLeads continues a path into the body of rule, the Operators Rule pr. The rule begins
// with its skip, then an operand or a prefix operator part, so a skip that is a shareable call is
// what every path through it evaluates first. After its operand the rule tries its operator
// parts, then continues as after its calls: the path continues at the end of the rule body, which
// includes the path that called it.
func (k *classifier) operatorsLeads(pr *core.OperatorsRule, rule string, visit func(*cont)) {
	end := &cont{end: endOps, rule: rule, inner: true}
	start := func(n core.Node, more ...core.Node) {
		items := []core.Node{}
		if pr.Skip != nil {
			items = append(items, k.skipItem(pr))
		}
		visit(&cont{items: append(append(items, n), more...), next: end})
	}
	for _, o := range pr.Operands {
		start(o.Body)
	}
	for _, op := range pr.Ops {
		if op.Kind == ast.Prefix {
			start(op.Line.Body, k.rightOperand(rule))
		}
	}
}

// strip removes the calls that a unit and a continuation share from their starts, one after
// another, and returns what remains of both. Paths that examine nothing more take no part. It
// records the shared calls of owner, the unit, for the restart clause of nestsAt
// (recordShared).
//
// A shared call can be the first thing that a call of another shareable rule evaluates, as ws is
// in primary = ws number: when the first calls of the two differ, the classifier looks through
// them, by evaluating their bodies, for a call that both evaluate first.
func (k *classifier) strip(u, c []*cont, owner *unit) ([]*cont, []*cont) {
	u, c, _ = k.stripShared(u, c, owner, nil, nil)
	return u, c
}

// stripShared is strip, and also returns the first characters of the calls and literals that it
// removed from c. When passed is set, it records there what the paths of u pass up to and including
// the last call or literal removed from them (leads), and when h is set, what the paths of both do.
func (k *classifier) stripShared(u, c []*cont, owner *unit, passed map[core.Node]bool, h *sharedCaptures) ([]*cont, []*cont, charset) {
	var shared charset
	var fu, fc []lead // the leads of which the paths of u and c are the rests
	for range 16 {
		var ru, rc map[core.Node]bool // what the paths of this round pass
		if passed != nil || h != nil {
			ru = map[core.Node]bool{}
		}
		if h != nil {
			rc = map[core.Node]bool{}
		}
		lu, lc := k.leads(u, fu, nil, nil, ru), k.leads(c, fc, nil, nil, rc)
		if !commonLead(lu, lc) {
			clear(ru)
			clear(rc)
			lu, lc = k.deepLeads(u, c, fu, fc, ru, rc)
			if lu == nil {
				return u, c, shared
			}
		}
		if k.rescans(lc) {
			return u, c, shared
		}
		if passed != nil {
			maps.Copy(passed, ru)
		}
		if h != nil {
			h.pass(ru, rc, k.copyOps)
		}
		k.recordShared(owner, lu, lc)
		for _, l := range lc {
			switch {
			case l.done:
			case l.call != nil:
				shared = shared.union(k.firstOf(l.call))
			case l.lit != nil:
				shared = shared.union(k.firstOf(l.lit))
			}
		}
		u, fu = rests(lu)
		c, fc = rests(lc)
	}
	return u, c, shared
}

// rescans reports whether the continuation evaluates its shared call again with a cost that
// nothing bounds: the memo does not answer the call, the rule scans input, and the continuation
// reaches the call after the end of a rule body, in what follows a call whose evaluations can nest
// without a bound and end at one position. Each of the nested evaluations that ends at the
// position of the unit then evaluates the call there again, as the option in
// e = "(" e? (ws ")")? does, where ws scans the same spaces once for each level, unless the
// scanning sources of ws are all scan sites (scanOnly), whose records answer each of those
// evaluations with a constant.
func (k *classifier) rescans(lc []lead) bool {
	for _, l := range lc {
		if l.call == nil {
			continue
		}
		if name := k.rules[l.call.Rule].Name; l.up && !k.memoAt(l.call) && k.ruleSrc[name] != nil && !k.scanOnly(name) {
			return true
		}
	}
	return false
}

// deepLeads looks for a shareable call that the unit and the continuation both evaluate first,
// through the bodies of the shareable calls that they evaluate first, and returns the leads of
// both at it, or nil. It records in pu and pc, when set, what the paths of u and of c pass up to it.
func (k *classifier) deepLeads(u, c []*cont, fu, fc []lead, pu, pc map[core.Node]bool) ([]lead, []lead) {
	none := ""
	su, sc := map[string]bool{}, map[string]bool{}
	k.leads(u, fu, &none, su, nil)
	k.leads(c, fc, &none, sc, nil)
	var both []string
	for n := range su {
		if sc[n] {
			both = append(both, n)
		}
	}
	slices.Sort(both)
	for _, n := range both {
		clear(pu)
		clear(pc)
		lu, lc := k.leads(u, fu, &n, nil, pu), k.leads(c, fc, &n, nil, pc)
		if commonLead(lu, lc) {
			return lu, lc
		}
	}
	return nil, nil
}

// commonLead reports whether every lead of a and b that examines input is the same shared call,
// or the same literal, and both have one.
func commonLead(a, b []lead) bool {
	var first *lead
	seen := [2]bool{}
	for i, ls := range [2][]lead{a, b} {
		for j := range ls {
			l := &ls[j]
			if l.done {
				continue
			}
			if l.call == nil && l.lit == nil || first != nil && !sameLead(first, l) {
				return false
			}
			first = l
			seen[i] = true
		}
	}
	return seen[0] && seen[1]
}

func sameLead(a, b *lead) bool {
	if a.call != nil || b.call != nil {
		return a.call != nil && b.call != nil && a.call.Rule == b.call.Rule && a.call.Level == b.call.Level
	}
	return a.lit.Text == b.lit.Text && a.lit.Fold == b.lit.Fold
}

// rests returns the paths after the leads that examine input, and those leads.
func rests(ls []lead) ([]*cont, []lead) {
	var out []*cont
	var from []lead
	for _, l := range ls {
		if !l.done {
			out = append(out, l.rest)
			from = append(from, l)
		}
	}
	return out, from
}

// committing reports whether, after the shared calls are removed, the first characters of the
// unit paths and of each continuation are disjoint, or the words with which the unit paths begin
// exclude the continuation, and the two evaluate no copying operation again on what the shared calls
// matched (repeatedCopy). It returns the first continuation that is neither.
func (k *classifier) committing(owner *unit, self []*cont, conts []contSpec) (bool, witness) {
	for _, cs := range conts {
		var passed map[core.Node]bool
		if cs.ended {
			passed = map[core.Node]bool{}
		}
		held := k.newSharedCaptures(owner)
		u, c, shared := k.stripShared(self, cs.paths, owner, passed, held)
		if op := k.repeatedCopy(u, c, held); op != nil {
			return false, witness{cs.what, op.src}
		}
		// A unit whose sources all lie in the shared calls repeats nothing beyond their cost.
		if !k.pathsContainSource(u) {
			continue
		}
		if cs.ended && endedSharedOn && shared.intersects(k.firstPaths(u, nil)) {
			return false, witness{what: cs.what}
		}
		if cs.ended && endedReadsOn && len(shared) > 0 && k.readsEarlier(owner, passed) {
			return false, witness{what: cs.what}
		}
		if !k.disjointStart(u, c, cs.ended, self) {
			return false, witness{what: cs.what}
		}
	}
	return true, witness{}
}

// endedSharedOn makes committing refuse a path that reentryPaths ended (contSpec.ended) when a
// call or literal removed from it as shared can begin with a character with which the rest of the
// alternative can begin. It is on by default; the variable is a test hook.
var endedSharedOn = true

// committingAtStart reports whether the first characters of the paths and of each continuation
// are disjoint, or the words with which the paths begin exclude the continuation, at the start of
// the paths themselves: unlike committing, it removes no shared call or literal and checks paths
// that contain no scanning source too. A path that can match without consuming input begins with
// any character (growNullableOn). It returns the first continuation that is neither.
func (k *classifier) committingAtStart(self []*cont, conts []contSpec) (bool, witness) {
	for _, cs := range conts {
		if growNullableOn && k.pathsMatchEmpty(self) {
			// A path that can match without consuming input matches at any character, which a
			// later alternative can then consume; the characters that its lookaheads examine are
			// not characters with which it begins.
			if !k.firstPaths(cs.paths, func(r string) charset { return k.follow[r] }).intersects(allChars) {
				continue
			}
			return false, witness{what: cs.what}
		}
		if !k.disjointStart(self, cs.paths, false, self) {
			return false, witness{what: cs.what}
		}
	}
	return true, witness{}
}

// growNullableOn makes committingAtStart treat a path that can match without consuming input as
// one that begins with any character. It is on by default; the variable is a test hook, whose off
// setting is the check that took the characters that the lookaheads of such a path examine for the
// characters with which it begins, which classified quadratic grammars such as
// E = ((E [x]* / "") !";" / "x" F) "x"; F = E "," linear.
var growNullableOn = true

// pathsMatchEmpty reports whether one of the paths can reach its end without consuming input.
func (k *classifier) pathsMatchEmpty(paths []*cont) bool {
	for _, p := range paths {
		empty := true
		for c := p; c != nil && empty; c = c.next {
			if _, null := k.firstItems(c.items); !null {
				empty = false
			}
		}
		if empty {
			return true
		}
	}
	return false
}

// disjointStart reports whether the first characters of the unit paths u and of the continuation
// paths c are disjoint, or the words with which the paths of u begin exclude c.
//
// ended marks continuation paths that reentryPaths ended (contSpec.ended): their end does not
// stop the alternative from running again after they consumed input (wordExcludes). unit are the
// paths of the whole unit, before the shared calls were removed from u.
func (k *classifier) disjointStart(u, c []*cont, ended bool, unit []*cont) bool {
	fu := k.firstPaths(u, nil)
	fc := k.firstPaths(c, func(r string) charset { return k.follow[r] })
	return !fu.intersects(fc) || k.excludedByWord(u, c, ended, unit)
}

// checkUnits checks condition 2: every unit that contains a scanning source is committing.
func (k *classifier) checkUnits() {
	for _, u := range k.units {
		if !u.hasSource {
			continue
		}
		if u.unsupported != "" {
			k.reason(u.rule, u.pos, "%s at %s contains %s, and %s, which the classifier does not analyze",
				u.kind, at(u.rule, u.pos), u.src, u.unsupported)
			continue
		}
		if u.growing {
			k.checkGrowingUnit(u)
			continue
		}
		if u.kind == unitStep {
			k.checkStepUnit(u)
			continue
		}
		if !k.unitFailsAfterSource(u) {
			continue
		}
		conts := k.withoutReentry(u)
		if u.kind == unitOperator {
			// An operator part that cannot fail after a source, whose right operand cannot fail, is
			// checked against what follows a refusal and, when the part can examine input beyond
			// its match, against the sibling parts that can win the selection over it; the sibling
			// parts of its round share the skip (operatorFailure).
			var refusable bool
			if conts, refusable = k.operatorFailure(u, conts); !refusable {
				continue
			}
		}
		if ok, what := k.committing(u, u.self, conts); !ok {
			if decidedUnitsOn {
				ok, why := k.unitDecided(u, conts)
				if ok {
					continue
				}
				if why != "" {
					what.what += " (" + why + ")"
				}
			}
			u.nc, u.witness = true, what
		}
	}
}

// --- Growth ---

// leftPaths follows the alternative alt of a rule of the cycle through the calls of rules of the
// cycle to the left calls of leaders, and returns what follows those calls. first are the paths on
// which the alternative evaluates something other than a left call first, from that point, so
// that the first step of the growth can continue the unit. With grower set, the alternative is
// one of the leader grower: in the first step of its growth its own left calls read the failed
// seed and end their paths, while a left call of another leader can match and is a path of first.
func (k *classifier) leftPaths(start *cont, cycle int, grower string) (paths, first []*cont, ok bool) {
	return k.leftPathsOf(start, cycle, grower, false)
}

// leftPathsOf is leftPaths, and with member set the alternative is one of a rule that is not a
// leader (grower is empty). The growth of any leader of the cycle that reaches the rule can
// evaluate it, so when the cycle has more than one leader a left call of a leader can be one of
// another leader than the one that grows, which starts a growth of its own there and can match in
// the first step: it is a path of first, and the unit is checked as an alternative that is not
// growing on all its paths.
func (k *classifier) leftPathsOf(start *cont, cycle int, grower string, member bool) (paths, first []*cont, ok bool) {
	return k.leftWalk(start, cycle, grower, member, false)
}

// leftWalk is leftPathsOf. With seeds set and a grower, a left call of another leader Q of the
// cycle is looked through (otherLeaderSeeds) instead of being a path of first as a whole.
func (k *classifier) leftWalk(start *cont, cycle int, grower string, member, seeds bool) (paths, first []*cont, ok bool) {
	ok = true
	others := member && memberStartOn && k.leaderCount(cycle) > 1
	budget := leadBudget
	var visit func(p *cont, depth int)
	visit = func(p *cont, depth int) {
		for {
			k.control.Poll()
			budget--
			if budget < 0 || p == nil || len(p.items) == 0 {
				ok = false
				return
			}
			rest := p.rest()
			switch n := p.items[0].(type) {
			case *core.Capture:
				p = rest.then(n.Body)
			case *core.Drop:
				p = rest.then(n.Body)
			case *core.Text:
				p = rest.then(n.Body)
			case *core.Seq:
				if len(n.Items) == 0 {
					first = append(first, rest)
					return
				}
				p = rest.then(n.Items...)
			case *core.Choice:
				for _, alt := range n.Alts {
					visit(rest.then(alt.Body), depth)
				}
				return
			case *core.Pred, *core.BindNode, *core.Cut, *core.Succeed, *core.Anchor:
				// Nothing is examined before a left call that follows: the growth goes on there.
				if len(rest.items) == 0 {
					first = append(first, rest)
					return
				}
				p = rest
			case *core.Call, *core.Nest:
				name, ok := k.calledRule(n)
				if !ok {
					first = append(first, p)
					return
				}
				if _, plain := k.plainCall(n); !k.an.Cyclic[name] || k.an.Cycle[name] != cycle || !plain {
					if len(rest.items) > 0 && k.passesBefore(n, leftExamine) {
						// A call that can match without examining the input: what follows it
						// can start a growth, and the call may also examine input first.
						if !k.examinesNothing(name, map[string]bool{}, true) {
							first = append(first, p)
						}
						p = rest
						continue
					}
					first = append(first, p)
					return
				}
				if k.an.Leaders[name] {
					if seeds && grower != "" && name != grower && otherLeaderSeedsOn {
						if rests, seedPaths, ok := k.otherLeaderSeeds(rest, cycle, grower, name); ok {
							paths = append(paths, rests...)
							first = append(first, seedPaths...)
							return
						}
					}
					paths = append(paths, rest)
					if grower != "" && name != grower || others {
						first = append(first, p)
					}
					return
				}
				if depth > len(k.rules) {
					ok = false
					return
				}
				p = rest.then(k.bodyItems(name)...)
				depth++
			default:
				first = append(first, p)
				return
			}
		}
	}
	visit(start, 0)
	return paths, first, ok
}

// otherLeaderSeeds looks through a left call of the leader other, which is not grower, at a
// position where the growth of grower is in progress, with after what follows the call. The call
// starts a growth of other there, each step of which evaluates the alternatives of other at the
// position:
//
//   - An alternative that reaches a left call of grower reads the growing result of grower, and
//     one that reaches a left call of other reads the growing result of other; neither examines
//     input before. What follows those calls, and then after, is returned in rests, which the
//     caller requires to be bounded as it does the rests after a left call of grower.
//   - Any other alternative is a seed of other, which examines the input from the position. It
//     is returned as a path of first up to the end of the body of other, which goes on as the
//     end of a rule body does: the first characters there are the FOLLOW set of other, which
//     holds what follows its left calls in its own body, and so what the later steps of its
//     growth examine first, as well as what follows each call of it.
//
// It reports false, so that the caller compares the call as a whole, when an alternative reaches
// a left call of a third leader of the cycle or the walk cannot be followed within its budget.
func (k *classifier) otherLeaderSeeds(after *cont, cycle int, grower, other string) (rests, seeds []*cont, ok bool) {
	mark := &cont{next: after, end: endRule, rule: other}
	ok = true
	budget := otherLeaderBudget
	// The walk enters a rule of the cycle that is not a leader only by a left call and ends at
	// every leader, and each cycle of left calls holds a leader, so it enters no rule twice in one
	// nesting and needs no bound on its depth. otherLeaderBudget bounds its steps whatever
	// happens, and running out of it compares the call as a whole.
	var visit func(p *cont)
	visit = func(p *cont) {
		for ok {
			k.control.Poll()
			budget--
			if budget < 0 || p == nil || len(p.items) == 0 {
				ok = false
				return
			}
			rest := p.rest()
			switch n := p.items[0].(type) {
			case *core.Capture:
				p = rest.then(n.Body)
			case *core.Drop:
				p = rest.then(n.Body)
			case *core.Text:
				p = rest.then(n.Body)
			case *core.Seq:
				if len(n.Items) == 0 {
					seeds = append(seeds, k.seedPath(rest, mark))
					return
				}
				p = rest.then(n.Items...)
			case *core.Choice:
				for _, alt := range n.Alts {
					visit(rest.then(alt.Body))
				}
				return
			case *core.Call, *core.Nest:
				name, called := k.calledRule(n)
				if _, plain := k.plainCall(n); !called || !k.an.Cyclic[name] || k.an.Cycle[name] != cycle || !plain {
					seeds = append(seeds, k.seedPath(p, mark))
					return
				}
				if k.an.Leaders[name] {
					if name != grower && name != other {
						ok = false
						return
					}
					rests = append(rests, rest)
					return
				}
				p = rest.then(k.bodyItems(name)...)
			default:
				// A predicate, a cut or anything that examines input begins a seed: it is
				// compared from there, and what it examines is among the first characters.
				seeds = append(seeds, k.seedPath(p, mark))
				return
			}
		}
	}
	visit(mark.then(k.bodyItems(other)...))
	return rests, seeds, ok
}

// seedPath returns the path p of a seed of a leader up to mark, the end of the body of that
// leader, where it ends as the end of a rule body does, without what follows the call.
func (k *classifier) seedPath(p, mark *cont) *cont {
	if p == mark {
		return &cont{end: endRule, rule: mark.rule}
	}
	if p == nil {
		return nil
	}
	return &cont{items: p.items, next: k.seedPath(p.next, mark), end: p.end, rule: p.rule, inner: p.inner}
}

// otherLeaderSeedsOn makes withoutReentry look through a left call of another leader of the cycle
// (otherLeaderSeeds). It is on by default; the variable is a test hook, whose off setting compares
// the call as a whole, which refused grammars such as S = S "w" / "(" S #cut ")" / R "z";
// R = (R "b" / "c") / S "y", whose seed "c" of R cannot begin as the unit "(" S #cut ")" does.
var otherLeaderSeedsOn = true

// otherLeaderBudget bounds the steps of otherLeaderSeeds; a test hook lowers it.
var otherLeaderBudget = leadBudget

// memberStartOn makes leftPathsOf count, for a unit of a rule that is not a leader, a left call of
// a leader of a cycle with more than one leader as a path of first. It is on by default; the
// variable is a test hook, whose off setting is the reading that ended those paths there and so
// did not check the unit on all its paths, which classified grammars such as
// E = "y" "z" / E "e" / F "f"; T = "w" "v" / T "u" / E "t"; F = T "x" / "x" H; H = E ";" linear.
var memberStartOn = true

// leaderCount returns the number of leaders of the cycle.
func (k *classifier) leaderCount(cycle int) int {
	n := 0
	for _, r := range k.rules {
		if k.an.Leaders[r.Name] && k.an.Cyclic[r.Name] && k.an.Cycle[r.Name] == cycle {
			n++
		}
	}
	return n
}

// growStartOn makes the check of a growing unit of a leader compare the paths on which its first
// step goes on at its start with the later alternatives of its choice at that start, without
// removing shared calls and whether or not the paths contain a scanning source (committingAtStart).
// It is on by default; the variable is a test hook, whose off setting is the check that skipped
// the paths without a scanning source after the shared calls, which classified quadratic grammars
// such as E = (E [x]* / "") "x" / "x" F; F = E ";" linear.
var growStartOn = true

// checkGrowingUnit checks a growing unit. In each step of a growth after the first its left call
// reads the seed, and it examines the input from the end of the seed; its continuations are the
// later alternatives that can make a left call before they consume input, from that call
// (laterLeftPaths), and what follows the calls that start the growth.
func (k *classifier) checkGrowingUnit(u *unit) {
	grower := ""
	if k.an.Leaders[u.rule] {
		grower = u.rule
	}
	self, first, ok := k.leftPathsOf(u.self[0], u.cycle, grower, grower == "")
	if !ok {
		k.reason(u.rule, u.pos, "the growing alternative at %s contains %s, and the classifier cannot follow its left calls",
			at(u.rule, u.pos), u.src)
		return
	}
	var conts []contSpec
	for _, alt := range u.choice.Alts[u.index+1:] {
		later := alt.Body
		paths, ok := k.laterLeftPaths(u, later)
		if ok && len(paths) == 0 {
			continue
		}
		if !ok {
			k.reason(u.rule, u.pos, "the growing alternative at %s contains %s, and the classifier cannot follow its left calls",
				at(u.rule, u.pos), u.src)
			return
		}
		// A later alternative that succeeds after its left call ends the step with a longer result,
		// and the next step reads it as the seed: past the end of the rule body it continues after
		// the seed reads too, so it reads the FOLLOW sets with them.
		conts = append(conts, contSpec{paths: paths,
			what: fmt.Sprintf("the later alternative %s at %s from its left call", k.showOf(later), at(u.rule, k.posOf(later)))})
	}
	starts, ok := k.growthStarts(u.cycle)
	if !ok {
		k.reason(u.rule, u.pos, "the growing alternative at %s contains %s, and its cycle can grow from a call of a rule that is not a leader",
			at(u.rule, u.pos), u.src)
		return
	}
	conts = append(conts, starts...)
	if ok, what := k.committing(u, self, conts); !ok {
		u.nc, u.witness = true, what
		return
	}
	if u.afterInput {
		if ok, what := k.committing(u, u.self, u.conts); !ok {
			u.nc, u.witness = true, what
			return
		}
	}
	// The unit of a leader is evaluated only in steps of its growth; in the first step the paths
	// through its own left calls fail at them. The unit of another rule of the cycle is evaluated
	// in the steps of the growths that reach it, and, when the rule is called where its cycle does
	// not grow, as an alternative that is not growing, after the leaders that it calls have grown.
	switch {
	case grower != "" && len(first) > 0:
		// The paths of first match at the position where the rule grows in the first step, and a
		// later step that fails after its read of the seed goes on to the later alternatives
		// there, which the first step did not evaluate when one of those paths matched. Unless
		// the later alternatives cannot begin with what those paths begin with, they consume the
		// character at that position and evaluate, at the positions after it, what no step
		// evaluated before, as "x" F does in E = (E [x]* / "") "x" / "x" F; F = E ";", where each
		// nested growth scans the rest of the x again. So the check removes no shared call and
		// checks the paths whether or not they contain a scanning source themselves.
		ok, what := k.committing(u, first, u.conts)
		if ok && growStartOn {
			ok, what = k.committingAtStart(first, u.conts)
		}
		if !ok {
			u.nc, u.witness = true, what
		}
	case grower == "" && (len(first) > 0 || k.startsGrowth(u.rule)):
		if ok, what := k.committing(u, u.self, u.conts); !ok {
			u.nc, u.witness = true, what
		}
	}
}

// laterLeftCallsOn makes the check of a growing unit count every later alternative that can make a
// left call before it consumes input as a continuation (laterLeftPaths). It is on by default; the
// variable is a test hook, whose off setting is the check that counted only the later alternatives
// that make the left call before they examine the input, which classified the quadratic grammar
// E = E R "!" / &"x" (E "a" / "x"); R = R "a" / "a" linear.
var laterLeftCallsOn = true

// laterLeftPaths returns what follows the left calls that a step can make, before it consumes
// input, once the growing unit u failed and the step goes on to the alternative later of its
// choice. Such a call reads the seed, whatever the step examined before it at the position of the
// growth, and what follows it examines the input from the end of the seed, where u examined it.
// A path that reaches the end of the body of a rule that is not a leader goes on after the left
// calls of the rule. It reports false when a left call is in an expression that the walk does not
// follow.
func (k *classifier) laterLeftPaths(u *unit, later core.Node) (paths []*cont, ok bool) {
	if !laterLeftCallsOn {
		if !k.startsWithLeftCall(u.rule, later, leftExamine) {
			return nil, true
		}
		paths, _, ok = k.leftPaths(u.after.then(later), u.cycle, "")
		return paths, ok
	}
	ended := map[string]bool{}
	work := []*cont{u.after.then(later)}
	for len(work) > 0 {
		walk := k.leftReads(work[0], nil, u.cycle)
		work = work[1:]
		if !walk.ok {
			return nil, false
		}
		paths = append(paths, walk.paths...)
		for _, rule := range walk.ends {
			if ended[rule] || k.an.Leaders[rule] {
				continue
			}
			ended[rule] = true
			for _, s := range k.sites {
				if s.callee == rule && s.mayStart && k.sameCycle(s.caller, rule) {
					work = append(work, s.cont)
				}
			}
		}
	}
	return paths, true
}

// startsGrowth reports whether the rule, a rule of a left-recursion cycle other than a leader, can
// be evaluated where its cycle does not grow: when a call that is not a left call evaluates it, or
// one that can run after its caller's body consumed input, or it is the start rule, or a left call
// evaluates it in the body of such a rule. Its left calls of
// leaders then start the growths, and the parser continues after them when the growths end.
func (k *classifier) startsGrowth(rule string) bool {
	if k.starters == nil {
		k.starters = map[string]bool{}
		var add func(r string)
		add = func(r string) {
			if k.starters[r] || !k.an.Cyclic[r] || k.an.Leaders[r] {
				return
			}
			k.starters[r] = true
			for _, s := range k.sites {
				if s.caller == r && s.mayStart && k.sameCycle(r, s.callee) {
					add(s.callee)
				}
			}
		}
		add(k.start)
		for _, s := range k.sites {
			// A call after something that can match nothing is a left call only when that matches
			// nothing; after input it is outside the growths of its cycle at its position.
			if k.outside[s.call] || !s.mustStart {
				add(s.callee)
			}
		}
	}
	return k.starters[rule]
}

// reachesCycleCall reports whether the path p can evaluate a call of a rule of the cycle of rule
// before it consumes input, through the ends of the bodies after which it continues.
func (k *classifier) reachesCycleCall(rule string, p *cont) bool {
	for ; p != nil; p = p.next {
		for _, it := range p.items {
			found, through := k.leftScan(rule, it, leftConsume, 0)
			if found {
				return true
			}
			if !through {
				return false
			}
		}
	}
	return false
}

// growthStarts returns what follows the calls that start a growth of the cycle: the calls of its
// rules other than left calls, and the start of the parse when the start rule is on the cycle. In
// a cycle with more than one leader, a left call of a leader in the body of another rule starts a
// growth too where only the growth of another leader is in progress, and the step of that one goes
// on after the call at the position where the growth of the first ended. It fails when a call that
// starts a growth is of a rule whose left calls it cannot follow.
func (k *classifier) growthStarts(cycle int) ([]contSpec, bool) {
	var out []contSpec
	var inner []contSpec
	multi := leaderStartsOn && k.leaderCount(cycle) > 1
	if k.an.Cyclic[k.start] && k.an.Cycle[k.start] == cycle && !k.an.Leaders[k.start] {
		paths, ok := k.memberStarts(k.start, &cont{end: endRule, rule: k.start}, cycle)
		if !ok {
			return nil, false
		}
		out = append(out, contSpec{paths: paths, what: "what follows the start of the parse"})
	}
	for _, s := range k.sites {
		if !k.an.Cyclic[s.callee] || k.an.Cycle[s.callee] != cycle {
			continue
		}
		what := fmt.Sprintf("what follows the call %s at %s", s.callee, at(s.caller, k.posOf(s.call)))
		if k.sameCycle(s.caller, s.callee) && s.mustStart {
			if multi && k.an.Leaders[s.callee] && s.caller != s.callee {
				inner = append(inner, contSpec{paths: []*cont{s.cont}, what: what})
			}
			continue
		}
		paths := []*cont{s.cont}
		if !k.an.Leaders[s.callee] {
			var ok bool
			if paths, ok = k.memberStarts(s.callee, s.cont, cycle); !ok {
				return nil, false
			}
		}
		out = append(out, contSpec{paths: paths, what: what})
	}
	return append(out, inner...), true
}

// leaderStartsOn makes growthStarts count the left calls of a leader in the bodies of the other
// rules of a cycle with more than one leader. It is on by default; the variable is a test hook,
// whose off setting leaves what follows such a growth to the check of the alternative that makes
// the call.
var leaderStartsOn = true

// memberStarts follows the body of the member rule, called where its cycle does not grow, through
// the left calls of members of the cycle to the left calls of leaders, which start the growths,
// and returns what follows those calls, continued by after. It fails when a left call of the cycle
// is in an expression that it does not follow. Applied to the body of a leader, followed by its
// end, it gives the step tails of the leader (addStepUnits).
func (k *classifier) memberStarts(rule string, after *cont, cycle int) (paths []*cont, ok bool) {
	paths, _, ok = k.memberStartsOf(rule, after, cycle)
	return paths, ok
}

// memberStartsOf is memberStarts, and also returns nullCall: when the cycle has more than one
// leader, a left call of a leader that can match nothing after which a call of a rule of the cycle
// can run before input is consumed, in the same body or after the ends of the bodies of the rules
// of the cycle that the path entered on the way (reachesCycleCall).
func (k *classifier) memberStartsOf(rule string, after *cont, cycle int) (paths []*cont, nullCall core.Node, ok bool) {
	// after marks the end of the body itself when it is the end of rule (the step tails of a
	// leader, or the start rule); otherwise the path marks it.
	start := &cont{items: []core.Node{k.ruleBody(rule)}, next: after}
	if after.next != nil || after.end != endRule || after.rule != rule {
		start = k.bodyThen(rule, after)
	}
	walk := k.leftReads(start, after, cycle)
	return walk.paths, walk.nullCall, walk.ok
}

// leftWalkResult is the result of leftReads.
type leftWalkResult struct {
	paths    []*cont   // what follows the left calls of leaders
	nullCall core.Node // as memberStartsOf returns it
	ends     []string  // the rules at the end of whose bodies a path arrived without such a call
	ok       bool      // whether the walk followed every left call of the cycle
}

// leftReads follows the path start, as long as it can go on without consuming input, through the
// left calls of members of the cycle to the left calls of leaders. A path ends where start does,
// or at after. The walk fails when a left call of the cycle is in an expression that it does not
// follow, such as a lookahead or a repetition.
func (k *classifier) leftReads(start, after *cont, cycle int) leftWalkResult {
	return k.leftReadsOf(start, after, cycle, func(string) leaderCall { return leaderRead })
}

// leaderCall says what leftReadsOf does with a left call of a leader.
type leaderCall uint8

const (
	leaderRead    leaderCall = iota // the path ends, and what follows the call is a result
	leaderEntered                   // the walk goes on in the body of the leader
	leaderPassed                    // the path ends without a result
)

// leftReadsOf is leftReads with the left calls of leaders treated as call tells. Where a leader
// that is entered or passed can match nothing, the walk goes on after the call too. A walk that
// fails returns what the paths that it can follow gave.
func (k *classifier) leftReadsOf(start, after *cont, cycle int, call func(leader string) leaderCall) leftWalkResult {
	var paths []*cont
	var nullCall core.Node
	var ends []string
	ok := true
	multi := k.leaderCount(cycle) > 1
	budget := leadBudget
	inCycle := func(n core.Node) bool {
		for _, id := range k.facts.source.Facts.LeftCalls(n, false) {
			if name := k.rules[id].Name; k.an.Cyclic[name] && k.an.Cycle[name] == cycle {
				return true
			}
		}
		return false
	}
	var visit func(p *cont, depth int)
	visit = func(p *cont, depth int) {
		for {
			k.control.Poll()
			budget--
			if budget < 0 || depth > len(k.rules) {
				ok = false
				return
			}
			if len(p.items) == 0 {
				if p.next == nil && p.end == endRule {
					ends = append(ends, p.rule)
				}
				if p.next == nil || p.next == after {
					return
				}
				p = p.next
				continue
			}
			rest := p.rest()
			switch n := p.items[0].(type) {
			case *core.Capture:
				p = rest.then(n.Body)
			case *core.Drop:
				p = rest.then(n.Body)
			case *core.Text:
				p = rest.then(n.Body)
			case *core.Seq:
				p = rest.then(n.Items...)
			case *core.Choice:
				for _, alt := range n.Alts {
					visit(rest.then(alt.Body), depth)
				}
				return
			case *core.Opt:
				visit(rest.then(n.Body), depth)
				p = rest
			case *core.Call, *core.Nest:
				if name, called := k.calledRule(n); called && k.an.Cyclic[name] && k.an.Cycle[name] == cycle {
					if _, plain := k.plainCall(n); !plain {
						ok = false
						return
					}
					if k.an.Leaders[name] {
						switch call(name) {
						case leaderRead:
							paths = append(paths, rest)
							if multi && nullCall == nil && k.nullableOf(n) && k.reachesCycleCall(name, rest) {
								nullCall = n
							}
							return
						case leaderEntered:
							visit(k.bodyThen(name, rest), depth+1)
						}
						if !k.nullableOf(n) {
							return
						}
						p = rest
						continue
					}
					p = k.bodyThen(name, rest)
					depth++
					continue
				}
				if inCycle(n) {
					ok = false
				}
				if !k.nullableOf(n) {
					return
				}
				p = rest
			default:
				if inCycle(n) {
					ok = false
				}
				if !k.nullableOf(n) {
					return
				}
				p = rest
			}
		}
	}
	visit(start, 0)
	return leftWalkResult{paths: paths, nullCall: nullCall, ends: ends, ok: ok}
}

// bodyThen returns the path that evaluates the body of rule and then after, which follows the call
// of rule. The path marks the end of the body (cont.end and cont.rule with a next), which the
// walkers of paths pass, so that bodyEnds can tell in whose body a path is.
//
// The body of a leader is one step of its growth: at its end the next step reads the result as the
// seed and goes on after a left call of the leader, and after goes on only once the growth ended.
// So the path ends there as the end of a rule body does, where it goes on after every call of the
// leader, the reads of the seed and the call that after follows included. Every walk that enters
// the body of a rule and goes on after the call takes its path from here.
func (k *classifier) bodyThen(rule string, after *cont) *cont {
	body := &cont{items: k.bodyItems(rule), next: after, end: endRule, rule: rule}
	if k.an.Leaders[rule] && grownEndOn {
		body.next = nil
	}
	return body
}

// grownEndOn makes a path that entered the body of a leader go on at its end after every call of
// the leader (bodyThen). It is on by default; the variable is a test hook, whose off setting is
// the classifier that went on only after the call, as if the growth took one step, which
// classified the quadratic grammar L = L [ab] / "a" / X "y"; X = "ab" X "!" / L "z" linear.
var grownEndOn = true

// checkGrowth checks condition 3: no scanning source is evaluated at the position where a
// left-recursion cycle grows, other than inside a call of a memoized rule that is not on the
// cycle, because each step of the growth evaluates the bodies of the cycle again there.
func (k *classifier) checkGrowth() {
	seen := map[*source]bool{}
	k.stepRules = map[string]bool{}
	for _, r := range k.rules {
		if !k.reach[r.Name] || !k.an.Cyclic[r.Name] {
			continue
		}
		cycle := k.an.Cycle[r.Name]
		var visit func(n core.Node) bool // returns whether n can match without consuming input
		report := func(s *source) {
			if seen[s] {
				return
			}
			seen[s] = true
			k.cause(CauseRegrowth, ClassPoly, 2, s.rule, s.pos, "%s: %s is evaluated in each step of the growth of the left-recursive rule %s, at the position where it grows",
				degreeText(ClassPoly, 2), s, r.Name)
		}
		visit = func(n core.Node) bool {
			k.control.Poll()
			switch n := n.(type) {
			case *core.Call:
				name := k.rules[n.Rule].Name
				if k.byName[name] == nil {
					return true
				}
				if k.an.Cyclic[name] && k.an.Cycle[name] == cycle {
					return k.nullableOf(n)
				}
				if !k.memoAt(n) {
					if s := k.ruleSrc[name]; s != nil {
						report(s)
					}
				}
				return k.nullableOf(n)
			case *core.Seq:
				for _, it := range n.Items {
					if !visit(it) {
						return false
					}
				}
				return true
			case *core.Choice:
				null := false
				for _, alt := range n.Alts {
					null = visit(alt.Body) || null
				}
				return null
			case *core.Repeat:
				if n.Max == 0 {
					return true
				}
				if n.Max < 0 && !k.runSiteOf(n) {
					report(k.sourceAt(r.Name, n, CauseRestartedRepetition, "the repetition "+k.showOf(n)))
					walkNodes(n.Body, func(x core.Node) {
						k.control.Poll()
						if c, ok := k.calledRule(x); ok {
							maps.Copy(k.stepRules, k.reachable(c))
						}
					})
				}
				visit(n.Body)
				return k.nullableOf(n)
			case *core.Opt:
				visit(n.Body)
				return true
			case *core.Look:
				visit(n.Body)
				return true
			case *core.Capture:
				return visit(n.Body)
			case *core.Drop:
				return visit(n.Body)
			case *core.Text:
				return visit(n.Body)
			case *core.Label, *core.Recover, *core.Missing, *core.Stream:
				operand, rec, _ := attributes(n)
				if rec != nil && !k.reused(rec.Skip) {
					report(k.sourceAt(r.Name, n, CauseRecoverySkip, "the skip expression "+k.showOf(rec.Skip)+" of #recover"))
				}
				visit(operand)
				return k.nullableOf(n)
			case *core.OperatorsRule:
				report(k.sourceAt(r.Name, n, CauseRegrowth, "the operators that the Operators Rule applies"))
				return k.nullableOf(n)
			case *core.Pred, *core.BindNode:
				if s := k.predicateSource[n]; s != nil {
					report(s)
				}
				return true
			}
			return k.nullableOf(n)
		}
		visit(k.ruleBody(r.Name))
	}
}

// sourceAt returns the source recorded at n, so that one cause is reported once.
func (k *classifier) sourceAt(rule string, n core.Node, kind ComplexityCauseKind, what string) *source {
	key := sourceKey{rule, k.posOf(n), what}
	if s := k.sourceIndex[key]; s != nil {
		return s
	}
	s := &source{rule: rule, pos: k.posOf(n), what: what, kind: kind}
	k.sourceIndex[key] = s
	return s
}

type sourceKey struct {
	rule string
	pos  ast.Pos
	what string
}

// --- Nesting ---

// checkNesting turns the units that are not committing into causes. A unit restarts the scans
// inside it once for each evaluation of the construct that holds it, so it costs more than the
// input only when that construct is evaluated repeatedly: inside a repetition, an Operators Rule
// or a recursion. Units that are not committing and nested in one another multiply: the degree is
// one more than the length of the longest chain of them. A chain that passes through itself, by
// a recursion of rule calls, has no bound that the classifier knows.
func (k *classifier) checkNesting() {
	var nc []*unit
	for _, u := range k.units {
		if u.nc {
			nc = append(nc, u)
		}
	}
	if len(nc) == 0 {
		return
	}
	// ncIn[r] are the units that are not committing in the rules that r reaches.
	ncByRule := map[string][]*unit{}
	for _, u := range nc {
		ncByRule[u.rule] = append(ncByRule[u.rule], u)
	}
	inner := map[*unit][]*unit{}
	for _, u := range nc {
		seen := map[*unit]bool{}
		add := func(v *unit) {
			if v.nc && !seen[v] {
				seen[v] = true
				inner[u] = append(inner[u], v)
			}
		}
		for _, v := range u.inner {
			add(v)
		}
		for _, c := range slices.Sorted(maps.Keys(u.calls)) {
			for _, r := range slices.Sorted(maps.Keys(k.reachable(c))) {
				for _, v := range ncByRule[r] {
					add(v)
				}
			}
		}
	}
	// Units that can reach a cycle of nesting have no bound.
	state := map[*unit]int{} // 0 unvisited, 1 on the stack, 2 done
	unbounded := map[*unit]bool{}
	var dfs func(u *unit) bool
	dfs = func(u *unit) bool {
		k.control.Poll()
		switch state[u] {
		case 1:
			return true
		case 2:
			return unbounded[u]
		}
		state[u] = 1
		bad := false
		for _, v := range inner[u] {
			if dfs(v) {
				bad = true
			}
		}
		state[u] = 2
		unbounded[u] = bad
		return bad
	}
	for _, u := range nc {
		dfs(u)
	}
	// depth[v] is the length of the longest chain of repeated units that ends at v.
	depth := map[*unit]int{}
	from := map[*unit]*unit{}
	var order []*unit
	done := map[*unit]bool{}
	var topo func(u *unit)
	topo = func(u *unit) {
		if done[u] || unbounded[u] {
			return
		}
		done[u] = true
		for _, v := range inner[u] {
			topo(v)
		}
		order = append(order, u)
	}
	for _, u := range nc {
		topo(u)
	}
	for _, u := range order {
		if u.repeated != "" || k.repeatedRule(u.rule) != "" {
			depth[u] = max(depth[u], 1)
		}
		// A repetition that each step of a growth evaluates repeats what it calls once more.
		if k.stepRules[u.rule] {
			depth[u] = max(depth[u], 2)
		}
	}
	for i := len(order) - 1; i >= 0; i-- {
		u := order[i]
		if depth[u] == 0 {
			continue
		}
		for _, v := range inner[u] {
			if !unbounded[v] && depth[u]+1 > depth[v] {
				depth[v], from[v] = depth[u]+1, u
			}
		}
	}
	for _, u := range nc {
		switch {
		case u.kind == unitStep:
			// As for a growing unit, whose left call is a call of its recursion, the classifier
			// gives no degree for a step that is not committing.
			k.reason(u.rule, u.pos, "%s", k.stepMessage(u))
		case unbounded[u]:
			k.reason(u.rule, u.pos, "%s at %s is not committing against %s, and units that are not committing are nested in it without bound through a recursion of rule calls",
				u.kind, at(u.rule, u.pos), u.witness)
		case depth[u] == 0:
			k.reason(u.rule, u.pos, "%s at %s contains %s and is not committing against %s",
				u.kind, at(u.rule, u.pos), u.src, u.witness)
		case k.leaf(u, inner, unbounded):
			degree := depth[u] + 1
			root := u
			var chain []string
			for v := from[u]; v != nil; v = from[v] {
				chain = append(chain, fmt.Sprintf("%s at %s", v.kind, at(v.rule, v.pos)))
				root = v
			}
			why := root.repeated
			if why == "" {
				why = k.repeatedRule(root.rule)
			}
			src := u.src
			msg := fmt.Sprintf("%s: after %s at %s fails, %s", degreeText(ClassPoly, degree), u.kind, at(u.rule, u.pos), k.repeats(u))
			for _, c := range chain {
				msg += "; it is evaluated again inside " + c
			}
			msg += "; this repeats in " + why
			kind := src.kind
			if kind == CauseRestartedRepetition && u.kind == unitLookahead {
				kind = CauseLookaheadScan
			}
			k.cause(kind, ClassPoly, degree, src.rule, src.pos, "%s", msg)
		}
	}
}

// repeats describes what the continuation of u repeats of the cost of u.
func (k *classifier) repeats(u *unit) string {
	switch {
	case u.witness.copy != nil:
		return fmt.Sprintf("%s can evaluate %s again, which again copies what the calls or literals that the two share matched",
			u.witness.what, u.witness.copy)
	case u.src.copies:
		return fmt.Sprintf("%s can start again inside the input that %s copied, which can then be copied again", u.witness, u.src)
	}
	return fmt.Sprintf("%s can start again inside the input that %s examined", u.witness, u.src)
}

// leaf reports whether u has no bounded unit that is not committing inside it.
func (k *classifier) leaf(u *unit, inner map[*unit][]*unit, unbounded map[*unit]bool) bool {
	for _, v := range inner[u] {
		if !unbounded[v] {
			return false
		}
	}
	return true
}

// repeatedRule says why the rule can be evaluated many times in a parse: it is on a recursion of
// rule calls, or it is called repeatedly from a rule. It is "" for a rule that is evaluated a
// bounded number of times.
func (k *classifier) repeatedRule(rule string) string {
	if k.repeatedRules == nil {
		k.repeatedRules = map[string]string{}
		var queue []string
		for _, r := range k.rules {
			if k.reach[r.Name] && k.recursive[r.Name] {
				k.repeatedRules[r.Name] = "the recursion of rule " + r.Name
				queue = append(queue, r.Name)
			}
		}
		for _, s := range k.sites {
			if s.repeated != "" && k.repeatedRules[s.callee] == "" {
				k.repeatedRules[s.callee] = s.repeated
				queue = append(queue, s.callee)
			}
		}
		for len(queue) > 0 {
			r := queue[0]
			queue = queue[1:]
			for _, s := range k.sites {
				if s.caller == r && k.repeatedRules[s.callee] == "" {
					k.repeatedRules[s.callee] = k.repeatedRules[r]
					queue = append(queue, s.callee)
				}
			}
		}
	}
	return k.repeatedRules[rule]
}

// pathsContainSource reports whether what remains of a unit after its shared calls contains a
// scanning source.
func (k *classifier) pathsContainSource(paths []*cont) bool {
	for _, p := range paths {
		for c := p; c != nil; c = c.next {
			for _, it := range c.items {
				if it == nil {
					continue
				}
				if isRightOperand(it) {
					return true
				}
				if k.containsSource(it) {
					return true
				}
			}
			if c.next == nil && c.end != endNone {
				return true
			}
		}
	}
	return false
}
