package complexity

import (
	"fmt"
	"math"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/ir/core"
)

// The charge of an action (record 079, The Charge of an Action) bounds the compute units of one
// evaluation of an action expression, the action of a rule or of a line of an Operators Rule, a
// predicate or a binding, by
//
//	k + a * u + sum over the repetitions s of the rule of i_s * it_s
//
// where u is the read input of the evaluation in bytes and it_s the iterations of s. The
// classifier derives it from the structure of the expression: each value that the expression
// reads or builds has a size form for its size (the bytes of a string, the elements of a list or a
// tuple), the bytes of its text and its deep size, which bounds every part that a member or an
// element reaches.

// relLevel is the level of the terms of the element of a list that count for each element: over
// a list whose elements are distinct matches they add up to the terms of the list.
const relLevel = -1

// termKey names a variable of a size form: the bytes of the read input (rep nil) or the iterations
// of the repetition rep, at a level: 0 for the evaluation of the rule, d for the element that the
// d-th enclosing lambda visits, and relLevel for each element of a list.
type termKey struct {
	level int
	rep   *core.Repeat
}

// sizeForm is k plus the sum of the terms, or no bound when inf is set.
type sizeForm struct {
	k     uint64
	terms map[termKey]uint64
	inf   bool
}

func constForm(k uint64) sizeForm { return sizeForm{k: k} }

func termForm(level int, rep *core.Repeat, c uint64) sizeForm {
	return sizeForm{terms: map[termKey]uint64{{level, rep}: c}}
}

func infForm() sizeForm { return sizeForm{inf: true} }

func (f sizeForm) zero() bool { return !f.inf && f.k == 0 && len(f.terms) == 0 }

func (f sizeForm) isConst() bool { return !f.inf && len(f.terms) == 0 }

func (f sizeForm) plus(g sizeForm) sizeForm {
	if f.inf || g.inf {
		return infForm()
	}
	out := sizeForm{k: sat(f.k, g.k), terms: map[termKey]uint64{}}
	for t, c := range f.terms {
		out.terms[t] = sat(out.terms[t], c)
	}
	for t, c := range g.terms {
		out.terms[t] = sat(out.terms[t], c)
	}
	return out
}

// join bounds both forms: the larger coefficient of each term.
func (f sizeForm) join(g sizeForm) sizeForm {
	if f.inf || g.inf {
		return infForm()
	}
	out := sizeForm{k: max(f.k, g.k), terms: map[termKey]uint64{}}
	for t, c := range f.terms {
		out.terms[t] = max(out.terms[t], c)
	}
	for t, c := range g.terms {
		out.terms[t] = max(out.terms[t], c)
	}
	return out
}

func (f sizeForm) scale(c uint64) sizeForm {
	if c == 0 {
		return sizeForm{}
	}
	if f.inf {
		return f
	}
	out := sizeForm{k: satMul(f.k, c), terms: map[termKey]uint64{}}
	for t, x := range f.terms {
		out.terms[t] = satMul(x, c)
	}
	return out
}

// smaller returns one of the forms, each a bound of what it measures: a constant, which no input
// passes, before a form that grows with the input, and otherwise the one with the smaller sum of
// coefficients that has a bound.
func (f sizeForm) smaller(g sizeForm) sizeForm {
	switch {
	case f.inf:
		return g
	case g.inf:
		return f
	case f.isConst() != g.isConst():
		if g.isConst() {
			return g
		}
		return f
	case g.weight() < f.weight():
		return g
	}
	return f
}

func (f sizeForm) weight() uint64 {
	w := f.k
	for _, c := range f.terms {
		w = sat(w, c)
	}
	return w
}

// relabel moves the terms of level from to level to.
func (f sizeForm) relabel(from, to int) sizeForm {
	if f.inf {
		return f
	}
	out := sizeForm{k: f.k, terms: map[termKey]uint64{}}
	for t, c := range f.terms {
		if t.level == from {
			t.level = to
		}
		out.terms[t] = sat(out.terms[t], c)
	}
	return out
}

// hasLevel reports whether a term of f is of level.
func (f sizeForm) hasLevel(level int) bool {
	for t := range f.terms {
		if t.level == level {
			return true
		}
	}
	return false
}

// mapTerms rewrites each term by fn, which returns the form that stands for one of it.
func (f sizeForm) mapTerms(fn func(termKey) sizeForm) sizeForm {
	if f.inf {
		return f
	}
	out := constForm(f.k)
	for t, c := range f.terms {
		out = out.plus(fn(t).scale(c))
	}
	return out
}

