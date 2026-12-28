package complexity

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
	syntaxfmt "syntaxir.dev/sxir/internal/syntax/fmt"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// actionCtx is the context of a value expression in the walk.
type actionCtx struct {
	rule   string
	c      wctx
	pred   core.Node // the node of the predicate or binding that holds the action expression, or nil for an action
	action bool
	// value reports an action expression whose value the value of the rule holds: an action of the rule, and
	// the parts of such an action expression that its value holds.
	value  bool
	params map[string]param // the parameters of the enclosing lambdas
	lambda bool             // inside a lambda
	// repeat reports a lambda that runs once for each element of a list whose number of elements
	// is not bounded by a constant, or such a lambda around it.
	repeat bool
	// runs is the degree in the size of the input of the number of evaluations of the action expression
	// through such lambdas around it, the sum of the degrees of the numbers of elements of their
	// lists, and inner that of the innermost of them; elems are the parameters of the innermost
	// lambda around it that are elements of a list that is not bounded, when they are own values,
	// whose sizes add up to at most the input.
	runs, inner int
	elems       []string
}

type param struct {
	acc bool // the accumulator of foldl or foldr
	// runs is the number of lambdas around a fold, each over a list that is not bounded, whose
	// evaluations can each run the fold over a list as large as the input (see foldRuns).
	runs int
	int  bool    // known to hold an int
	elem content // what an element of the list can hold
	// shape bounds the value of the parameter (see complexity_sizes.go), and sum is the degree in
	// the size of the input of the sum of the sizes of its values over all the evaluations of the
	// lambda, for an element of a list that is not bounded.
	shape growthShape
	sum   int
	// elems are the nodes whose values are the elements of the list, when they are known.
	elems []core.Node
	// look is set when the list can be a capture made in a positive lookahead, so that its
	// elements hold input that the match does not consume.
	look bool
	// outside is set for a parameter of a lambda around the innermost lambda over a list that is
	// not bounded: a value of it is a value from outside that lambda, which runs once for each
	// element, as a capture of the rule is.
	outside bool
	// large is set when a value of the parameter need not be bounded by a constant. An element
	// of a bounded list has an elem that is never bounded, since it is anything that the list can
	// hold, so large tells whether what the list reads is bounded.
	large bool
	// lam is the lambda of the parameter, parts are the matches whose values an element can be, when
	// they are known, and calls the values of calls on a recursion with the rule that the parts of
	// the list hold, for heldCalls when elems are not known.
	lam   *core.Lambda
	parts []valuePart
	calls []sizeKey
	// step is set for the element of a fold over a bounded list that holds no value twice, so that
	// each step reads another value (see stepReads).
	step bool
	// reshaped is set when a value of the parameter can include a value that the view reshapes
	// (reshapedValue).
	reshaped bool
}

// binding is a binding of a variable in a predicate: its node, in the context of the walk.
type binding struct {
	rule string
	n    *core.BindNode
	c    wctx
}

// captured returns the nodes of the expressions that rule captures as name.
func (k *classifier) captured(rule, name string) []core.Node {
	return k.captures[rule][name]
}

// content describes what a value can hold, for the copying operations that copy it.
type content struct {
	unbounded bool           // larger than a constant of the grammar, other than through variables
	vars      bool           // the value of a variable
	rec       map[string]int // captures that hold a call on a recursion with the rule, with counts
	// held are the calls on a recursion with the rule whose values the value holds and which hold
	// the value of the rule in turn (see feeds), so that holding one twice in the value of the rule
	// doubles it on each level of the recursion.
	held heldReads
	// reads are the calls on a recursion with the rule whose input the value covers: the calls of
	// held, and those in a node whose text it holds or in a list that it holds the elements of.
	reads heldReads
	acc   map[string]int // fold accumulators, with counts
	outer bool           // from outside a lambda that repeats, and unbounded
	look  bool           // can hold a capture made in a positive lookahead
	// sum is the largest degree of the sum of the sizes of the elements of a list that is not
	// bounded, over the evaluations of its lambda, that the value can hold one of.
	sum int
	// level is the degree of the size that one level of the recursion adds to the value that a copy
	// builds, when it can add up to more than the input over the levels, or 0.
	level int
}

// bounded reports whether the value is bounded in size by a constant of the grammar.
func (c content) bounded() bool {
	return !c.unbounded && !c.vars && !c.outer && len(c.rec) == 0 && len(c.acc) == 0
}

func (c *content) add(d content) {
	c.unbounded = c.unbounded || d.unbounded
	c.vars = c.vars || d.vars
	c.outer = c.outer || d.outer
	c.look = c.look || d.look
	c.sum = max(c.sum, d.sum)
	for n, v := range d.rec {
		if c.rec == nil {
			c.rec = map[string]int{}
		}
		c.rec[n] += v
	}
	c.held, c.reads = c.held.plus(d.held), c.reads.plus(d.reads)
	for n, v := range d.acc {
		if c.acc == nil {
			c.acc = map[string]int{}
		}
		c.acc[n] += v
	}
}

// join returns what either c or d can hold: a part of either, with the larger count.
func (c content) join(d content) content {
	j := content{unbounded: c.unbounded || d.unbounded, vars: c.vars || d.vars, outer: c.outer || d.outer, look: c.look || d.look,
		sum: max(c.sum, d.sum)}
	j.rec, j.held, j.acc = maxCounts(c.rec, d.rec), c.held.join(d.held), maxCounts(c.acc, d.acc)
	j.reads = c.reads.join(d.reads)
	return j
}

// atMostTwo caps the counts of c at 2: a count only says whether a part is copied more than once.
func (c content) atMostTwo() content {
	c.rec, c.held, c.acc = maxCounts(c.rec, nil), c.held.atMostTwo(), maxCounts(c.acc, nil)
	c.reads = c.reads.atMostTwo()
	for _, m := range []map[string]int{c.rec, c.acc} {
		for n, v := range m {
			m[n] = min(v, 2)
		}
	}
	return c
}

func (c content) equal(d content) bool {
	return c.unbounded == d.unbounded && c.vars == d.vars && c.outer == d.outer && c.look == d.look && c.sum == d.sum &&
		maps.Equal(c.rec, d.rec) && maps.Equal(c.held, d.held) && maps.Equal(c.reads, d.reads) && maps.Equal(c.acc, d.acc)
}

// maxCounts returns a new map with the larger count of each name in a or b, or nil for none.
func maxCounts(a, b map[string]int) map[string]int {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	m := maps.Clone(a)
	if m == nil {
		m = map[string]int{}
	}
	for n, v := range b {
		m[n] = max(m[n], v)
	}
	return m
}

// lighter reports whether c weighs less than d as a bound on a size: it has fewer counts of fold
// accumulators, then of recursion captures, then fewer of the outer, unbounded and variable parts.
// Either of two operands bounds the shorter of them, so the choice only keeps the class tighter.
func (c content) lighter(d content) bool {
	sum := func(m map[string]int) int {
		n := 0
		for _, v := range m {
			n += v
		}
		return n
	}
	b := func(x bool) int {
		if x {
			return 1
		}
		return 0
	}
	key := func(x content) [5]int {
		return [5]int{sum(x.acc), sum(x.rec), b(x.outer), b(x.unbounded), b(x.vars)}
	}
	kc, kd := key(c), key(d)
	return slices.Compare(kc[:], kd[:]) < 0
}

