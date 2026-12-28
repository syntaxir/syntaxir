package complexity

import (
	"maps"

	"syntaxir.dev/sxir/internal/ir/core"
)

// copyOp is a copying operation that is a scanning source.
type copyOp struct {
	expr core.ActionExpr // the operation: a concatenation, a comparison or a call of a built-in function
	src  *source
}

// --- Copying actions in paths ---
//
// The action of a rule runs where its body ends, and an inline action is the action of a hidden
// rule. A path that looks into the body of a rule leaves its call behind, and with it the action, so
// an action whose copying operation is a scanning source stands in the path as a node of its own,
// after the body: in r = "a" r? (s "d" / ""), s = x:(w "c") => text($x) + "y", the alternative
// s "d" still copies the text of x after the calls and literals of s that it shares with its
// continuation are removed.

// actionMarksOn makes the paths that look into the body of a rule keep its copying action
// (bodyItems). It is on by default; the variable is a test hook, whose off setting is the classifier
// that dropped the action with the call.
var actionMarksOn = true

// actionMark returns the node that stands in a path for the copying operations of the action of
// rule, or of the actions of its Operators Rule. It examines no input and cannot fail, as an
// action cannot make a rule fail, and it is a scanning source.
func (k *classifier) actionMark(rule string) *core.Succeed {
	m := k.actionMarks[rule]
	if m == nil {
		m = &core.Succeed{}
		k.actionMarks[rule] = m
		k.markRules[m] = rule
		k.srcNodes[m] = true
		k.spell(m, k.spelling(k.ruleBody(rule)))
	}
	return m
}

// markedRule returns the rule for whose action n stands in a path, when n is an actionMark.
func (k *classifier) markedRule(n core.Node) (string, bool) {
	m, ok := n.(*core.Succeed)
	if !ok {
		return "", false
	}
	rule, ok := k.markRules[m]
	return rule, ok
}

// bodyItems returns the items with which a path that looks into rule goes on: the body of the rule,
// then the mark of its action when a copying operation in it is a scanning source.
func (k *classifier) bodyItems(rule string) []core.Node {
	items := []core.Node{k.ruleBody(rule)}
	if actionMarksOn && k.actionSource[rule] != nil {
		items = append(items, k.actionMark(rule))
	}
	return items
}

// --- Copies of shared input ---
//
// A copying operation costs as much as the input that its captures hold, not what it examines. An
// alternative that fails after its copy, and a continuation that evaluates the same operation, both
// pay for the input of the calls that they share, although neither examines that input again: in
// r = "a" r? (x:w &{text($x) + "y" == "q"})?, the levels of r end at one position, and each copies
// the text of w there, which the memo gives to all of them. What the parser examines after the
// shared calls bounds such copies only when both operations stand behind input that they consume
// there, as then the characters at which the two part let only one of them run.

// sharedCopiesOn makes committing refuse a unit that copies, after its shared calls, what they
// matched when a continuation can evaluate the same operation (repeatedCopy), and a word exclude no
// continuation that can evaluate a copying operation of the unit first (wordExcludes). It is on by
// default; the variable is a test hook, whose off setting is the classifier that compared only what
// the two examine.
var sharedCopiesOn = true

// sharedCaptures is what the paths of a unit and of a continuation hold where the calls and
// literals that they share are removed (stripShared).
type sharedCaptures struct {
	// unit and cont are the captures that can hold input of a removed call: those that the paths
	// pass up to the last of them, and those around the start of the paths.
	unit, cont map[core.Node]bool
	// unitCopies and contCopies are the copying operations that the paths pass between two of them.
	unitCopies, contCopies map[core.Node]bool
	removed                bool // whether a call or a literal was removed
}

// pass records what the paths of the unit and of the continuation pass up to a call or literal that
// is removed from both (leads).
func (h *sharedCaptures) pass(unit, cont map[core.Node]bool, copyOps map[core.Node][]*copyOp) {
	record := func(passed, captures, copies map[core.Node]bool) {
		for n := range passed {
			if len(copyOps[n]) > 0 && h.removed {
				copies[n] = true
			}
			captures[n] = true
		}
	}
	record(unit, h.unit, h.unitCopies)
	record(cont, h.cont, h.contCopies)
	h.removed = true
}