func satMul(a, b uint64) uint64 {
	if a != 0 && b > math.MaxUint64/a {
		return math.MaxUint64
	}
	return a * b
}

// aval is what the classifier knows of a value: the size forms of its size, its text and its deep
// size; for a list, its element, whose terms of relLevel count for each element, and whether the
// elements are distinct matches, over which those terms add up to the terms of the list (an element
// of a list that is not disjoint has no terms of relLevel); and the values of its captures or
// fields that a member reads.
type aval struct {
	size, text, deep sizeForm
	elem             *aval
	disjoint         bool
	fields           map[string]*aval
}

func zeroVal() *aval { return &aval{} }

func infVal() *aval { return &aval{size: infForm(), text: infForm(), deep: infForm()} }

// uniformVal returns a value each of whose quantities is f.
func uniformVal(f sizeForm) *aval { return &aval{size: f, text: f, deep: f} }

// forms applies fn to every form of v: its own, those of its fields and, when elems is set, those
// of its element, recursively.
func (v *aval) forms(fn func(sizeForm) sizeForm, elems bool) *aval {
	if v == nil {
		return nil
	}
	out := &aval{size: fn(v.size), text: fn(v.text), deep: fn(v.deep), disjoint: v.disjoint, elem: v.elem}
	if len(v.fields) > 0 {
		out.fields = map[string]*aval{}
		for n, f := range v.fields {
			out.fields[n] = f.forms(fn, elems)
		}
	}
	if elems {
		out.elem = v.elem.forms(fn, elems)
	}
	return out
}

// relabelVal moves the terms of v of level from to level to. The terms of the elements of the lists
// of v keep their levels, except that a term of level from in such an element has no bound when to
// is relLevel: it would count for each element of the inner list.
func (v *aval) relabelVal(from, to int) *aval {
	out := v.forms(func(f sizeForm) sizeForm { return f.relabel(from, to) }, false)
	if out != nil && to == relLevel {
		out.elem = out.elem.forms(func(f sizeForm) sizeForm {
			if f.hasLevel(from) {
				return infForm()
			}
			return f
		}, true)
	}
	return out
}

func joinVal(a, b *aval) *aval {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := &aval{size: a.size.join(b.size), text: a.text.join(b.text), deep: a.deep.join(b.deep), disjoint: a.disjoint && b.disjoint}
	switch {
	case a.elem == nil:
		out.elem = b.elem
	case b.elem == nil:
		out.elem = a.elem
	default:
		out.elem = joinVal(a.elem, b.elem)
	}
	if len(a.fields)+len(b.fields) > 0 {
		out.fields = map[string]*aval{}
		for n, f := range a.fields {
			out.fields[n] = f
		}
		for n, f := range b.fields {
			out.fields[n] = joinVal(out.fields[n], f)
		}
	}
	return out
}

// undisjoint returns the list v at level, its element bounded as a whole: each element is at most
// the list, so the terms of relLevel of the element count once at level.
func undisjoint(v *aval, level int) *aval {
	if v == nil || v.elem == nil || !v.disjoint {
		return v
	}
	out := *v
	out.elem = v.elem.relabelVal(relLevel, level)
	out.disjoint = false
	return &out
}

// sumEach returns the sum of the per-element form c, at the level inner of the lambda that visits
// the elements, over a list of size at the level inner-1: the terms of level inner add up to the
// terms of the list, and the constant counts once for each element. A term of the read input of
// an element is that of a scanning source inside the iterations of the list, which is activated
// for each of them, 6 + (6 + m) times at a position for the m evaluations of the place: twice the
// 6 + m of the term bounds it (bytesOf). Over a list of a constant size every term counts that
// many times; over another list a term that is not of the element has no bound.
func sumEach(c, size sizeForm, inner int) sizeForm {
	if c.zero() {
		return c
	}
	if c.inf || size.inf {
		return infForm()
	}
	if size.isConst() {
		return c.relabel(inner, inner-1).scale(size.k)
	}
	out := size.scale(c.k)
	for t, x := range c.terms {
		if t.level != inner {
			return infForm()
		}
		if t.rep == nil {
			x = satMul(x, 2)
		}
		out = out.plus(termForm(inner-1, t.rep, x))
	}
	return out
}

// actionEnv is where an action expression is evaluated: the rule, the parameters of the
// lambdas around it and their depth, the value of $op of an operator line, and the mode of the
// values of calls on the recursion of the rule (ruleValOf).
type actionEnv struct {
	rule   string
	params map[string]*aval
	depth  int
	op     *aval
	mode   valMode
}