// compareOps are the operators that compare two strings character by character.
var compareOps = map[string]bool{"==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true}

// scalarOps are the binary operators other than + whose value is an int or a Boolean.
var scalarOps = map[string]bool{"==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true,
	"-": true, "*": true, "/": true, "%": true, "&&": true, "||": true}

// copyFuncs are the built-in functions that build a value in proportion to its size. list builds
// one element for each argument, which is bounded by the grammar. len examines a string value per
// character; the length of a node or a list is constant time. text is not one: the text of a node
// is a range of the input, which costs a constant, though its size counts where it is copied.
var copyFuncs = map[string]bool{"concat": true, "map": true, "filter": true, "len": true}

// walkPredicate walks the predicate or binding n, recording a binding.
func (k *classifier) walkPredicate(n core.Node, c wctx) {
	tc := actionCtx{rule: c.rule, c: c, pred: n}
	switch n := n.(type) {
	case *core.Pred:
		k.walkAction(n.Action, tc)
	case *core.BindNode:
		k.binds = append(k.binds, &binding{rule: c.rule, n: n, c: c})
		tc.value = k.heldVar(n.Var)
		k.walkAction(n.Action, tc)
	}
}

func (k *classifier) walkAction(t core.ActionExpr, tc actionCtx) {
	if t == nil {
		return
	}
	k.control.Poll()
	switch t := t.(type) {
	case *core.Member:
		k.walkProjected(t, t.X, tc)
	case *core.Cast:
		k.walkAction(t.X, tc)
		k.castVisits(t, tc)
	case *core.Convert:
		k.walkAction(t.X, tc)
	case *core.Unary:
		k.walkAction(t.X, tc.part(false))
	case *core.New:
		for _, f := range t.Fields {
			k.walkAction(f.Value, tc)
		}
	case *core.Tuple:
		for _, x := range t.Elems {
			k.walkAction(x, tc)
		}
	case *core.Binary:
		if t.Op == "+" && !k.isInt(t.L, tc) && !k.isInt(t.R, tc) {
			k.copyChecked(t, k.actionPos(t), tc)
			// The joined operands are one operation; walk the action expressions below them.
			for _, x := range k.joined(t, nil) {
				k.walkAction(x, tc)
			}
			return
		}
		if t.Op == "[]" {
			k.walkProjected(t, t.L, tc)
			k.walkAction(t.R, tc.part(false))
			return
		}
		// A comparison or an arithmetic operation builds an int or a Boolean, which holds none of
		// its operands.
		tc := tc.part(false)
		if compareOps[t.Op] && !k.isInt(t.L, tc) && !k.isInt(t.R, tc) {
			// Comparing two strings examines the characters of the shorter one, which is no
			// larger than either: count the operand that weighs less.
			l, r := k.sizeOf(t.L, tc, textSize), k.sizeOf(t.R, tc, textSize)
			if !l.bounded() && !r.bounded() {
				if r.lighter(l) {
					l = r
				}
				k.copied(t, k.actionPos(t), tc, l)
			}
		}
		k.walkAction(t.L, tc)
		k.walkAction(t.R, tc)
	case *core.Builtin:
		for i, a := range t.Args {
			held := tc.value && heldArg(t.Func, i)
			if lam, ok := a.(*core.Lambda); ok {
				k.lambdaCalls[lam] = t
				k.walkAction(lam.Body, k.lambdaCtx(t, i, lam, tc).part(held))
				continue
			}
			k.walkAction(a, tc.part(held))
		}
		if lam, ok := lambdaArg(t, 2); ok && (t.Func == "foldl" || t.Func == "foldr") && len(lam.Params) > 0 {
			k.checkFoldGrowth(t, lam, tc)
			k.foldVisits(t, tc)
		}
		switch {
		case t.Func == "len":
			// len builds an int, but examines all of a string value.
			var size content
			for _, a := range t.Args {
				if k.mayBeString(a) {
					size.add(k.sizeOf(a, tc, textSize))
				}
			}
			// The length is an int, which holds none of what it examines.
			k.copied(t, k.actionPos(t), tc.part(false), size)
		case copyFuncs[t.Func]:
			k.copyChecked(t, k.actionPos(t), tc)
		}
	case *core.Lambda:
		k.walkAction(t.Body, tc)
	}
}

// part returns the context of a part of the action expression of tc, whose value the value of the action expression holds
// when held is set.
func (tc actionCtx) part(held bool) actionCtx {
	tc.value = tc.value && held
	return tc
}

// heldArg reports whether the value of a call of the built-in function fn holds the value of its
// argument i, a lambda standing for the values it builds: text returns a string unchanged, concat
// joins its lists, filter keeps elements of its list and map holds the values of its lambda, and
// a fold holds its initial value and the values of its lambda, but not the list it visits.
func heldArg(fn string, i int) bool {
	switch fn {
	case "text", "concat", "list":
		return true
	case "filter":
		return i == 0
	case "map":
		return i == 1
	case "foldl", "foldr":
		return i != 1
	}
	return false
}

// mayBeString reports whether the value of t may be a string value rather than a node, a list or
// a tuple. Without the checked type of t (core.TypeOf) it may.
func (k *classifier) mayBeString(t core.ActionExpr) bool {
	ty, ok := core.TypeOf(t).(types.Ty)
	return !ok || k.stringIn(ty, map[string]bool{})
}

// stringIn reports whether a value of type t may be a string value, reading the value types of
// the rules that t refers to once each. An unknown type may.
func (k *classifier) stringIn(t types.Ty, seen map[string]bool) bool {
	switch t := t.(type) {
	case types.NodeTy, types.ListTy, types.TupleTy:
		return false
	case types.OptTy:
		return k.stringIn(t.Elem, seen)
	case types.JoinTy:
		for _, a := range t.Alts {
			if k.stringIn(a, seen) {
				return true
			}
		}
		return false
	case types.RuleTy:
		if seen[t.Name] {
			return false
		}
		seen[t.Name] = true
		r := k.byName[t.Name]
		if r == nil {
			return true
		}
		ty, ok := r.Type.(types.Ty)
		return !ok || k.stringIn(ty, seen)
	case types.BasicTy:
		return t == types.TyString || t == types.TyTop || t == types.TyAny
	}
	return true
}

// lambdaCtx returns the context of the body of the lambda that is argument i of call.
//
// A lambda over a list whose number of elements is bounded by a constant c runs at most c times
// for each evaluation of the call, so its copies are those of c copies of its body outside the
// lambda: it does not repeat, a copy from outside it is not reported for each element, and the
// accumulator of a fold holds what the initial value and the body can hold, at most a constant
// multiple of their sizes.
func (k *classifier) lambdaCtx(call *core.Builtin, i int, lam *core.Lambda, tc actionCtx) actionCtx {
	fold := call.Func == "foldl" || call.Func == "foldr"
	list := 0
	if fold {
		list = 1
	}
	var listArg core.ActionExpr
	if len(call.Args) > list {
		listArg = call.Args[list]
	}
	// A fold whose lambda builds a value that holds the accumulator twice doubles it on each step:
	// over a bounded list the growth is still a constant factor, but one exponential in the bound,
	// so the fold is checked as a fold over a list that is not bounded.
	bounded := listArg != nil && k.sizeOf(listArg, tc, listSize).bounded() && !(fold && k.doubles(call, lam, tc))
	// The parameters of the lambdas around a lambda over a list that is not bounded hold values
	// from outside it.
	params := map[string]param{}
	for n, p := range tc.params {
		p.outside = p.outside || !bounded
		params[n] = p
	}
	// An element of the list argument can hold anything that the list can. The elements of a list
	// that is not bounded are distinct parts of it, each seen once; the elements of a bounded list
	// are seen again whenever an enclosing lambda repeats.
	var elem content
	var elems []core.Node
	large := false
	if listArg != nil {
		if bounded {
			elem = k.sizeOf(&core.Member{X: listArg}, tc, textSize)
			// What the list reads, as it would count in a lambda that repeats.
			rtc := tc
			rtc.repeat = true
			r := k.sizeOfAny(&core.Member{X: listArg}, rtc)
			large = r.outer || r.vars || len(r.rec) > 0 || len(r.acc) > 0
		} else {
			elem = k.elemSize(listArg, tc)
			large = !elem.bounded()
		}
		elems = k.elemExprs(listArg, tc)
	}
	var init content
	if fold && bounded && len(call.Args) > 0 {
		init = k.sizeOf(call.Args[0], tc, textSize).join(k.sizeOf(call.Args[0], tc, listSize)).atMostTwo()
	}
	runs := k.foldRuns(listArg, tc)
	// The sizes that the classifier knows for the list and the accumulator.
	var listShape, acc growthShape
	if listArg != nil {
		listShape = k.valueShape(listArg, tc)
	}
	if fold && len(lam.Params) > 0 {
		acc = k.foldAccShape(call, lam, tc)
	}
	ld := shapeDegs(listShape)
	for j, n := range lam.Params {
		p := param{lam: lam}
		if fold && j == 0 {
			p.reshaped = k.reshapedValue(call, tc)
			p.acc = !bounded
			p.runs = runs
			p.elem = init
			p.large = !init.bounded()
			p.int = len(call.Args) > 0 && k.isInt(call.Args[0], tc)
			p.shape = acc
		} else {
			p.elem, p.elems, p.large = elem, elems, large
			p.reshaped = listArg != nil && k.reshapedValue(listArg, tc)
			p.look = listArg != nil && k.inLook(listArg, tc)
			p.shape = listShape.elem()
			if listArg != nil {
				p.parts = k.elemParts(listArg, partBase{lam: lam, name: n}, tc)
			}
			if fold && bounded && !k.repeatsRead(listArg, tc) {
				p.step = true
				base := partBase{lam: lam, name: n}
				p.elem.held, p.elem.reads = p.elem.held.ofStep(base), p.elem.reads.ofStep(base)
				for i := range p.parts {
					p.parts[i].path = thisStep
				}
			}
			if !bounded {
				// The lambda takes each element once in each of its runs.
				p.sum = addDeg(runs, ld[0])
			}
		}
		params[n] = p
	}
	tc.params, tc.lambda = params, true
	tc.repeat = tc.repeat || !bounded
	tc.elems = nil
	if !bounded {
		tc.runs = addDeg(tc.runs, max(1, ld[2]))
		tc.inner = max(1, ld[2])
		// The elements of a list of the captures of a repetition are distinct parts of the input
		// when their values are own; those of any other list, as one that holds a capture once for
		// each element of another, need not be.
		if len(elems) > 0 && k.ownExprs(elems, tc.rule) {
			tc.elems = lam.Params
			if fold && len(lam.Params) > 0 {
				tc.elems = lam.Params[1:]
			}
		}
	}
	if fold && bounded && len(lam.Params) > 0 {
		// The accumulator also holds what the body builds from it and from the other parameters,
		// after any number of steps: the parts and their counts, capped at 2, only grow, so
		// they reach a fixed point. The fold runs at most c times, so this can only overstate.
		for {
			acc := params[lam.Params[0]]
			body := k.sizeOf(lam.Body, tc, textSize)
			// The accumulators of the folds inside the body are not in scope where the
			// accumulator is read.
			body.acc = maps.Clone(body.acc)
			for n := range body.acc {
				if p, ok := params[n]; !ok || !p.acc {
					delete(body.acc, n)
				}
			}
			body.held, body.reads = body.held.afterStep(lam), body.reads.afterStep(lam)
			next := acc.elem.join(body.atMostTwo())
			if next.equal(acc.elem) {
				break
			}
			acc.elem = next
			params[lam.Params[0]] = acc
		}
	}
	return tc
}

// ownExprs reports whether the value of a match of each of exprs, captured in rule, is own (see
// complexity_sizes.go).
func (k *classifier) ownExprs(exprs []core.Node, rule string) bool {
	for _, e := range exprs {
		if !k.ownExpr(e, rule, k.ownRules()) {
			return false
		}
	}
	return true
}

// foldRuns returns the number of evaluations, as a power of the size of the input, of a call over
// list in the context tc: the degree of the number of elements of the list of each lambda around
// it over a list that is not bounded, but without the innermost of them when list reads only its
// elements and they are own, since their sizes add up to at most the input over its evaluations.
func (k *classifier) foldRuns(list core.ActionExpr, tc actionCtx) int {
	if tc.runs == 0 || list == nil {
		return tc.runs
	}
	own := len(tc.elems) > 0
	core.WalkActionExpr(list, func(x core.ActionExpr) {
		if name, _, ok := capRef(x); ok && !slices.Contains(tc.elems, name) {
			own = false
		}
		if _, ok := x.(*core.VarRef); ok {
			own = false
		}
	})
	// The list of a run is then built from one element, own, by forms of degree 1 in its size.
	if own && tc.runs < unknownDeg && maxDeg(shapeDegs(k.valueShape(list, tc))) <= 1 {
		return tc.runs - tc.inner
	}
	return tc.runs
}

// elemSize describes what the size of an element of the list t can depend on: anything that the
// captures and variables that t reads can hold.
func (k *classifier) elemSize(t core.ActionExpr, tc actionCtx) content {
	saved, savedRepeat := tc.lambda, tc.repeat
	tc.lambda, tc.repeat = false, false
	c := k.sizeOf(&core.Member{X: t}, tc, textSize)
	tc.lambda, tc.repeat = saved, savedRepeat
	c.outer = false
	return c
}

// joined flattens a join of strings with + into its operands.
func (k *classifier) joined(t core.ActionExpr, acc []core.ActionExpr) []core.ActionExpr {
	if x, ok := t.(*core.Binary); ok && x.Op == "+" {
		return k.joined(x.R, k.joined(x.L, acc))
	}
	return append(acc, t)
}

// isInt reports whether t is known to be an int.
func (k *classifier) isInt(t core.ActionExpr, tc actionCtx) bool {
	if name, param, ok := capRef(t); ok {
		if p, ok := tc.params[name]; ok && param {
			return p.int
		}
		return false
	}
	switch t := t.(type) {
	case *core.Const:
		_, ok := t.Value.(int)
		return ok
	case *core.Unary:
		return t.Op == "-"
	case *core.Binary:
		switch t.Op {
		case "-", "*", "/", "%":
			return true
		case "+":
			return k.isInt(t.L, tc) || k.isInt(t.R, tc)
		}
	case *core.Builtin:
		return t.Func == "len"
	case *core.VarRef:
		return k.varType[t.Name] == "int"
	case *core.Cast:
		// The module carries the checked type of a cast only when the grammar's types check, and
		// the classifier also classifies a grammar whose types do not, so it reads the type that
		// the grammar writes: a declaration, as the types of the variables are.
		if c, ok := k.actionOrigin(t).(*ast.Cast); ok {
			if r, ok := c.Type.(*ast.TypeRef); ok {
				return r.Name == "int"
			}
		}
	}
	return false
}

// sizeMode says how a copying operation measures an operand: the characters of a string or the
// elements of a list. A list operand costs its number of elements; its elements are shared.
type sizeMode uint8

const (
	textSize sizeMode = iota
	listSize
	// partSize stands for any part of a value, in either measure: what an index or a member that is
	// not a known capture can take from it. Only the values that a value holds are followed in it.
	partSize
)

// sizeOf describes what the size of the value of t, measured in mode, can depend on.
func (k *classifier) sizeOf(t core.ActionExpr, tc actionCtx, mode sizeMode) content {
	var c content
	if name, param, ok := capRef(t); ok {
		if p, ok := tc.params[name]; ok && (param || tc.lambda) {
			if p.acc {
				c.acc = map[string]int{name: 1}
			}
			c.add(p.elem)
			if parts, ok := k.partsOf(t, tc); ok {
				c.held, c.reads = k.readsOf(parts, tc, mode), k.coveredBy(parts, tc)
			}
			c.sum = max(c.sum, p.sum)
			c.outer = c.outer || tc.repeat && p.outside && p.large
			c.unbounded = true
			return c
		}
		if d, ok := k.operandValue(tc.rule, name, mode); ok {
			c.add(d)
			c.outer = tc.repeat
			return c
		}
		exprs := k.captured(tc.rule, name)
		if len(exprs) == 0 {
			c.unbounded = true
		}
		for _, e := range exprs {
			c.add(k.exprSize(e, tc, mode, "$"+name))
		}
		if parts, ok := k.partsOf(t, tc); ok {
			held, reads := k.readsOf(parts, tc, mode), k.coveredBy(parts, tc)
			c.held, c.reads = k.othersOf(c.held, reads, tc.rule).plus(held), k.othersOf(c.reads, reads, tc.rule).plus(reads)
		}
		// A capture in a lookahead whose size is not bounded holds input that the match does not
		// consume.
		c.look = c.look || k.lookCaptures(tc.rule)[name] && c.unbounded
		c.outer = tc.repeat && c.unbounded
		return c
	}
	switch t := t.(type) {
	case nil, *core.Const, *core.Unary, *core.Lambda, *core.New, *core.Tuple:
		// Numbers, Booleans and structs are not strings or lists; a list literal has as many
		// elements as it has items.
	case *core.Cast:
		return k.sizeOf(t.X, tc, mode)
	case *core.Convert:
		// A conversion keeps the range and the content of the node.
		if convertSizeOn {
			return k.sizeOf(t.X, tc, mode)
		}
	case *core.VarRef:
		c = k.varSize(t.Name, tc, mode)
	case *core.Member:
		exprs, param, ok := k.actionExprs(t, tc)
		if !ok {
			return k.sizeOfPart(t, tc, mode)
		}
		name := "$" + strings.TrimPrefix(t.Name, "$")
		if len(exprs) == 0 {
			c.unbounded = true
		}
		for _, e := range exprs {
			c.add(k.exprSize(e, tc, mode, name))
		}
		if parts, ok := k.partsOf(t, tc); ok {
			held, reads := k.readsOf(parts, tc, mode), k.coveredBy(parts, tc)
			c.held, c.reads = k.othersOf(c.held, reads, tc.rule).plus(held), k.othersOf(c.reads, reads, tc.rule).plus(reads)
		}
		// The member can be a capture in a lookahead of the value it is taken from, or a part of
		// a value captured in one.
		c.look = c.look || k.inLook(t, tc) && c.unbounded
		c.outer = tc.repeat && (!param || k.outsideParam(t, tc)) && c.unbounded
	case *core.Binary:
		switch {
		case t.Op == "+":
			if !k.isInt(t.L, tc) && !k.isInt(t.R, tc) {
				c.add(k.sizeOf(t.L, tc, textSize))
				c.add(k.sizeOf(t.R, tc, textSize))
			}
		case scalarOps[t.Op]:
			// An int or a Boolean.
		default:
			// An element of a list, as x[i], can hold anything that the list can.
			return k.sizeOfPart(t, tc, mode)
		}
	case *core.Builtin:
		switch t.Func {
		case "len", "list":
			// An int, and a list with one element for each argument.
		case "text":
			for _, a := range t.Args {
				c.add(k.sizeOf(a, tc, textSize))
			}
		case "concat":
			for _, a := range t.Args {
				c.add(k.sizeOf(a, tc, listSize))
			}
		case "map", "filter":
			if len(t.Args) > 0 {
				c.add(k.sizeOf(t.Args[0], tc, listSize))
			}
		case "foldl", "foldr":
			if len(t.Args) > 0 {
				c.add(k.sizeOf(t.Args[0], tc, mode))
			}
			for i, a := range t.Args {
				if lam, ok := a.(*core.Lambda); ok {
					c.add(k.sizeOf(lam.Body, k.lambdaCtx(t, i, lam, tc), mode))
				}
			}
		default:
			c.unbounded = true
		}
	default:
		return k.sizeOfAny(t, tc)
	}
	return c
}

// varBind is a binding of a variable in the rule that holds it.
type varBind struct {
	rule string
	n    *core.BindNode
}

// varBinds returns the bindings of the variable v in all the rules.
func (k *classifier) varBinds(v string) []varBind {
	if k.varBinding == nil {
		k.varBinding = map[string][]varBind{}
		for _, r := range k.rules {
			walkNodes(k.ruleBody(r.Name), func(n core.Node) {
				if b, ok := n.(*core.BindNode); ok {
					k.varBinding[b.Var] = append(k.varBinding[b.Var], varBind{r.Name, b})
				}
			})
		}
	}
	return k.varBinding[v]
}

// varReadsOn makes a read of a variable hold what the bindings that can reach it bind (varSize),
// as the definitions of holds and includes in the parsing specification require. It is on by
// default; the variable is a test hook, whose off setting is the classifier that counted a read
// as the value of the variable only, which classified grammars whose values double on each level
// of a recursion, such as r = ("(" c:r ")" {x := $c} => x + x) / ("a" => "a"), linear given an
// environment bound.
var varReadsOn = true

// varSize describes the size of the value that a read of the variable v in the rule of tc holds:
// the value of the variable, and what the values bound by the bindings that can reach the read
// hold, which are its bindings earlier in the rule that reads it and its bindings in every rule
// that can call that rule, directly or indirectly. What a binding binds is measured in the rule of
// the binding, so that a call on a recursion with it is a call on a recursion with that rule.
func (k *classifier) varSize(v string, tc actionCtx, mode sizeMode) content {
	c := content{vars: true}
	k.eachBinding(v, tc, func(b varBind) {
		d := k.sizeOf(b.n.Action, actionCtx{rule: b.rule}, mode)
		if tc.pred == core.Node(b.n) && !k.inRepetition(b.n, b.rule) {
			// A binding outside a repetition binds once for each match of its rule, so what it reads of
			// its variable holds no value of a call of this match that it bound itself.
			d.held = nil
		}
		c.add(d)
	})
	return c
}

// eachBinding calls f with each binding of the variable v that can reach a read of it in the rule
// of tc, unless a read of v is being followed.
func (k *classifier) eachBinding(v string, tc actionCtx, f func(b varBind)) {
	if !varReadsOn || k.readingVars[v] {
		return
	}
	if k.readingVars == nil {
		k.readingVars = map[string]bool{}
	}
	k.readingVars[v] = true
	defer delete(k.readingVars, v)
	for _, b := range k.varBinds(v) {
		if from, to := k.holder(b.rule), k.holder(tc.rule); from != to && !k.reachable(from)[to] && !k.reachable(b.rule)[tc.rule] {
			continue
		}
		f(b)
	}
}

// holder returns the rule as written that holds rule: the rule itself, or the rule that holds the
// inline action that a hidden rule stands for.
func (k *classifier) holder(rule string) string {
	if h, ok := k.inlineNames.Holder(rule); ok {
		return h
	}
	return rule
}

// sizeOfPart is sizeOfAny for an index or a member. Where the matches whose value it can be are
// known, it holds what their values hold in mode: the text of a node holds only input.
func (k *classifier) sizeOfPart(t core.ActionExpr, tc actionCtx, mode sizeMode) content {
	c := k.sizeOfAny(t, tc)
	if parts, ok := k.partsOf(t, tc); ok {
		c.held = k.readsOf(parts, tc, mode)
	}
	return c
}

// sizeOfAny describes the size of the value of t without looking at how it is built: anything
// that the captures and variables it reads can hold.
func (k *classifier) sizeOfAny(t core.ActionExpr, tc actionCtx) content {
	var c content
	outer := false
	{
		core.WalkActionExpr(t, func(x core.ActionExpr) {
			if x, ok := x.(*core.VarRef); ok {
				c.add(k.varSize(x.Name, tc, textSize))
				return
			}
			name, param, ok := capRef(x)
			if !ok {
				return
			}
			if p, ok := tc.params[name]; ok && (param || tc.lambda) {
				if p.acc {
					c.add(content{acc: map[string]int{name: 1}})
				}
				c.add(p.elem)
				c.sum = max(c.sum, p.sum)
				outer = outer || p.outside && p.large
				return
			}
			if d, ok := k.operandValue(tc.rule, name, textSize); ok {
				outer = true
				c.add(d)
				return
			}
			// A value from outside the lambda counts as outer only when it is not bounded.
			exprs := k.captured(tc.rule, name)
			if len(exprs) == 0 {
				outer = true
				c.look = c.look || k.lookCaptures(tc.rule)[name]
			}
			for _, e := range exprs {
				d := k.deepSize(e, tc, "$"+name)
				outer = outer || !d.bounded()
				c.look = c.look || k.lookCaptures(tc.rule)[name] && d.unbounded
				c.add(d)
			}
		})
		c.unbounded = true
		c.outer = tc.repeat && outer
	}
	c.held, c.reads = k.partReads(t, tc, false), k.partReads(t, tc, true)
	return c
}

// actionExprs returns the captured nodes whose values t can be: a capture, a member $y of such a
// value, which is the value of a capture y inside it, or an element of a list whose elements are
// known. param reports a value that comes from a lambda parameter.
func (k *classifier) actionExprs(t core.ActionExpr, tc actionCtx) (exprs []core.Node, param, ok bool) {
	if name, isParamRef, isRef := capRef(t); isRef {
		if p, isParam := tc.params[name]; isParam && (isParamRef || tc.lambda) {
			return p.elems, true, p.elems != nil && !p.acc
		}
		exprs := k.captured(tc.rule, name)
		return exprs, false, len(exprs) > 0
	}
	m, isMember := t.(*core.Member)
	if !isMember || !strings.HasPrefix(m.Name, "$") {
		return nil, false, false
	}
	inner, param, ok := k.actionExprs(m.X, tc)
	if !ok {
		return nil, false, false
	}
	name := strings.TrimPrefix(m.Name, "$")
	for _, e := range inner {
		found := false
		walkNodes(k.capturesOf(e), func(x core.Node) {
			if cp, isCap := x.(*core.Capture); isCap && cp.Name == name {
				exprs = append(exprs, cp.Body)
				found = true
			}
		})
		if !found {
			// The value can be one that the node does not build itself, such as the value
			// of a rule that it calls.
			return nil, false, false
		}
	}
	return exprs, param, true
}

// outsideParam reports whether t, a member of a member of a lambda parameter and so on, is taken
// from a parameter of a lambda around the innermost lambda over a list that is not bounded.
func (k *classifier) outsideParam(t core.ActionExpr, tc actionCtx) bool {
	for {
		m, ok := t.(*core.Member)
		if !ok {
			break
		}
		t = m.X
	}
	name, param, ok := capRef(t)
	if !ok {
		return false
	}
	p, isParam := tc.params[name]
	return isParam && (param || tc.lambda) && p.outside
}

// capturesOf returns the node whose captures the value of the captured node n holds: the body of
// the rule that n calls when the rule has no action and is not an Operators Rule, since the node
// of such a call holds the captures of its body, and n itself otherwise.
func (k *classifier) capturesOf(n core.Node) core.Node {
	if name, isCall := k.calledRule(unwrapValue(n)); isCall {
		if d := k.byName[name]; d != nil && k.ruleAction(name) == nil && !isOperators(d.Body) {
			return k.ruleBody(name)
		}
	}
	return n
}

// inLook reports whether the value of t can be captured in a positive lookahead, or be a part of
// a value captured in one, so that it holds input that the match does not consume. A capture that
// a rule returns is the size of that rule, which sizeOf follows.
func (k *classifier) inLook(t core.ActionExpr, tc actionCtx) bool {
	if name, param, ok := capRef(t); ok {
		if p, isParam := tc.params[name]; isParam && (param || tc.lambda) {
			return p.look
		}
		return k.lookCaptures(tc.rule)[name]
	}
	if m, ok := t.(*core.Member); ok {
		if k.inLook(m.X, tc) {
			return true
		}
		inner, _, ok := k.actionExprs(m.X, tc)
		if !ok {
			return k.sizeOfAny(m, tc).look
		}
		name := strings.TrimPrefix(m.Name, "$")
		found := false
		for _, e := range inner {
			walkNodes(k.capturesOf(e), func(x core.Node) {
				if look, isLook := x.(*core.Look); isLook && !look.Neg {
					walkNodes(look.Body, func(y core.Node) {
						if cp, isCap := y.(*core.Capture); isCap && cp.Name == name {
							found = true
						}
					})
				}
			})
		}
		return found
	}
	return k.sizeOf(t, tc, listSize).look
}

// elemExprs returns the nodes whose values are the elements of the list t, or nil when they are
// not known: t is the value of repetitions.
func (k *classifier) elemExprs(t core.ActionExpr, tc actionCtx) []core.Node {
	exprs, _, ok := k.actionExprs(t, tc)
	if !ok {
		return nil
	}
	var out []core.Node
	for _, e := range exprs {
		e = unwrapValue(e)
		if o, isOpt := e.(*core.Opt); isOpt {
			e = unwrapValue(o.Body)
		}
		r, isRep := e.(*core.Repeat)
		if !isRep {
			return nil
		}
		out = append(out, r.Body)
	}
	return out
}

// unwrapValue removes the captures and atomic expressions around n, which do not change its value.
func unwrapValue(n core.Node) core.Node {
	for {
		switch x := n.(type) {
		case *core.Capture:
			n = x.Body
		case *core.Text:
			n = x.Body
		default:
			return n
		}
	}
}

// exprSize describes what the size of the value of the captured node n, measured in mode, can
// depend on. name names the capture in witnesses.
func (k *classifier) exprSize(n core.Node, tc actionCtx, mode sizeMode, name string) content {
	switch x := n.(type) {
	case *core.Capture:
		return k.exprSize(x.Body, tc, mode, name)
	case *core.Drop:
		return k.exprSize(x.Body, tc, mode, name)
	case *core.Text:
		return k.exprSize(x.Body, tc, mode, name)
	case *core.Opt:
		return k.exprSize(x.Body, tc, mode, name)
	case *core.Choice:
		var c content
		for _, alt := range x.Alts {
			c.add(k.exprSize(alt.Body, tc, mode, name))
		}
		return c
	case *core.Repeat:
		if mode == listSize {
			// A list with one element for each iteration.
			return content{unbounded: x.Max < 0}
		}
		return k.deepSize(n, tc, name)
	}
	callee, isCall := k.calledRule(n)
	if !isCall {
		return k.deepSize(n, tc, name)
	}
	if k.byName[callee] == nil {
		return content{}
	}
	// A rule that consumes little can return a capture in a lookahead, which is as large as the
	// input after it: its value is bounded only when its consumption is and it holds no such
	// capture.
	look := k.looks(callee, mode)
	c := content{unbounded: !k.boundedOf(n) || look, look: look}
	if k.onRecursion(tc.rule, callee) && k.includes(callee, mode) {
		c.rec = map[string]int{name: 1}
	}
	// The value of a call holds what the variables that its rule reads hold.
	for _, v := range k.vars[callee] {
		d := k.varSize(v, actionCtx{rule: callee}, mode)
		d.vars, d.unbounded = false, false
		if !k.heldVar(v) {
			d.held = nil
		}
		c.add(d)
	}
	return c
}

// deepSize describes the size of the value of n without looking at how it is built: it can hold
// anything that n matches or calls.
func (k *classifier) deepSize(n core.Node, tc actionCtx, name string) content {
	k.lookedRules()
	look := k.exprLooks(n, tc.rule)
	c := content{unbounded: !k.boundedOf(n) || look, look: look}
	found := false
	walkNodes(n, func(x core.Node) {
		if callee, ok := k.calledRule(x); ok && k.byName[callee] != nil && k.onRecursion(tc.rule, callee) {
			found = true
		}
	})
	if found {
		c.rec = map[string]int{name: 1}
	}
	return c
}

// onRecursion reports whether a call of callee in rule is a call on a recursion with rule.
func (k *classifier) onRecursion(rule, callee string) bool {
	return k.recursive[rule] && k.scc[callee] == k.scc[rule]
}

// includes reports whether the size of the value of rule, measured in mode, can include the size
// of the value of a call on a recursion with it, so that the sizes of the values of the recursion
// add up. A value that passes the value of a call on, as $x does, includes what that value
// includes. A rule on a cycle of such values is assumed to include them, as is an Operators Rule.
func (k *classifier) includes(rule string, mode sizeMode) bool {
	key := sizeKey{rule, mode}
	if v, ok := k.includesMemo[key]; ok {
		return v
	}
	k.includesMemo[key] = true
	// A read of a variable that includes is called from is followed afresh: a cycle through the
	// values of rules ends at the assumption above, and one through the bindings of a variable at
	// the read in progress within this evaluation.
	reading := k.readingVars
	k.readingVars = nil
	defer func() { k.readingVars = reading }()
	r := k.byName[rule]
	v := true
	tc := actionCtx{rule: rule}
	switch {
	case isOperators(r.Body):
	case k.ruleAction(rule) != nil:
		v = len(k.sizeOf(k.ruleAction(rule), tc, mode).rec) > 0
	default:
		// The value of a rule without an action is the value of its expression.
		v = len(k.exprSize(k.ruleBody(rule), tc, mode, rule).rec) > 0
	}
	k.includesMemo[key] = v
	return v
}

// operandValuesOn makes $lhs and $rhs in the action of an operator part, and $value in the
// whole-rule action, hold the value of a call on a recursion with the Operators Rule where it can
// (operandValue), as condition 4 requires. It is on by default; the variable is a test hook, whose
// off setting is the classifier that counted them as values of unknown size only, which classified
// the doubling of e = #operators { operand "a" => "a"; level a { infix left "+" => $lhs + $lhs } }
// linear.
var operandValuesOn = true

// operandValue describes the size, measured in mode, of $lhs or $rhs in the action of an operator
// part of the Operators Rule rule, or of $value in its whole-rule action. $lhs and $rhs are the
// value of an operand or of an earlier application of a part, which the rule applies again at each
// operator, so they hold the value of the rule as the value of a call on a recursion with it does,
// and the value of the part holds it in turn. $value is the folded value, the value of a part,
// which holds what the values of the parts hold (foldedValue). ok is false for any other capture.
func (k *classifier) operandValue(rule, name string, mode sizeMode) (c content, ok bool) {
	if !operandValuesOn || name != "lhs" && name != "rhs" && name != "value" || len(k.captures[rule][name]) > 0 {
		return content{}, false
	}
	r := k.byName[rule]
	if r == nil || !isOperators(r.Body) {
		return content{}, false
	}
	n := "$" + name
	if name == "value" {
		return k.foldedValue(r.Body.(*core.OperatorsRule), rule, mode, n), true
	}
	return content{unbounded: true, rec: map[string]int{n: 1}, held: readOf(heldKey{operand: n}, n)}, true
}

// foldedValue describes the size, measured in mode, of the folded value of the Operators Rule ops
// of rule, the value of one of its parts: it holds a call on a recursion with the rule, once, when
// the value of a part holds one other than through $lhs and $rhs, and that call holds the value of
// the rule in turn when it does in the value of a part. name names the value in witnesses.
func (k *classifier) foldedValue(ops *core.OperatorsRule, rule string, mode sizeMode, name string) content {
	tc := actionCtx{rule: rule}
	var parts content
	for _, o := range ops.Operands {
		if o.Action != nil {
			parts.add(k.sizeOf(o.Action, tc, mode))
		} else {
			parts.add(k.exprSize(o.Body, tc, mode, name))
			parts.held = parts.held.plus(k.readsOf([]valuePart{{n: o.Body, name: name}}, tc, mode))
		}
	}
	for _, op := range ops.Ops {
		if op.Line.Action != nil {
			parts.add(k.sizeOf(op.Line.Action, tc, mode))
		}
		// The default action of an operator part builds a node, which is not a string or a list.
	}
	// $lhs and $rhs in the action of a part stand for the values of parts, which the other
	// values of parts already describe: they hold earlier applications in the same call, not
	// calls on a recursion.
	c := content{unbounded: true, vars: parts.vars, look: parts.look, sum: parts.sum}
	if hasOtherThanOperands(parts.rec) {
		c.rec = map[string]int{name: 1}
	}
	for h := range parts.held {
		if h.operand != "$lhs" && h.operand != "$rhs" {
			c.held = readOf(heldKey{operand: name}, name)
			break
		}
	}
	return c
}

// hasOtherThanOperands reports whether counts names a value other than $lhs and $rhs.
func hasOtherThanOperands(counts map[string]int) bool {
	for n := range counts {
		if n != "$lhs" && n != "$rhs" {
			return true
		}
	}
	return false
}

// isOperators reports whether the body n of a rule is an Operators Rule.
func isOperators(n core.Node) bool {
	_, ok := n.(*core.OperatorsRule)
	return ok
}

type sizeKey struct {
	rule string
	mode sizeMode
}

// copyChecked checks a copying operation (condition 4) and records it as a scanning source when an
// operand can be larger than a constant of the grammar.
func (k *classifier) copyChecked(t core.ActionExpr, pos ast.Pos, tc actionCtx) {
	c := k.sizeOf(t, tc, textSize)
	if len(c.rec) > 0 {
		c.level = k.levelDegree(t, c, tc)
	}
	k.copied(t, pos, tc, c)
}

// copied checks the copying operation t, which copies a value of the size all.
func (k *classifier) copied(t core.ActionExpr, pos ast.Pos, tc actionCtx, all content) {
	k.copiedAs(t, pos, tc, all, "copies")
}

// copiedAs is copied for the copying operation t whose work on the value of the size all the
// messages call by verb: a fold visits the elements of its list, and a cast examines them.
func (k *classifier) copiedAs(t core.ActionExpr, pos ast.Pos, tc actionCtx, all content, verb string) {
	text := k.showAction(t)
	worst := func(m map[string]int) (string, int) {
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		best, count := "", 0
		for _, n := range names {
			if m[n] > count {
				best, count = n, m[n]
			}
		}
		return best, count
	}
	// A copy that the value of the rule holds and that holds the value of a call on the recursion
	// more than once, where that value holds the value of the rule in turn, makes the value of
	// each level at least twice the value of the level inside it, and the copy costs that size.
	heldName, held := k.worstRead(all.held, tc.rule)
	doubles := held > 1 && tc.value
	if all.sum >= unknownDeg {
		k.reason(tc.rule, pos, "%s at %s %s, for each element, a value whose size the classifier does not bound",
			text, at(tc.rule, pos), verb)
	} else if all.sum >= 2 {
		// The copies of the elements of a list over the evaluations of the lambda add up to the
		// sum of their sizes.
		k.cause(CauseSelfGrowingValue, ClassPoly, all.sum, tc.rule, pos, "%s: %s at %s %s elements whose sizes add up to more than the input",
			degreeText(ClassPoly, all.sum), text, at(tc.rule, pos), verb)
	}
	if n, count := worst(all.acc); count > 0 {
		// The fold copies its accumulator on each of its steps, and runs once for each evaluation
		// of the lambdas around it.
		class, degree := ClassPoly, addDeg(2, tc.params[n].runs)
		if count > 1 {
			class, degree = ClassExp, 0
		}
		if class == ClassPoly && degree >= unknownDeg {
			k.reason(tc.rule, pos, "%s at %s %s the fold accumulator %s in runs whose number the classifier does not bound",
				text, at(tc.rule, pos), verb, n)
		} else {
			k.cause(CauseSelfGrowingValue, class, degree, tc.rule, pos, "%s: %s at %s %s the fold accumulator %s%s",
				degreeText(class, degree), text, at(tc.rule, pos), verb, n, times(count))
		}
	} else if n, count := worst(all.rec); count > 0 && !doubles {
		// A copy of the value of a call on the recursion costs its size, which adds up over the
		// levels of the recursion to at most its size degree plus one, however many times it is
		// copied, unless the copies double the value itself (below).
		degree := 2
		if all.level >= unknownDeg {
			k.reason(tc.rule, pos, "%s at %s %s, on each level of a recursion, a value whose size the classifier does not bound",
				text, at(tc.rule, pos), verb)
		} else if all.level > 0 {
			// The copies of what each level adds add up to one degree more, and to two when the value
			// of the rule holds the copy and that holds the value of the level inside it.
			degree = max(degree, all.level+1)
			if held > 0 && tc.value {
				degree = max(degree, all.level+2)
			}
		}
		k.cause(CauseSelfGrowingValue, ClassPoly, degree, tc.rule, pos, "%s: %s at %s %s %s, which holds a call on a recursion with rule %s%s",
			degreeText(ClassPoly, degree), text, at(tc.rule, pos), verb, n, tc.rule, times(count))
	}
	if doubles {
		k.cause(CauseSelfGrowingValue, ClassExp, 0, tc.rule, pos, "%s: %s at %s copies %s%s into the value of rule %s, and %s holds a call on a recursion whose value holds the value of rule %s, so the value can double on each level of the recursion",
			degreeText(ClassExp, 0), text, at(tc.rule, pos), heldName, times(held), tc.rule, heldName, tc.rule)
	}
	if all.outer {
		k.reason(tc.rule, pos, "%s at %s %s, for each element, a value from outside its lambda that is not bounded by a constant",
			text, at(tc.rule, pos), verb)
	}
	if all.vars {
		k.envCause(tc.rule, pos, "%s at %s %s the value of a variable", text, at(tc.rule, pos), verb)
	}
	// A capture in a positive lookahead holds input that the match does not consume, so its value
	// can be as large at every position, and a copy of it repeats over that input.
	if all.look && all.unbounded {
		k.reason(tc.rule, pos, "%s at %s %s a value that can hold a capture in a positive lookahead, which the input that the match consumes does not bound",
			text, at(tc.rule, pos), verb)
	}
	if all.unbounded || len(all.rec) > 0 || len(all.acc) > 0 {
		s := &source{rule: tc.rule, pos: pos, what: "the copying operation " + text, copies: true}
		k.addSource(tc.c, pos, CauseOther, s.what).copies = true
		if tc.pred != nil && k.predicateSource[tc.pred] == nil {
			k.predicateSource[tc.pred] = s
		}
		if tc.pred != nil {
			k.srcNodes[tc.pred] = true
			k.copyOps[tc.pred] = append(k.copyOps[tc.pred], &copyOp{expr: t, src: s})
		}
		if tc.pred == nil {
			if k.actionSource[tc.rule] == nil {
				k.actionSource[tc.rule] = s
			}
			mark := k.actionMark(tc.rule)
			k.copyOps[mark] = append(k.copyOps[mark], &copyOp{expr: t, src: s})
		}
	}
}

func times(n int) string {
	if n > 1 {
		return fmt.Sprintf(" %d times", n)
	}
	return ""
}

// --- Bindings ---

// actionVars returns the variables that the value of t can depend on: those it reads, and those
// that the rules called in the captures it reads read.
func (k *classifier) actionVars(t core.ActionExpr, rule string) map[string]bool {
	out := map[string]bool{}
	ruleVars := func(n core.Node) {
		walkNodes(n, func(x core.Node) {
			if callee, ok := k.calledRule(x); ok {
				for _, v := range k.vars[callee] {
					out[v] = true
				}
			}
		})
	}
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if x, ok := x.(*core.VarRef); ok {
			out[x.Name] = true
		}
		if name, param, ok := capRef(x); ok && !param {
			for _, e := range k.captured(rule, name) {
				ruleVars(e)
			}
		}
	})
	return out
}