// newSharedCaptures returns the sharedCaptures of the comparison of owner with a continuation, or
// nil when the grammar has no copying operation that is a scanning source. A step of a growth, and
// what follows the growth, start after a call of a rule of the cycle, whose result holds the seeds of
// the steps, so the captures around that call can hold input of a removed call. A step reaches them
// too where its path ends (copiesOn); the path of a growing alternative ends with the alternative.
//
// The captures around the unit in its rule are not among them. Such a capture is made after the unit
// ends, so an operation that the unit evaluates can read a capture of that name only in another
// evaluation of the rule, one that the unit calls, and then copiesOn finds it around that call.
func (k *classifier) newSharedCaptures(owner *unit) *sharedCaptures {
	if !sharedCopiesOn || len(k.copyOps) == 0 {
		return nil
	}
	h := &sharedCaptures{unit: map[core.Node]bool{}, cont: map[core.Node]bool{},
		unitCopies: map[core.Node]bool{}, contCopies: map[core.Node]bool{}}
	if owner.kind == unitStep || owner.growing {
		for _, s := range k.sites {
			if k.an.Cyclic[s.callee] && k.an.Cycle[s.callee] == owner.cycle {
				for _, c := range s.caps {
					h.unit[c], h.cont[c] = true, true
				}
			}
		}
	}
	return h
}

// repeatedCopy returns the first copying operation, or nil, that the unit paths u and the
// continuation paths c can both evaluate after a call that they share, each on input of the shared
// calls (h), and that one of the two can evaluate before it consumes input after those calls. An
// operation between two shared calls is one of these.
func (k *classifier) repeatedCopy(u, c []*cont, h *sharedCaptures) *copyOp {
	if h == nil || !h.removed {
		return nil
	}
	inUnit := k.copiesOn(u, h.unit, h.unitCopies)
	if len(inUnit) == 0 {
		return nil
	}
	inCont := k.copiesOn(c, h.cont, h.contCopies)
	var copied *copyOp
	for op, first := range inUnit {
		again, ok := inCont[op]
		if ok && (first || again) && (copied == nil || op.src.before(copied.src)) {
			copied = op
		}
	}
	return copied
}

// copiesOf returns the copying operations that the paths of a unit can evaluate, those of the rules
// that they call included, whatever their captures hold.
func (k *classifier) copiesOf(unit []*cont) map[core.Node]bool {
	if !sharedCopiesOn || len(k.copyOps) == 0 {
		return nil
	}
	found, seen := map[core.Node]bool{}, map[string]bool{}
	for _, p := range unit {
		for ; p != nil; p = p.next {
			for _, it := range p.items {
				k.copiesBelow(it, false, seen, func(n core.Node) { found[n] = true })
			}
			if p.end != endNone && k.actionSource[p.rule] != nil {
				found[k.actionMark(p.rule)] = true
			}
		}
	}
	return found
}

// copiesBelow calls add for the predicates, bindings and actions in n, and in the rules that it can
// call and that are not in seen, that hold a copying operation that is a scanning source. It adds
// those rules to seen. With start set, it leaves out what an evaluation of n reaches only after it
// consumed input.
func (k *classifier) copiesBelow(n core.Node, start bool, seen map[string]bool, add func(core.Node)) {
	if n == nil {
		return
	}
	k.control.Poll()
	if len(k.copyOps[n]) > 0 {
		add(n)
		return
	}
	if name, ok := k.calledRule(n); ok {
		if !seen[name] {
			seen[name] = true
			for _, it := range k.bodyItems(name) {
				k.copiesBelow(it, start, seen, add)
				if start && !k.nullableOf(it) {
					break
				}
			}
		}
		return
	}
	_, seq := n.(*core.Seq)
	for _, c := range core.Children(n) {
		k.copiesBelow(c, start, seen, add)
		if start && seq && !k.nullableOf(c) {
			break
		}
	}
}