// valMode says how the value of a call on the recursion of the rule counts: in valOwn it has no
// bound, which ruleValOf uses to find the value of a rule built from its own span; in valDown it is
// the value of the callee one level down.
type valMode uint8

const (
	valDown valMode = iota
	valOwn
)

// actionCharges is what the actions of the rules charge.
type actionCharges struct {
	// expr is the charge of each action expression: the action of a rule or of a line of an
	// Operators Rule, a predicate or a binding.
	expr    map[core.ActionExpr]exprCharge
	it      map[*core.Repeat]uint64 // the charge of each iteration of a repetition
	reason  string                  // why a charge has no bound, or empty
	stream  bool                    // a rule that the start rule reaches has a #stream: text counts its size
	vals    [2]map[string]*aval     // the value of each rule, by valMode (ruleValOf)
	busy    [2]map[string]bool      // the rules whose values are being found, by valMode
	caps    [2]map[[2]string]*aval  // the value of each capture by rule and name, by valMode (capVal)
	minLen  map[string]uint64       // the fewest bytes that a match of each rule consumes (minRuleLen)
	minBusy map[string]bool         // the rules whose fewest bytes are being found
	// bytes is the form of the most bytes of a match of each rule that is not recursive
	// (ruleBytes), bytesBusy the rules whose form is being found, and width the bytes of the widest
	// character that a terminal of the grammar can consume (classWidth).
	bytes     map[string]sizeForm
	bytesBusy map[string]bool
	width     uint64
}

// exprCharge is the charge of one action expression apart from its terms for the iterations of
// repetitions: the constant k, and a for each byte of its read input.
type exprCharge struct{ k, a uint64 }

// actionChargesOn says whether the budget charges each action by what it builds, as the record
// derives it. The variable is a test hook: off is the mutant that charges 1 for each action of a
// rule and 0 for the rest, as the record first counted (TestBudgetActionWitness).
var actionChargesOn = true

// deriveCharges derives the charges of the actions of the rules that the start rule reaches.
func (k *classifier) deriveCharges() *actionCharges {
	ch := &actionCharges{expr: map[core.ActionExpr]exprCharge{}, it: map[*core.Repeat]uint64{},
		minLen: map[string]uint64{}, minBusy: map[string]bool{},
		bytes: map[string]sizeForm{}, bytesBusy: map[string]bool{}, width: k.classWidth()}
	if !actionChargesOn {
		for _, r := range k.rules {
			if t := k.ruleAction(r.Name); t != nil {
				ch.expr[t] = exprCharge{k: 1}
			}
		}
		return ch
	}
	for i := range ch.vals {
		ch.vals[i] = map[string]*aval{}
		ch.busy[i] = map[string]bool{}
		ch.caps[i] = map[[2]string]*aval{}
	}
	for _, r := range k.rules {
		if k.reach[r.Name] {
			core.Walk(r.Body, func(n core.Node) {
				if _, ok := n.(*core.Stream); ok {
					ch.stream = true
				}
			})
		}
	}
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		place := func(t core.ActionExpr, env *actionEnv) {
			_, c := k.evalAction(ch, t, env)
			if c.inf {
				if ch.reason == "" {
					ch.reason = fmt.Sprintf("the charge of %s in rule %s reads a value with no size", k.showAction(t), r.Name)
				}
				return
			}
			e := ch.expr[t]
			e.k = sat(e.k, c.k)
			for t, x := range c.terms {
				switch {
				case t.level != 0:
					// sumEach returns the terms of a lambda to the level of the list.
					panic("complexity: a charge with a term of a lambda")
				case t.rep == nil:
					e.a = sat(e.a, x)
				default:
					ch.it[t.rep] = sat(ch.it[t.rep], x)
				}
			}
			ch.expr[t] = e
		}
		if t := k.ruleAction(r.Name); t != nil {
			place(t, &actionEnv{rule: r.Name})
		}
		if pr, ok := r.Body.(*core.OperatorsRule); ok {
			for _, l := range valueLines(pr) {
				if l.Action != nil {
					op := k.exprVal(ch, l.Body, r.Name, valDown)
					place(l.Action, &actionEnv{rule: r.Name, op: op})
				}
			}
		}
		walkNodes(r.Body, func(n core.Node) {
			var t core.ActionExpr
			switch n := n.(type) {
			case *core.Pred:
				t = n.Action
			case *core.BindNode:
				t = n.Action
			default:
				return
			}
			place(t, &actionEnv{rule: r.Name})
		})
	}
	return ch
}

// sameRec reports whether callee is on a recursion with rule.
func (k *classifier) sameRec(rule, callee string) bool {
	return k.recursive[rule] && k.recursive[callee] && k.scc[rule] == k.scc[callee]
}