// constant reports whether t reads nothing that the input can change.
func constant(t core.ActionExpr) bool {
	ok := true
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		switch x.(type) {
		case *core.VarRef, *core.SlotRef, *core.Local, *core.Member:
			ok = false
		}
	})
	return ok
}

// selfDependent reports whether the binding reads, through any chain of bindings, captures and
// rule values, its variable's own earlier value.
func (k *classifier) selfDependent(b *binding, deps map[string]map[string]bool) bool {
	seen := map[string]bool{}
	var visit func(v string) bool
	visit = func(v string) bool {
		if v == b.n.Var {
			return true
		}
		if seen[v] {
			return false
		}
		seen[v] = true
		for w := range deps[v] {
			if visit(w) {
				return true
			}
		}
		return false
	}
	for v := range k.actionVars(b.n.Action, b.rule) {
		if visit(v) {
			return true
		}
	}
	return false
}

// reaches reports whether the value that the binding binds can reach a later evaluation of the
// same binding: it is in the element of a repetition or an Operators Rule with no negative
// lookahead between them, or a sequence has it in one element and a call that can reach its rule
// again in a later element. strict limits the depths to groups, options, choices, captures, discards and
// atomic expressions, which the growing-variable check requires.
func (k *classifier) reaches(b *binding, strict bool) (string, bool) {
	if strict {
		if b.c.inNot {
			return "", false
		}
		if b.c.inRepeat {
			return "the repetition around it", true
		}
	} else if b.c.inRepeat || b.c.ops {
		return "the repetition around it", true
	}
	frames := b.c.seqs
	if strict {
		frames = frames[b.c.strictFrom:]
	}
	for _, f := range frames {
		for _, later := range f.seq.Items[f.index+1:] {
			if r := k.reachingCall(later, b.rule, strict); r != nil {
				callee, _ := k.calledRule(r)
				return "the call " + callee + " at " + at(b.rule, k.posOf(r)), true
			}
		}
	}
	return "", false
}