// copiesOn returns the copying operations that the paths can evaluate, up to the end of the parse,
// on what one of the captures in held holds. The value of each tells whether a path can evaluate it
// before it consumes input. An operation in a rule that a path calls is left out, as the captures
// there begin with the call, and so is one in an operator part after the end of a path, which reads
// only captures of that part; the actions of all the parts stand at that end. It adds to held the
// captures around the calls after which the paths go on. passed are the predicates, bindings and
// marks of actions (actionMark) with a copying operation that the paths evaluated before their start.
func (k *classifier) copiesOn(paths []*cont, held, passed map[core.Node]bool) map[*copyOp]bool {
	found := maps.Clone(passed)
	type key struct {
		endKey
		early bool
	}
	ended := map[key]bool{}
	add := func(n core.Node, early bool) { found[n] = found[n] || early }
	var visit func(p *cont, early bool)
	visit = func(p *cont, early bool) {
		for ; p != nil; p = p.next {
			for _, it := range p.items {
				if it != nil {
					k.copiesIn(it, early, add)
					early = early && k.nullableOf(it)
				}
			}
			if p.next != nil || p.end == endNone {
				continue
			}
			at := key{endKey{p.end, p.rule}, early}
			if ended[at] {
				return
			}
			ended[at] = true
			if k.actionSource[p.rule] != nil {
				add(k.actionMark(p.rule), early)
			}
			k.endLeads(p.rule, func(c *cont, s *site) {
				if s != nil {
					for _, n := range s.caps {
						held[n] = true
					}
				}
				visit(c, early)
			})
		}
	}
	for _, p := range paths {
		visit(p, true)
	}
	ops := map[*copyOp]bool{}
	for n, early := range found {
		for _, op := range k.copyOps[n] {
			if k.readsHeld(op, held) {
				ops[op] = early
			}
		}
	}
	return ops
}

// copiesIn calls add for the predicates, bindings and actions in n, outside the rules that it
// calls, that hold a copying operation that is a scanning source, and tells whether an evaluation of
// n can reach each before it consumes input, early being whether one can reach n so.
func (k *classifier) copiesIn(n core.Node, early bool, add func(core.Node, bool)) {
	k.control.Poll()
	if len(k.copyOps[n]) > 0 {
		add(n, early)
		return
	}
	if _, ok := k.calledRule(n); ok {
		return
	}
	_, seq := n.(*core.Seq)
	for _, c := range core.Children(n) {
		k.copiesIn(c, early, add)
		if seq {
			early = early && k.nullableOf(c)
		}
	}
}

// readsHeld reports whether op reads a capture in held, or an operand or operator of an Operators
// Rule, which can hold what the captures of its rule do, itself or through a variable. Only what op
// copies counts, not what the rest of its predicate or action reads: the visits of a fold copy the
// list alone, and a lambda parameter stands for what the call of its lambda passes to it.
func (k *classifier) readsHeld(op *copyOp, held map[core.Node]bool) bool {
	reads, seen := false, map[*core.Lambda]bool{}
	rule := op.src.rule
	var read func(t core.ActionExpr)
	read = func(t core.ActionExpr) {
		core.WalkActionExpr(t, func(t core.ActionExpr) {
			switch t := t.(type) {
			case *core.SlotRef:
				walkNodes(k.ruleBody(rule), func(x core.Node) {
					c, ok := x.(*core.Capture)
					reads = reads || ok && c.Name == t.Name && held[c]
				})
			case *core.VarRef:
				in := rule
				k.eachBinding(t.Name, actionCtx{rule: in}, func(b varBind) {
					rule = b.rule
					read(b.n.Action)
				})
				rule = in
			case *core.Local:
				if t.Kind != core.LocalParam {
					reads = true
				} else if !seen[t.Lambda] {
					seen[t.Lambda] = true
					k.lambdaInputs(t.Lambda, read)
				}
			}
		})
	}
	if call, ok := op.expr.(*core.Builtin); ok && isFold(call) {
		read(call.Args[1])
	} else {
		read(op.expr)
	}
	return reads
}

// lambdaInputs calls read for the action expressions whose values the parameters of lam can hold:
// the other arguments of its call and, for the accumulator of a fold, the body of lam.
func (k *classifier) lambdaInputs(lam *core.Lambda, read func(core.ActionExpr)) {
	call := k.lambdaCalls[lam]
	for _, a := range call.Args {
		if a != core.ActionExpr(lam) {
			read(a)
		}
	}
	if isFold(call) {
		read(lam.Body)
	}
}

// isFold reports whether call is a call of foldl or foldr.
func isFold(call *core.Builtin) bool { return call.Func == "foldl" || call.Func == "foldr" }

// before orders sources by their position.
func (s *source) before(t *source) bool {
	return s.pos.Line < t.pos.Line || s.pos.Line == t.pos.Line && s.pos.Col < t.pos.Col
}