// holdsRec reports whether n holds a call on a recursion with rule.
func (k *classifier) holdsRec(n core.Node, rule string) bool {
	found := false
	walkNodes(n, func(y core.Node) {
		if c, ok := k.calledRule(y); ok && k.sameRec(rule, c) {
			found = true
		}
	})
	return found
}

// matchBytes is the form of the bytes of the match of n in the evaluation of rule, unless the match
// holds a call on the recursion of the rule, which reaches deeper levels.
//
// The bytes that the grammar bounds are a constant: an evaluation reads them again wherever it is
// evaluated, so they count for each evaluation of the place, as the local cost of Lemma 6. Only
// the bytes of a scanning source are read input: the term counts the activations of the source,
// with the most bytes of one activation as its coefficient.
func (k *classifier) matchBytes(ch *actionCharges, n core.Node, rule string) sizeForm {
	if k.holdsRec(n, rule) {
		return infForm()
	}
	return k.bytesOf(ch, n)
}

// classBytes is the bytes of the widest UTF-8 encoding of a character of c.
func classBytes(c *core.Class) uint64 {
	if c == nil || c.Negated {
		return utf8.UTFMax
	}
	w := 1
	for _, r := range c.Ranges {
		w = max(w, utf8.RuneLen(r.Hi))
	}
	return uint64(w)
}

// bytesOf is the form of the most bytes that a match of n consumes: a constant for what the
// grammar bounds, and a term of the read input for each scanning source.
func (k *classifier) bytesOf(ch *actionCharges, n core.Node) sizeForm {
	if n == nil {
		return sizeForm{}
	}
	if callee, ok := k.calledRule(n); ok {
		return k.ruleBytes(ch, callee)
	}
	switch n := n.(type) {
	case *core.Lit:
		if n.Fold {
			// A letter of either case: at most the widest encoding for each character.
			return constForm(satMul(uint64(utf8.RuneCountInString(n.Text)), utf8.UTFMax))
		}
		return constForm(uint64(len(n.Text)))
	case *core.ClassNode:
		return constForm(classBytes(n.Class))
	case *core.Any:
		return constForm(utf8.UTFMax)
	case *core.ClassRun:
		var b uint64
		for _, c := range n.Classes {
			b = sat(b, classBytes(c))
		}
		return constForm(b)
	case *core.Scan:
		if n.Max < 0 {
			return termForm(0, nil, classBytes(n.Class))
		}
		return constForm(satMul(uint64(n.Max), classBytes(n.Class)))
	case *core.Look, *core.Pred, *core.BindNode:
		return sizeForm{}
	case *core.Choice:
		var f sizeForm
		for _, a := range n.Alts {
			f = f.join(k.bytesOf(ch, a.Body))
		}
		return f
	case *core.Repeat:
		b := k.bytesOf(ch, n.Body)
		switch {
		case b.inf:
			return b
		case n.Max >= 0:
			return b.scale(uint64(n.Max))
		}
		// A scanning source: each activation consumes the constant of the body at the most. A
		// source inside it is activated for each of these activations, 6 + (6 + m) times at a
		// position for the m evaluations of the place, which twice the 6 + m of the term bounds.
		out := termForm(0, nil, b.k)
		for t, c := range b.terms {
			out = out.plus(termForm(t.level, t.rep, satMul(c, 2)))
		}
		return out
	case *core.OperatorsRule:
		return termForm(0, nil, ch.width)
	}
	// A sequence, or a node around its parts: the sum of the parts.
	var f sizeForm
	for _, c := range core.Children(n) {
		f = f.plus(k.bytesOf(ch, c))
	}
	return f
}

// ruleBytes is bytesOf of the body of the rule name. The match of a recursive rule has no constant
// and no source of its own that bounds it: its bytes are read input, at most the widest character
// for each position.
func (k *classifier) ruleBytes(ch *actionCharges, name string) sizeForm {
	if f, ok := ch.bytes[name]; ok {
		return f
	}
	if k.recursive[name] || ch.bytesBusy[name] {
		return termForm(0, nil, ch.width)
	}
	ch.bytesBusy[name] = true
	f := k.bytesOf(ch, k.ruleBody(name))
	delete(ch.bytesBusy, name)
	ch.bytes[name] = f
	return f
}