// reachingCall returns a call in n that can reach rule again.
func (k *classifier) reachingCall(n core.Node, rule string, strict bool) core.Node {
	var found core.Node
	reaching := func(x core.Node) bool {
		callee, ok := k.calledRule(x)
		return ok && k.byName[callee] != nil && k.reachable(callee)[rule]
	}
	var visit func(n core.Node)
	visit = func(n core.Node) {
		if found != nil || n == nil {
			return
		}
		if _, isCall := k.calledRule(n); isCall {
			if reaching(n) {
				found = n
			}
			return
		}
		switch x := n.(type) {
		case *core.Opt:
			visit(x.Body)
		case *core.Capture:
			visit(x.Body)
		case *core.Drop:
			visit(x.Body)
		case *core.Text:
			visit(x.Body)
		case *core.Seq:
			for _, it := range x.Items {
				visit(it)
			}
		case *core.Choice:
			for _, alt := range x.Alts {
				visit(alt.Body)
			}
		default:
			if !strict {
				walkNodes(n, func(y core.Node) {
					if found == nil && reaching(y) {
						found = y
					}
				})
			}
		}
	}
	visit(n)
	return found
}

// checkValues checks condition 1 and records the bindings that make the class linear given an
// environment bound.
func (k *classifier) checkValues() {
	deps := map[string]map[string]bool{}
	for _, b := range k.binds {
		if deps[b.n.Var] == nil {
			deps[b.n.Var] = map[string]bool{}
		}
		for v := range k.actionVars(b.n.Action, b.rule) {
			deps[b.n.Var][v] = true
		}
	}
	// A variable whose values lie in a set bounded by a constant adds at most that many
	// combinations of values at a position, whatever its bindings read.
	d := k.finiteVars()
	k.combinations = d.product
	for _, b := range k.binds {
		if d.finite[b.n.Var] {
			continue
		}
		pos := actionPosOf(k.bindOf(b.n))
		text := abbreviate(syntaxfmt.FormatActionExpr(k.bindOf(b.n)))
		switch n, capped := d.capped[b.n.Var]; {
		case capped:
			k.envCause(b.rule, pos, "the binding %s at %s binds one of %d values of %s, which with the values of the other variables make more than %d combinations",
				text, at(b.rule, pos), n, b.n.Var, maxCombinations)
		case !constant(b.n.Action):
			k.envCause(b.rule, pos, "the binding %s at %s binds a value that the input determines", text, at(b.rule, pos))
		}
		if !k.selfDependent(b, deps) {
			continue
		}
		if via, ok := k.reaches(b, false); ok {
			kind := CauseDivergingBinding
			if k.bindingDoubles(b) {
				kind = CauseSelfGrowingValue // the value grows, whatever the memo shares
			}
			k.cause(kind, ClassExp, 0, b.rule, pos, "%s: the binding %s at %s reads the earlier value of %s, and %s evaluates the binding again with the value it binds",
				degreeText(ClassExp, 0), text, at(b.rule, pos), b.n.Var, via)
		}
	}
}