// ruleValOf returns the value of the rule name as a form of its read input and the iterations of
// its repetitions. In valOwn the value of a call on the recursion of the rule has no bound.
func (k *classifier) ruleValOf(ch *actionCharges, name string, mode valMode) *aval {
	if v, ok := ch.vals[mode][name]; ok {
		return v
	}
	if ch.busy[mode][name] {
		return infVal()
	}
	ch.busy[mode][name] = true
	var v *aval
	switch {
	case k.ruleAction(name) != nil:
		v, _ = k.evalAction(ch, k.ruleAction(name), &actionEnv{rule: name, mode: mode})
	case isOperators(k.ruleBody(name)):
		v = infVal()
	default:
		v = k.exprVal(ch, k.ruleBody(name), name, mode)
	}
	delete(ch.busy[mode], name)
	ch.vals[mode][name] = v
	return v
}

// callVal returns the value of a call of callee in the evaluation of rule.
func (k *classifier) callVal(ch *actionCharges, rule, callee string, mode valMode) *aval {
	if !k.sameRec(rule, callee) {
		// The match lies in the own span of the rule: the read input of the callee is in it, and
		// an iteration of the callee at most one element more than its bytes, which are at most
		// those of the widest character for each position.
		return k.ruleValOf(ch, callee, valDown).forms(func(f sizeForm) sizeForm {
			return f.mapTerms(func(t termKey) sizeForm {
				if t.rep == nil {
					return termForm(t.level, nil, 1)
				}
				return termForm(t.level, nil, ch.width).plus(constForm(1))
			})
		}, true)
	}
	if mode == valOwn {
		return infVal()
	}
	// One level down: the bytes of its own span count in the read input, and the iterations of a
	// repetition of it too when each iteration consumes a byte outside the calls on the recursion.
	return k.ruleValOf(ch, callee, valOwn).forms(func(f sizeForm) sizeForm {
		return f.mapTerms(func(t termKey) sizeForm {
			switch {
			case t.rep == nil:
				return termForm(t.level, nil, 1)
			case k.minOwn(ch, t.rep.Body, callee) >= 1:
				return termForm(t.level, nil, ch.width)
			}
			return infForm()
		})
	}, true)
}

// exprVal returns the value of the expression n of the body of rule.
func (k *classifier) exprVal(ch *actionCharges, n core.Node, rule string, mode valMode) *aval {
	k.control.Poll()
	if callee, ok := k.calledRule(n); ok {
		return k.callVal(ch, rule, callee, mode)
	}
	switch n := n.(type) {
	case *core.Capture:
		return k.exprVal(ch, n.Body, rule, mode)
	case *core.Repeat:
		if n.Max == 1 {
			return joinVal(zeroVal(), k.exprVal(ch, n.Body, rule, mode))
		}
		return k.listVal(ch, n, rule, mode)
	case *core.Stream:
		return k.exprVal(ch, n.Repeat, rule, mode)
	case *core.Opt:
		return joinVal(zeroVal(), k.exprVal(ch, n.Body, rule, mode))
	case *core.Choice:
		var v *aval
		for _, a := range n.Alts {
			v = joinVal(v, k.exprVal(ch, a.Body, rule, mode))
		}
		if v == nil {
			return zeroVal()
		}
		return v
	case *core.Look, *core.Pred, *core.BindNode, *core.Drop:
		return zeroVal()
	case *core.Lit, *core.ClassNode, *core.Any, *core.Scan, *core.ClassRun, *core.Text:
		return uniformVal(k.matchBytes(ch, n, rule))
	case *core.Seq:
		m := k.matchBytes(ch, n, rule)
		v := &aval{size: m.plus(constForm(uint64(len(n.Items)))), text: m}
		v.deep = v.size
		for _, x := range n.Items {
			v.deep = v.deep.plus(k.exprVal(ch, x, rule, mode).deep)
		}
		return v
	}
	// A node of a match and the values in it.
	m := k.matchBytes(ch, n, rule)
	v := uniformVal(m)
	for _, c := range core.Children(n) {
		cv := k.exprVal(ch, c, rule, mode)
		v.size = v.size.join(cv.size)
		v.text = v.text.join(cv.text)
		v.deep = v.deep.plus(cv.deep)
		if cv.elem != nil {
			v.elem, v.disjoint = joinVal(v.elem, cv.elem), cv.disjoint
		}
		if len(cv.fields) > 0 && v.fields == nil {
			v.fields = cv.fields
		}
	}
	return v
}

// listVal returns the list of the repetition n of rule: one element for each iteration, which is
// at most one more than its bytes, or it_n when it holds a call on the recursion of the rule.
func (k *classifier) listVal(ch *actionCharges, n *core.Repeat, rule string, mode valMode) *aval {
	elems := termForm(0, nil, 1).plus(constForm(1))
	if n.Max >= 0 {
		// The grammar bounds the iterations.
		elems = constForm(uint64(n.Max))
	}
	if k.holdsRec(n.Body, rule) {
		elems = termForm(0, n, 1)
	}
	el := k.exprVal(ch, n.Body, rule, mode)
	el = &aval{size: el.size, text: el.text, deep: el.deep, elem: el.elem, disjoint: el.disjoint}
	el.fields = map[string]*aval{}
	var collect func(core.Node)
	collect = func(y core.Node) {
		switch y := y.(type) {
		case *core.Repeat:
			if y.Max != 1 && y != n {
				return
			}
		case *core.Capture:
			el.fields[y.Name] = joinVal(el.fields[y.Name], k.exprVal(ch, y.Body, rule, mode))
		}
		for _, c := range core.Children(y) {
			collect(c)
		}
	}
	collect(n.Body)
	for name, f := range el.fields {
		el.deep = el.deep.plus(f.deep)
		if name == n.Project {
			// A projected repetition holds the values of the capture.
			el.size, el.text, el.deep = el.size.join(f.size), el.text.join(f.text), el.deep.join(f.deep)
			el.elem = joinVal(el.elem, f.elem)
		}
	}
	el = el.relabelVal(0, relLevel)
	deep := elems.plus(sumEach(el.deep.relabel(relLevel, 1), elems, 1))
	return &aval{size: elems, text: k.matchBytes(ch, n, rule), deep: deep, elem: el, disjoint: true}
}

// minOwn returns the fewest bytes that a match of n consumes outside the calls on the recursion of
// rule.
func (k *classifier) minOwn(ch *actionCharges, n core.Node, rule string) uint64 {
	if callee, ok := k.calledRule(n); ok {
		if k.sameRec(rule, callee) {
			return 0
		}
		return k.minRuleLen(ch, callee)
	}
	switch n := n.(type) {
	case *core.Lit:
		return uint64(len(n.Text))
	case *core.ClassNode, *core.Any:
		return 1
	case *core.ClassRun:
		return uint64(len(n.Classes))
	case *core.Scan:
		return uint64(n.Min)
	case *core.Seq:
		var s uint64
		for _, x := range n.Items {
			s = sat(s, k.minOwn(ch, x, rule))
		}
		return s
	case *core.Choice:
		var m uint64 = math.MaxUint64
		for _, a := range n.Alts {
			m = min(m, k.minOwn(ch, a.Body, rule))
		}
		if m == math.MaxUint64 {
			return 0
		}
		return m
	case *core.Repeat:
		return satMul(uint64(n.Min), k.minOwn(ch, n.Body, rule))
	case *core.Stream:
		return k.minOwn(ch, n.Repeat, rule)
	case *core.Capture:
		return k.minOwn(ch, n.Body, rule)
	case *core.Label:
		return k.minOwn(ch, n.Body, rule)
	case *core.Text:
		return k.minOwn(ch, n.Body, rule)
	case *core.Drop:
		return k.minOwn(ch, n.Body, rule)
	case *core.Terminal:
		return k.minOwn(ch, n.Body, rule)
	}
	// A lookahead, a predicate, a binding, a missing token, a recovery and the rest consume nothing
	// at least.
	return 0
}

// minRuleLen returns the fewest bytes that a match of the rule name consumes; a rule reached again
// counts as nothing.
func (k *classifier) minRuleLen(ch *actionCharges, name string) uint64 {
	if v, ok := ch.minLen[name]; ok {
		return v
	}
	if ch.minBusy[name] || isOperators(k.ruleBody(name)) {
		return 0
	}
	ch.minBusy[name] = true
	v := k.minOwn(ch, k.ruleBody(name), "")
	delete(ch.minBusy, name)
	ch.minLen[name] = v
	return v
}

// capVal returns the value of the capture name of rule.
func (k *classifier) capVal(ch *actionCharges, rule, name string, mode valMode) *aval {
	key := [2]string{rule, name}
	if v, ok := ch.caps[mode][key]; ok {
		return v
	}
	var v *aval
	for _, b := range k.captures[rule][name] {
		v = joinVal(v, k.exprVal(ch, b, rule, mode))
	}
	if v == nil {
		v = infVal()
	}
	ch.caps[mode][key] = v
	return v
}