// growingBindings returns the bindings that the growing-variable check reports: a binding of a
// string variable whose value joins the variable's own value at least twice, when the variable
// can hold a non-empty value there and the value reaches a later evaluation of the binding.
func (k *classifier) growingBindings() []GrowingBinding {
	var out []GrowingBinding
	for _, b := range k.binds {
		if !k.bindingDoubles(b) {
			continue
		}
		if _, ok := k.reaches(b, true); !ok || !k.canHoldNonEmpty(b) {
			continue
		}
		out = append(out, GrowingBinding{Rule: b.rule, Pos: actionPosOf(k.bindOf(b.n)), Var: b.n.Var, Text: syntaxfmt.FormatActionExpr(k.bindOf(b.n))})
	}
	return out
}

// bindingDoubles reports whether b binds a string variable to a value that joins the variable's
// own value at least twice, which can double its size at each evaluation.
func (k *classifier) bindingDoubles(b *binding) bool {
	v := b.n.Var
	if k.varType[v] != "string" {
		return false
	}
	n := 0
	for _, x := range k.joined(b.n.Action, nil) {
		if r, ok := x.(*core.VarRef); ok && r.Name == v {
			n++
		}
	}
	return n >= 2
}

// canHoldNonEmpty reports whether the variable of the binding can hold a non-empty value at it:
// its initial value is not empty, or a binding of a value that can be non-empty precedes it in
// its rule body, or in a rule that calls its rule, directly or indirectly, before the call.
func (k *classifier) canHoldNonEmpty(b *binding) bool {
	v := b.n.Var
	for _, d := range k.g.Vars() {
		if d.Name == v {
			if s, ok := d.Value.(*ast.StringLit); ok && s.Value != "" {
				return true
			}
		}
	}
	before := func(frames []seqFrame) bool {
		for _, f := range frames {
			for _, it := range f.seq.Items[:f.index] {
				if k.bindsNonEmpty(it, v) {
					return true
				}
			}
		}
		return false
	}
	if before(b.c.seqs) {
		return true
	}
	for _, s := range k.sites {
		if k.reach[s.caller] && k.reachable(s.callee)[b.rule] && before(s.seqs) {
			return true
		}
	}
	return false
}

// bindsNonEmpty reports whether n has a binding of v to a value that can be non-empty.
func (k *classifier) bindsNonEmpty(n core.Node, v string) bool {
	found := false
	walkNodes(n, func(x core.Node) {
		if bd, ok := x.(*core.BindNode); ok && bd.Var == v && k.canBeNonEmpty(bd.Action, v) {
			found = true
		}
	})
	return found
}

// canBeNonEmpty reports whether t can be a non-empty string when v is empty.
func (k *classifier) canBeNonEmpty(t core.ActionExpr, v string) bool {
	for _, x := range k.joined(t, nil) {
		switch x := x.(type) {
		case *core.Const:
			if s, ok := x.Value.(string); !ok || s != "" {
				return true
			}
		case *core.VarRef:
			if x.Name != v {
				return true
			}
		default:
			return true
		}
	}
	return false
}