// evalAction returns the value of the action expression t and its charge.
func (k *classifier) evalAction(ch *actionCharges, t core.ActionExpr, env *actionEnv) (*aval, sizeForm) {
	k.control.Poll()
	switch t := t.(type) {
	case *core.Const:
		if s, ok := t.Value.(string); ok {
			return uniformVal(constForm(uint64(len(s)))), sizeForm{}
		}
		return zeroVal(), sizeForm{}
	case *core.SlotRef:
		return k.capVal(ch, env.rule, t.Name, env.mode), sizeForm{}
	case *core.Local:
		switch t.Kind {
		case core.LocalParam:
			if v, ok := env.params[t.Name]; ok {
				return v, sizeForm{}
			}
		case core.LocalOp:
			if env.op != nil {
				return env.op, sizeForm{}
			}
		}
		// $lhs, $rhs and $value hold the values of the operands, whose sizes the rule builds again
		// at each level.
		return infVal(), sizeForm{}
	case *core.VarRef:
		if k.varType[t.Name] == "int" || k.varType[t.Name] == "bool" {
			return zeroVal(), sizeForm{}
		}
		return infVal(), sizeForm{}
	case *core.Member:
		x, c := k.evalAction(ch, t.X, env)
		if f, ok := x.fields[t.Field]; ok && t.Field != "" {
			return f, c
		}
		return &aval{size: x.deep, text: x.deep, deep: x.deep, elem: undisjoint(x, env.depth).elemOr(x.deep)}, c
	case *core.Cast:
		return k.evalAction(ch, t.X, env)
	case *core.Convert:
		return k.evalAction(ch, t.X, env)
	case *core.Unary:
		_, c := k.evalAction(ch, t.X, env)
		return zeroVal(), c
	case *core.New:
		v := &aval{fields: map[string]*aval{}}
		var c sizeForm
		for _, f := range t.Fields {
			fv, fc := k.evalAction(ch, f.Value, env)
			c = c.plus(fc)
			v.fields[f.Name] = fv
			v.deep = v.deep.plus(fv.deep)
		}
		return v, c
	case *core.Tuple:
		n := uint64(len(t.Elems))
		v := &aval{size: constForm(n), deep: constForm(n), text: k.ruleRange(ch, env), fields: map[string]*aval{}}
		c := constForm(n)
		for i, x := range t.Elems {
			xv, xc := k.evalAction(ch, x, env)
			c = c.plus(xc)
			v.fields[fmt.Sprint(i)] = xv
			v.deep = v.deep.plus(xv.deep)
		}
		return v, c
	case *core.Binary:
		l, lc := k.evalAction(ch, t.L, env)
		r, rc := k.evalAction(ch, t.R, env)
		c := lc.plus(rc)
		tc := actionCtx{rule: env.rule}
		ints := k.isInt(t.L, tc) || k.isInt(t.R, tc)
		switch {
		case t.Op == "+" && !ints:
			s := l.size.plus(r.size)
			return uniformVal(s), c.plus(s)
		case compareOps[t.Op] && !ints:
			return zeroVal(), c.plus(l.size.smaller(r.size))
		}
		return zeroVal(), c
	case *core.Builtin:
		return k.evalBuiltin(ch, t, env)
	}
	return infVal(), infForm()
}

// elemOr returns the element of v, or a value each of whose quantities is f.
func (v *aval) elemOr(f sizeForm) *aval {
	if v != nil && v.elem != nil {
		return v.elem
	}
	return uniformVal(f)
}

// ruleRange is the text of the range of a value that the action builds: the match of the rule.
func (k *classifier) ruleRange(ch *actionCharges, env *actionEnv) sizeForm {
	if k.recursive[env.rule] {
		return infForm()
	}
	return k.ruleBytes(ch, env.rule)
}

func (k *classifier) evalBuiltin(ch *actionCharges, t *core.Builtin, env *actionEnv) (*aval, sizeForm) {
	var args []*aval
	var c sizeForm
	for _, a := range t.Args {
		if _, ok := a.(*core.Lambda); ok {
			args = append(args, nil)
			continue
		}
		v, ac := k.evalAction(ch, a, env)
		args = append(args, v)
		c = c.plus(ac)
	}
	lambda := func(i int, bind func(*core.Lambda, map[string]*aval)) (*aval, sizeForm, bool) {
		lam, ok := lambdaArg(t, i)
		if !ok {
			return nil, sizeForm{}, false
		}
		params := map[string]*aval{}
		for n, p := range env.params {
			params[n] = p
		}
		bind(lam, params)
		inner := &actionEnv{rule: env.rule, params: params, depth: env.depth + 1, op: env.op, mode: env.mode}
		v, lc := k.evalAction(ch, lam.Body, inner)
		return v, lc, true
	}
	elemAt := func(xs *aval, level int) *aval {
		if xs == nil || xs.elem == nil {
			return infVal()
		}
		return xs.elem.relabelVal(relLevel, level)
	}
	switch t.Func {
	case "len":
		if len(args) == 1 && args[0] != nil && k.mayBeString(t.Args[0]) {
			c = c.plus(args[0].size)
		}
		return zeroVal(), c
	case "text":
		if len(args) != 1 || args[0] == nil {
			return infVal(), infForm()
		}
		if ch.stream {
			c = c.plus(args[0].text)
		}
		return uniformVal(args[0].text), c
	case "list":
		n := uint64(len(args))
		v := &aval{size: constForm(n), text: k.ruleRange(ch, env)}
		v.deep = constForm(n)
		for _, a := range args {
			v.deep = v.deep.plus(a.deep)
			v.elem = joinVal(v.elem, a)
		}
		return v, c.plus(constForm(n))
	case "concat":
		v := &aval{text: k.ruleRange(ch, env), disjoint: len(args) == 1}
		for _, a := range args {
			if len(args) > 1 {
				a = undisjoint(a, env.depth)
			}
			v.size = v.size.plus(a.size)
			v.deep = v.deep.plus(a.deep)
			if a.elem == nil {
				v.elem = joinVal(v.elem, uniformVal(a.deep))
			} else {
				v.elem = joinVal(v.elem, a.elem)
			}
		}
		return v, c.plus(v.size)
	case "map", "filter":
		if len(args) != 2 || args[0] == nil {
			return infVal(), infForm()
		}
		xs := args[0]
		inner := env.depth + 1
		res, lc, ok := lambda(1, func(lam *core.Lambda, ps map[string]*aval) {
			if len(lam.Params) > 0 {
				ps[lam.Params[0]] = elemAt(xs, inner)
			}
		})
		if !ok {
			return infVal(), infForm()
		}
		c = c.plus(xs.size.scale(2)).plus(sumEach(lc, xs.size, inner))
		if t.Func == "filter" {
			return xs, c
		}
		v := &aval{size: xs.size, text: k.ruleRange(ch, env), disjoint: xs.disjoint}
		el := res
		if !xs.disjoint || hasOuter(res, inner) {
			el, v.disjoint = res.relabelVal(inner, env.depth), false
		} else {
			el = res.relabelVal(inner, relLevel)
		}
		v.elem = el
		v.deep = xs.size.plus(sumEach(res.deep, xs.size, inner))
		return v, c
	case "foldl", "foldr":
		if len(args) != 3 || args[1] == nil || args[0] == nil {
			return infVal(), infForm()
		}
		xs := args[1]
		inner := env.depth + 1
		res, lc, ok := lambda(2, func(lam *core.Lambda, ps map[string]*aval) {
			if len(lam.Params) > 0 {
				// The accumulator holds what the earlier calls built.
				ps[lam.Params[0]] = infVal()
			}
			if len(lam.Params) > 1 {
				ps[lam.Params[1]] = elemAt(xs, inner)
			}
		})
		if !ok {
			return infVal(), infForm()
		}
		c = c.plus(xs.size).plus(sumEach(lc, xs.size, inner))
		// The result is the initial value or the value of one call.
		return joinVal(args[0], res.relabelVal(inner, env.depth)), c
	}
	return infVal(), infForm()
}

// hasOuter reports whether a form of v has a term of a level other than inner, which an element
// does not hold alone.
func hasOuter(v *aval, inner int) bool {
	found := false
	v.forms(func(f sizeForm) sizeForm {
		if f.inf {
			return f
		}
		for t := range f.terms {
			if t.level != inner && t.level != relLevel {
				found = true
			}
		}
		return f
	}, false)
	return found
}

// classWidth returns the bytes of the widest UTF-8 encoding of a character that a terminal of a
// rule that the start rule reaches can consume: 1 for a grammar of ASCII terminals.
func (k *classifier) classWidth() uint64 {
	w := 1
	class := func(c *core.Class) {
		if c == nil || c.Negated {
			w = 4
			return
		}
		for _, r := range c.Ranges {
			w = max(w, utf8.RuneLen(r.Hi))
		}
	}
	for _, r := range k.rules {
		if !k.reach[r.Name] {
			continue
		}
		walkNodes(r.Body, func(n core.Node) {
			switch n := n.(type) {
			case *core.Lit:
				if n.Fold {
					w = 4
				}
				for _, c := range n.Text {
					w = max(w, utf8.RuneLen(c))
				}
			case *core.ClassNode:
				class(n.Class)
			case *core.Scan:
				class(n.Class)
			case *core.ClassRun:
				for _, c := range n.Classes {
					class(c)
				}
			case *core.Any:
				w = 4
			}
		})
	}
	return uint64(max(w, 1))
}

// sat adds two counts, saturating at the largest count.
func sat(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}
