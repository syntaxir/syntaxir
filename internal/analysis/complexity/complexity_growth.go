package complexity

import (
	"maps"

	"syntaxir.dev/sxir/internal/ir/core"
)

// The growth of a fold accumulator. One step of a fold maps its accumulator A to the value of its
// lambda. growthShape bounds the size of that value, the size of its largest element and its
// number of elements by forms in the same three quantities of A, the sizes of the values the
// lambda reads from outside the fold, and the size of the element of the step. The forms make the
// step matrix of the fold, from which checkFoldGrowth decides how the accumulator can grow over
// the steps and what the steps cost (see Lemma 7 of spec/proofs/linear-cost.md).
//
// The size of a string is its number of characters; the size of a list, a tuple or a struct is
// one more than its number of elements plus the sizes of its elements, so that a list of N
// elements of total size T has size 1 + N + T.

// The variables of a monomial: the size, the largest element and the number of elements of the
// accumulator; and the size of the current element of a lambda inside the step (see sumOver).
const (
	varS = iota
	varM
	varN
	varE
	vars
)

// mono is a monomial: a product of powers of the variables, of n, the size of the input, and of
// Y, the size of the element of the step, whose sum over the steps is at most the size of the
// list. A value read from outside the fold has the power of n of its size degree (see
// complexity_sizes.go), so that the degrees hold whatever the sizes of the initial value, the list
// and those values.
type mono struct {
	x [vars]int8
	o int16 // the power of n
	y int8
}

var unitMono = mono{}

// one returns the monomial of variable v.
func one(v int) mono {
	var m mono
	m.x[v] = 1
	return m
}

func (m mono) mul(n mono) mono {
	for i := range m.x {
		m.x[i] += n.x[i]
	}
	m.o = int16(addDeg(int(m.o), int(n.o)))
	m.y += n.y
	return m
}

// accDegree returns the degree of m in the quantities of the accumulator and the current element.
func (m mono) accDegree() int { return int(m.x[varS] + m.x[varM] + m.x[varN] + m.x[varE]) }

// many is a coefficient that stands for any larger constant.
const many = 64

// lin is a polynomial with coefficients from 1 to many. The bounds on values are linear in the
// quantities of the accumulator; the bounds on costs need not be.
type lin map[mono]int8

func addCoef(a, b int8) int8 { return int8(min(int(a)+int(b), many)) }

func mulCoef(a, b int8) int8 { return int8(min(int(a)*int(b), many)) }

func (a lin) plus(b lin) lin {
	out := maps.Clone(a)
	if out == nil {
		out = lin{}
	}
	for m, c := range b {
		out[m] = addCoef(out[m], c)
	}
	return out
}

func (a lin) join(b lin) lin {
	out := maps.Clone(a)
	if out == nil {
		out = lin{}
	}
	for m, c := range b {
		out[m] = max(out[m], c)
	}
	return out
}

func (a lin) times(p lin) lin {
	out := lin{}
	for m, c := range a {
		for n, d := range p {
			k := m.mul(n)
			out[k] = addCoef(out[k], mulCoef(c, d))
		}
	}
	return out
}

// split returns the action expressions of a of degree 1 in v, divided by v, and the action expressions without v; ok is
// false when a has a higher power of v.
func (a lin) split(v int) (with, without lin, ok bool) {
	with, without = lin{}, lin{}
	for m, c := range a {
		switch m.x[v] {
		case 0:
			without[m] = c
		case 1:
			m.x[v] = 0
			with[m] = c
		default:
			return nil, nil, false
		}
	}
	return with, without, true
}

func (a lin) has(vs ...int) bool {
	for m := range a {
		for _, v := range vs {
			if m.x[v] != 0 {
				return true
			}
		}
	}
	return false
}

// fromAcc reports whether a depends on the accumulator.
func (a lin) fromAcc() bool { return a.has(varS, varM, varN) }

// linear reports whether every action expression of a has degree at most 1 in the accumulator and the current
// element.
func (a lin) linear() bool {
	for m := range a {
		if m.accDegree() > 1 {
			return false
		}
	}
	return true
}

// subst replaces the size of the current element with v.
func (a lin) subst(v lin) lin {
	out := lin{}
	for m, c := range a {
		k := int(m.x[varE])
		m.x[varE] = 0
		t := lin{m: c}
		for range k {
			t = t.times(v)
		}
		out = out.plus(t)
	}
	return out
}

// constLin returns the form of the constant c.
func constLin(c int) lin {
	if c <= 0 {
		return lin{}
	}
	return lin{unitMono: int8(min(c, many))}
}

var (
	outsideLin = lin{{o: 1}: 1}
	stepLin    = lin{{y: 1}: 1}
	manyLin    = lin{one(varS): many, one(varM): many, one(varN): many, unitMono: many, {o: 1}: many, {y: 1}: many}
)

// linearValue returns a when it is linear in the accumulator and the current element, and otherwise
// many copies of everything, as a bound on the value of a step must be linear in them.
func linearValue(a lin) lin {
	if !a.linear() {
		return manyLin
	}
	return a
}

// growthShape bounds a value: its size S, its number of elements N, and the shape of each of its
// elements, El, or nil when only the size of the value bounds an element.
type growthShape struct {
	S, N lin
	El   *growthShape
}

var manyShape = growthShape{S: manyLin, N: manyLin}

// sized returns the shape of a value of size s whose elements are bounded by s.
func sized(s lin) growthShape { return growthShape{S: s, N: s} }

// elem returns the shape of an element of x.
func (x growthShape) elem() growthShape {
	if x.El != nil {
		return *x.El
	}
	return sized(x.S)
}

// m returns the bound on the size of the largest element of x.
func (x growthShape) m() lin { return x.elem().S }

func (x growthShape) join(y growthShape) growthShape {
	j := growthShape{S: x.S.join(y.S), N: x.N.join(y.N)}
	if x.El != nil || y.El != nil {
		e := x.elem().join(y.elem())
		j.El = &e
	}
	return j
}

// subst replaces the size of the current element with v in every bound of x.
func (x growthShape) subst(v lin) growthShape {
	out := growthShape{S: x.S.subst(v), N: x.N.subst(v)}
	if x.El != nil {
		e := x.El.subst(v)
		out.El = &e
	}
	return out
}

// grows reports whether x depends on the accumulator or on the current element of a lambda.
func (x growthShape) grows() bool {
	return x.S.has(varS, varM, varN, varE) || x.N.has(varS, varM, varN, varE) || x.El != nil && x.El.grows()
}

// hasElem reports whether x depends on the current element of a lambda.
func (x growthShape) hasElem() bool {
	return x.S.has(varE) || x.N.has(varE) || x.El != nil && x.El.hasElem()
}

// accShape is the shape of the accumulator itself.
var accShape = func() growthShape {
	el := sized(lin{one(varM): 1})
	return growthShape{S: lin{one(varS): 1}, N: lin{one(varN): 1}, El: &el}
}()

// elemParam returns the shape of the parameter of a lambda over the elements of x: an element of
// size E, whose number of elements is the bound of the elements of x when that does not depend on
// the accumulator.
func elemParam(x growthShape) growthShape {
	p := sized(lin{one(varE): 1})
	if el := x.elem(); !el.N.fromAcc() && !el.N.has(varE) {
		p.N = el.N
	}
	return p
}

// sumOver bounds the sum, over the elements of the list x, of q, a bound for one element that may
// depend on the size E of the element. With the elements of sizes E_i, their number N and the size
// S of x, the sum of E_i is at most S - N, so q = a E + b sums to at most a S + (b - a) N for
// constants a and b; the sum of E_i^k times what does not depend on the element is at most S^k
// times it, and the sum of what does not depend on the element is N times it.
func sumOver(x growthShape, q lin) lin {
	out := lin{}
	a, b := q[one(varE)], q[unitMono]
	for m, c := range q {
		k := int(m.x[varE])
		m.x[varE] = 0
		t := lin{m: c}
		if k == 0 {
			if m == unitMono && b < many {
				if t[unitMono] = b - a; t[unitMono] <= 0 {
					continue
				}
			}
			out = out.plus(t.times(x.N))
			continue
		}
		for range k {
			t = t.times(x.S)
		}
		out = out.plus(t)
	}
	return out
}

// growthEnv maps the parameters of the lambdas around an action expression to their shapes.
type growthEnv map[string]growthShape

// readsGrowing reports whether t reads a parameter of env whose shape depends on the accumulator
// or on the current element, other than the parameters in shadow.
func readsGrowing(t core.ActionExpr, env growthEnv, shadow []string) bool {
	return readsParam(t, env, shadow, growthShape.grows)
}

// readsElem reports whether t reads a parameter of env whose shape depends on the current element
// of a lambda, other than the parameters in shadow. A lambda inside it has an element of its own,
// so the forms cannot follow such a read there.
func readsElem(t core.ActionExpr, env growthEnv, shadow []string) bool {
	return readsParam(t, env, shadow, growthShape.hasElem)
}

func readsParam(t core.ActionExpr, env growthEnv, shadow []string, pred func(growthShape) bool) bool {
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		name, _, ok := capRef(x)
		if !ok {
			return
		}
		for _, n := range shadow {
			if n == name {
				return
			}
		}
		if p, ok := env[name]; ok && pred(p) {
			found = true
		}
	})
	return found
}

// growthOf bounds the value of t in env, and the cost of evaluating it: the sizes of the values
// that its copying operations build, a string by its characters and a list by its elements, which
// it shares. An action expression whose value it does not follow, such as a block or a call of an action function,
// can be anything as large as many copies of what it reads, and cost as much.
func (k *classifier) growthOf(t core.ActionExpr, env growthEnv, tc actionCtx) (growthShape, lin) {
	var zero growthShape
	// A list, a tuple or a struct has one element for each of ts, and a size of one more than
	// their number plus their sizes.
	build := func(ts []core.ActionExpr) (growthShape, lin) {
		out := growthShape{S: constLin(len(ts) + 1), N: constLin(len(ts))}
		cost := constLin(len(ts))
		var el *growthShape
		for _, x := range ts {
			g, c := k.growthOf(x, env, tc)
			out.S, cost = out.S.plus(g.S), cost.plus(c)
			if el == nil {
				el = &g
			} else {
				j := el.join(g)
				el = &j
			}
		}
		out.El = el
		return out, cost
	}
	costOf := func(ts ...core.ActionExpr) lin {
		cost := lin{}
		for _, x := range ts {
			_, c := k.growthOf(x, env, tc)
			cost = cost.plus(c)
		}
		return cost
	}
	if name, _, ok := capRef(t); ok {
		if p, ok := env[name]; ok {
			return p, nil
		}
		if k.isInt(t, tc) {
			return zero, nil
		}
		// A value bound outside the fold, of the size that the classifier knows for it.
		return k.outsideShape(t, tc), nil
	}
	switch t := t.(type) {
	case nil:
		return zero, nil
	case *core.Const:
		if v, ok := t.Value.(string); ok {
			return sized(constLin(len(v))), nil
		}
		return zero, nil
	case *core.Unary:
		return zero, costOf(t.X)
	case *core.VarRef:
		if k.isInt(t, tc) {
			return zero, nil
		}
		return k.varShape(t.Name, tc), nil
	case *core.Cast:
		g, c := k.growthOf(t.X, env, tc)
		if castVisitsOn {
			// The cast examines the elements of a list, and those of the lists inside the value.
			switch k.castElems(t) {
			case listElems:
				c = c.plus(g.N)
			case nestedElems:
				c = c.plus(g.S)
			}
		}
		return g, c
	case *core.Member:
		// A field or a part of the value, at most the value.
		g, c := k.growthOf(t.X, env, tc)
		return sized(g.S), c
	case *core.Tuple:
		return build(t.Elems)
	case *core.Convert:
		if convertSizeOn {
			// A conversion keeps the content of the node.
			return k.growthOf(t.X, env, tc)
		}
		return build([]core.ActionExpr{t.X})
	case *core.New:
		ts := make([]core.ActionExpr, 0, len(t.Fields))
		for _, f := range t.Fields {
			ts = append(ts, f.Value)
		}
		return build(ts)
	case *core.Binary:
		switch {
		case compareOps[t.Op] && !k.isInt(t.L, tc) && !k.isInt(t.R, tc):
			// A comparison examines its operands.
			l, lc := k.growthOf(t.L, env, tc)
			r, rc := k.growthOf(t.R, env, tc)
			return zero, lc.plus(rc).plus(l.S).plus(r.S)
		case scalarOps[t.Op] || t.Op == "+" && (k.isInt(t.L, tc) || k.isInt(t.R, tc)) || t.Op != "+" && t.Op != "[]":
			return zero, costOf(t.L, t.R)
		case t.Op == "+":
			l, lc := k.growthOf(t.L, env, tc)
			r, rc := k.growthOf(t.R, env, tc)
			s := l.S.plus(r.S)
			return sized(s), lc.plus(rc).plus(s)
		default:
			// An element taken by an index, which is an int and adds nothing to its size. Where the
			// view can reshape the value, the element of the grammar as written can be a whole
			// component of it instead, which only the size of the whole value bounds.
			l, lc := k.growthOf(t.L, env, tc)
			if reshapedIndexOn && k.reshapedValue(t.L, tc) {
				return sized(l.S), lc.plus(costOf(t.R))
			}
			return l.elem(), lc.plus(costOf(t.R))
		}
	case *core.Builtin:
		switch t.Func {
		case "len":
			// len examines all of a string value.
			cost := lin{}
			for _, a := range t.Args {
				g, c := k.growthOf(a, env, tc)
				cost = cost.plus(c)
				if k.mayBeString(a) {
					cost = cost.plus(g.S)
				}
			}
			return zero, cost
		case "text":
			if len(t.Args) == 1 {
				// The text of a capture of the rule is a range of the input, whatever its value.
				if name, param, ok := capRef(t.Args[0]); ok && !param {
					if _, inEnv := env[name]; !inEnv {
						return sized(outsideLin), outsideLin
					}
				}
				g, c := k.growthOf(t.Args[0], env, tc)
				return sized(g.S), c.plus(g.S)
			}
		case "list":
			return build(t.Args)
		case "concat":
			// Concatenating lists of sizes S_i gives at most their sum.
			out := growthShape{S: constLin(1), N: lin{}}
			if len(t.Args) > 0 {
				out.S = lin{}
			}
			cost := lin{}
			var el *growthShape
			for _, a := range t.Args {
				g, c := k.growthOf(a, env, tc)
				out.S, out.N, cost = out.S.plus(g.S), out.N.plus(g.N), cost.plus(c)
				e := g.elem()
				if el != nil {
					e = el.join(e)
				}
				el = &e
			}
			out.El = el
			return out, cost.plus(out.N)
		case "filter":
			if lam, ok := lambdaArg(t, 1); ok {
				return k.filterGrowth(t.Args[0], lam, env, tc)
			}
		case "map":
			if lam, ok := lambdaArg(t, 1); ok {
				return k.mapGrowth(t.Args[0], lam, env, tc)
			}
		case "foldl", "foldr":
			if lam, ok := lambdaArg(t, 2); ok {
				return k.foldGrowth(t.Args[0], t.Args[1], lam, env, tc)
			}
		}
	}
	return k.unfollowedGrowth(t, env, tc)
}

// unfollowedGrowth bounds the value of t in env, and the cost of evaluating it, without following
// how t builds it: what t reads from outside the fold and from the element of the step bounds its
// value. A nil t stands for an action expression that reads nothing.
func (k *classifier) unfollowedGrowth(t core.ActionExpr, env growthEnv, tc actionCtx) (growthShape, lin) {
	if readsGrowing(t, env, nil) {
		return manyShape, manyLin
	}
	s := constLin(many).plus(k.readsOutside(t, env, tc).times(constLin(many))).plus(stepLin.times(constLin(many)))
	return sized(s), s
}

// readsOutside returns the form of the largest size of a value that t reads from outside env: n
// to the largest size degree of those values, and at least n.
func (k *classifier) readsOutside(t core.ActionExpr, env growthEnv, tc actionCtx) lin {
	d := 1
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if v, ok := x.(*core.VarRef); ok {
			d = max(d, degOf(k.varShape(v.Name, tc).S))
		}
		if name, param, ok := capRef(x); ok {
			_, inEnv := env[name]
			_, isParam := tc.params[name]
			// A parameter of a lambda inside t is bound to the elements of a list that t reads.
			if !inEnv && (!param || isParam) {
				d = max(d, degOf(k.outsideShape(x, tc).S))
			}
		}
	})
	return lin{{o: int16(d)}: 1}
}

// lambdaEnv returns env with the parameters of lam bound to the elements of x.
func lambdaEnv(env growthEnv, lam *core.Lambda, x growthShape) growthEnv {
	inner := maps.Clone(env)
	if inner == nil {
		inner = growthEnv{}
	}
	for _, n := range lam.Params {
		inner[n] = elemParam(x)
	}
	return inner
}

// filterGrowth bounds filter(list, lam): at most the list, since it can keep every element.
func (k *classifier) filterGrowth(list core.ActionExpr, lam *core.Lambda, env growthEnv, tc actionCtx) (growthShape, lin) {
	x, xc := k.growthOf(list, env, tc)
	if readsElem(lam.Body, env, lam.Params) {
		return manyShape, manyLin
	}
	_, bc := k.growthOf(lam.Body, lambdaEnv(env, lam, x), tc)
	return x, xc.plus(sumOver(x, bc)).plus(x.N)
}

// mapGrowth bounds map(list, lam): an element for each element of the list, each the value of
// the lambda, so a size of one plus the sum over the elements of one more than that value.
func (k *classifier) mapGrowth(list core.ActionExpr, lam *core.Lambda, env growthEnv, tc actionCtx) (growthShape, lin) {
	x, xc := k.growthOf(list, env, tc)
	if readsElem(lam.Body, env, lam.Params) {
		// The lambda reads a value from outside it once for each element.
		return manyShape, manyLin
	}
	b, bc := k.growthOf(lam.Body, lambdaEnv(env, lam, x), tc)
	el := b.subst(x.m())
	return growthShape{
		S:  linearValue(constLin(1).plus(sumOver(x, b.S.plus(constLin(1))))),
		N:  x.N,
		El: &el,
	}, xc.plus(sumOver(x, bc)).plus(x.N)
}

// foldGrowth bounds a fold with the initial value init over list inside the lambda of another
// fold. Its value is that of its last step, or the initial value, when its lambda does not read
// its own accumulator, and the initial value joined with the value that each step adds when the
// lambda joins its accumulator once with a value that does not read it. Any other use of its own
// accumulator can double it. Its cost includes the copies of its own accumulator that its steps
// make, once for each element of its list.
func (k *classifier) foldGrowth(initAction, list core.ActionExpr, lam *core.Lambda, env growthEnv, tc actionCtx) (growthShape, lin) {
	init, ic := k.growthOf(initAction, env, tc)
	x, xc := k.growthOf(list, env, tc)
	cost := ic.plus(xc)
	if readsElem(lam.Body, env, lam.Params) {
		return manyShape, manyLin
	}
	if len(lam.Params) == 0 {
		return init, cost
	}
	inner := lambdaEnv(env, lam, x)
	inner[lam.Params[0]] = growthShape{}
	s := lam.Params[0]
	if !readsName(lam.Body, s) {
		b, bc := k.growthOf(lam.Body, inner, tc)
		return init.join(b.subst(x.m())), cost.plus(sumOver(x, bc))
	}
	rest, isConcat, ok := k.joinsOnce(lam.Body, s)
	if !ok {
		if init.grows() || x.grows() {
			return manyShape, manyLin
		}
		// A fold of another form over values from outside: its own step matrix bounds it. One
		// that reads the parameters of the lambdas around it counts as many copies of what it
		// reads.
		if readsGrowing(lam.Body, env, lam.Params) {
			return manyShape, manyLin
		}
		any := func(growthShape) bool { return true }
		if readsParam(initAction, env, nil, any) || readsParam(list, env, nil, any) || readsParam(lam.Body, env, lam.Params, any) {
			return k.unfollowedGrowth(nil, env, tc)
		}
		exp, deg, cd, ok := k.foldDegrees(&core.Builtin{Func: "foldl", Args: []core.ActionExpr{initAction, list, lam}}, lam, tc)
		if !ok {
			return k.unfollowedGrowth(nil, env, tc)
		}
		if exp {
			return unknownShape, lin{{o: unknownDeg}: many}
		}
		return degShape(deg), cost.plus(lin{{o: int16(cd)}: many})
	}
	var q growthShape
	var qc lin
	if isConcat {
		q, qc = k.growthOf(&core.Builtin{Func: "concat", Args: rest}, inner, tc)
	} else {
		q = growthShape{S: lin{}}
		qc = lin{}
		for _, r := range rest {
			g, c := k.growthOf(r, inner, tc)
			q.S, qc = q.S.plus(g.S), qc.plus(c)
		}
		q.N = q.S
	}
	// Each step copies the accumulator, at most the value of the fold, once for each element.
	cost = cost.plus(sumOver(x, qc))
	if !isConcat {
		s := init.S.plus(sumOver(x, q.S))
		return sized(linearValue(s)), cost.plus(x.N.times(s))
	}
	// Joining a list to the accumulator adds its size less one.
	add := q.S
	if c := add[unitMono]; c > 0 && c < many {
		add = maps.Clone(add)
		if c == 1 {
			delete(add, unitMono)
		} else {
			add[unitMono] = c - 1
		}
	}
	el := init.elem().join(q.elem().subst(x.m()))
	n := init.N.plus(sumOver(x, q.N))
	return growthShape{
		S:  linearValue(init.S.plus(sumOver(x, add))),
		N:  linearValue(n),
		El: &el,
	}, cost.plus(x.N.times(n))
}

// joinsOnce matches a lambda body that joins the accumulator s once with other values, which do
// not read it: concat with s as one argument, or a join of strings with + with s as one operand. It
// returns the other values and whether the join is concat.
func (k *classifier) joinsOnce(body core.ActionExpr, s string) (rest []core.ActionExpr, isConcat, ok bool) {
	var parts []core.ActionExpr
	switch b := body.(type) {
	case *core.Builtin:
		if b.Func != "concat" {
			return nil, false, false
		}
		parts, isConcat = b.Args, true
	case *core.Binary:
		if b.Op != "+" {
			return nil, false, false
		}
		parts = k.joined(b, nil)
	default:
		return nil, false, false
	}
	found := false
	for _, p := range parts {
		if name, _, isRef := capRef(p); isRef && name == s && !found {
			found = true
			continue
		}
		if readsName(p, s) {
			return nil, false, false
		}
		rest = append(rest, p)
	}
	return rest, isConcat, found
}

// readsName reports whether t reads the capture or parameter name.
func readsName(t core.ActionExpr, name string) bool {
	found := false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		if n, _, ok := capRef(x); ok && n == name {
			found = true
		}
	})
	return found
}

// lambdaArg returns argument i of call when it is a lambda.
func lambdaArg(call *core.Builtin, i int) (*core.Lambda, bool) {
	if len(call.Args) <= i {
		return nil, false
	}
	lam, ok := call.Args[i].(*core.Lambda)
	return lam, ok
}

// stepForms returns the step matrix of the fold call with lambda lam, as forms that bound the
// size, the largest element and the number of elements of the value of the lambda, and the form
// that bounds the cost of one step. ok is false when the accumulator is an int or the lambda has
// no parameter.
func (k *classifier) stepForms(call *core.Builtin, lam *core.Lambda, tc actionCtx) (rows [3]lin, cost lin, ok bool) {
	if len(lam.Params) == 0 || len(call.Args) > 0 && k.isInt(call.Args[0], tc) {
		return rows, nil, false
	}
	params := maps.Clone(tc.params)
	if params == nil {
		params = map[string]param{}
	}
	for j, n := range lam.Params {
		params[n] = param{acc: j == 0}
	}
	tc.params, tc.lambda = params, true
	env := growthEnv{lam.Params[0]: accShape}
	step := sized(stepLin)
	step.El = &growthShape{S: stepLin, N: stepLin}
	for _, n := range lam.Params[1:] {
		env[n] = step
	}
	v, cost := k.growthOf(lam.Body, env, tc)
	rows = [3]lin{v.S, v.m(), v.N}
	for i, r := range rows {
		if r.has(varE) {
			rows[i] = manyLin
		}
	}
	if cost.has(varE) {
		cost = manyLin
	}
	return rows, cost, true
}

// accVar returns the quantity of the accumulator that the monomial m of a linear form reads, or
// -1 for a monomial in O and Y only.
func accVar(m mono) int {
	for v := range varE {
		if m.x[v] != 0 {
			return v
		}
	}
	return -1
}

// listDeg holds the degrees in the size of the input of the number of elements, the size and the
// size of the largest element of the list of a fold.
type listDeg struct{ n, s, m int }

// steps returns the degree of the sum over the steps of Y to the power y: the number of steps for
// y = 0, and otherwise the smaller of the y-th power of the sum of the sizes of the elements and
// the number of steps times the y-th power of the largest element.
func (l listDeg) steps(y int) int {
	if y == 0 {
		return l.n
	}
	return min(addDeg(y*l.s, 0), addDeg(l.n, y*l.m))
}

// growthOrder decides how the quantities of an accumulator can grow over the steps of a fold whose
// step has the linear forms rows, over a list of degrees l from an initial value of degrees init.
// It reports exp when some cycle of the graph of the quantities, with an edge for each monomial
// that reads one, has a coefficient other than 1 or a factor of n or Y, or when two cycles share a
// quantity. Otherwise deg[i] is the degree in the size of the input of the bound on quantity i
// over all steps (see Lemma 7).
func growthOrder(rows [3]lin, l listDeg, init [3]int) (exp bool, deg [3]int) {
	var reach [3][3]bool
	for i, r := range rows {
		for m := range r {
			if v := accVar(m); v >= 0 {
				reach[i][v] = true
			}
		}
	}
	for m := range 3 {
		for i := range 3 {
			for j := range 3 {
				reach[i][j] = reach[i][j] || reach[i][m] && reach[m][j]
			}
		}
	}
	scc := func(i, j int) bool { return i == j || reach[i][j] && reach[j][i] }
	cyclic := [3]bool{}
	for i, r := range rows {
		if !reach[i][i] {
			continue
		}
		cyclic[i] = true
		// Inside its component, i depends on exactly one quantity, with coefficient 1.
		edges := 0
		for m, c := range r {
			if v := accVar(m); v >= 0 && scc(i, v) {
				edges++
				if c != 1 || m.o != 0 || m.y != 0 {
					return true, deg
				}
			}
		}
		if edges != 1 {
			return true, deg
		}
	}
	// A quantity on no cycle is bounded at each step by what it reads; one on a cycle adds what
	// it reads from outside its cycle on every step, which the sum over the steps raises by the
	// degree of the number of steps, or of the sum of the powers of Y. Both start from the
	// initial value.
	for range 4 {
		for i, r := range rows {
			d := init[i]
			for m := range r {
				base := 0
				if v := accVar(m); v >= 0 {
					if scc(i, v) {
						continue
					}
					base = deg[v]
				}
				if cyclic[i] {
					d = max(d, addDeg(base+int(m.o), l.steps(int(m.y))))
				} else {
					d = max(d, addDeg(base+int(m.o), int(m.y)*l.m))
				}
			}
			deg[i] = d
		}
		for i := range 3 {
			for j := range 3 {
				if scc(i, j) {
					deg[i] = max(deg[i], deg[j])
				}
			}
		}
	}
	return false, deg
}

// stepsCost returns the degree in the size of the input of the cost of all the steps of a fold
// over a list of degrees l whose step costs cost, with the quantities of the accumulator of
// degrees deg: an action expression costs the product of its quantities on each step, which the sum over the
// steps raises by the degree of the number of steps, or of the sum of the powers of Y.
func stepsCost(cost lin, deg [3]int, l listDeg) int {
	d := 0
	for m := range cost {
		base := int(m.o)
		for v := range varE {
			base = addDeg(base, int(m.x[v])*deg[v])
		}
		d = max(d, addDeg(base, l.steps(int(m.y))))
	}
	return d
}

// foldDegrees returns the growth of the accumulator of the fold call with lambda lam, as
// growthOrder decides it from the step matrix, the degrees of the list and those of the initial
// value, and the degree of the cost of all its steps. ok is false when the accumulator is an int
// or the lambda has no parameter.
func (k *classifier) foldDegrees(call *core.Builtin, lam *core.Lambda, tc actionCtx) (exp bool, deg [3]int, cost int, ok bool) {
	rows, c, ok := k.stepForms(call, lam, tc)
	if !ok || len(call.Args) < 2 {
		return false, deg, 0, false
	}
	init := shapeDegs(k.valueShape(call.Args[0], tc))
	ld := shapeDegs(k.valueShape(call.Args[1], tc))
	// The size of a list is at least its number of elements.
	n := k.foldSteps(call, tc)
	l := listDeg{n: n, s: max(ld[0], n), m: ld[1]}
	exp, deg = growthOrder(rows, l, init)
	if exp {
		return true, deg, 0, true
	}
	return false, deg, stepsCost(c, deg, l), true
}

// doubles reports whether the accumulator of the fold call with lambda lam can grow
// exponentially with the number of steps.
func (k *classifier) doubles(call *core.Builtin, lam *core.Lambda, tc actionCtx) bool {
	rows, _, ok := k.stepForms(call, lam, tc)
	if !ok {
		return false
	}
	exp, _ := growthOrder(rows, listDeg{1, 1, 1}, [3]int{})
	return exp
}

// foldRunsOn makes the check of a fold add the evaluations of the lambdas around it to the cost of
// its steps whatever that cost, as condition 4 requires. It is on by default; the variable is a test
// hook, whose off setting is the classifier that added them only to steps costing a polynomial of
// degree 3 or more, and checked no fold with an int accumulator, which classified a fold that
// takes a constant step over the input once for each element of another list as Linear.
var foldRunsOn = true

// checkFoldGrowth reports a fold whose accumulator can grow exponentially with its steps, though no
// single copying operation copies it twice, as by duplicating the elements of a list and joining
// them, and a fold over a list that is not bounded whose steps cost a polynomial of degree 2 or
// more in all, times the evaluations of the lambdas around it. Every step costs at least a
// constant, so the steps of a fold with an int accumulator cost at least their number.
func (k *classifier) checkFoldGrowth(call *core.Builtin, lam *core.Lambda, tc actionCtx) {
	exp, _, d, ok := k.foldDegrees(call, lam, tc)
	if !ok && !foldRunsOn {
		return
	}
	pos := k.actionPos(call)
	if exp {
		k.cause(CauseSelfGrowingValue, ClassExp, 0, tc.rule, pos, "%s: the value of the lambda of %s at %s can hold its accumulator %s more than once, which can double it on each step",
			degreeText(ClassExp, 0), k.showAction(call), at(tc.rule, pos), lam.Params[0])
		return
	}
	if len(call.Args) < 2 || k.sizeOf(call.Args[1], tc, listSize).bounded() {
		return
	}
	// The fold runs once for each evaluation of the lambdas around it.
	runs := k.foldRuns(call.Args[1], tc)
	if !ok || foldStepFloorOn && runs > 0 {
		// Each step costs a constant, beyond the copies in the lambda. The degrees say nothing of a
		// fold with an int accumulator (!ok), and only what the lambda copies of any other; the
		// walk of the body of the lambda checks the copies, and foldVisits the steps of a fold that
		// no lambda repeats.
		d = max(d, k.foldSteps(call, tc))
	}
	if foldRunsOn {
		// A cost of degree 2 in a fold that no lambda repeats is reported by the copies that make
		// it, as the copy of the accumulator on each step.
		if runs == 0 && d < 3 || addDeg(d, runs) < 2 {
			return
		}
	} else if d < 3 {
		return
	}
	steps := d
	d = addDeg(d, runs)
	if d >= unknownDeg {
		k.reason(tc.rule, pos, "the steps of %s at %s build values from a value whose size the classifier does not bound",
			k.showAction(call), at(tc.rule, pos))
		return
	}
	what := "build values that grow with the steps, the input and its accumulator " + lam.Params[0]
	if steps < 3 {
		what = "run once for each evaluation of the lambdas around it"
	}
	k.cause(CauseSelfGrowingValue, ClassPoly, d, tc.rule, pos, "%s: the steps of %s at %s %s",
		degreeText(ClassPoly, d), k.showAction(call), at(tc.rule, pos), what)
}

// foldSteps returns the degree of the number of steps of the fold call, the number of elements of
// its list: the degree of the shape of the list, and at least 1 when the classifier does not bound
// the list by a constant, unless the list is built from fold accumulators alone. The shape of an
// accumulator is the bound of the step matrix of its fold over all its steps, and the step matrix
// bounds the action expressions that read it by the same forms, so a fold over an accumulator that
// keeps a constant number of elements takes a constant number of steps.
func (k *classifier) foldSteps(call *core.Builtin, tc actionCtx) int {
	n := shapeDegs(k.valueShape(call.Args[1], tc))[2]
	if !k.sizeOf(call.Args[1], tc, listSize).bounded() && !readsOnlyAccumulators(call.Args[1], tc) {
		n = max(1, n)
	}
	return n
}

// readsOnlyAccumulators reports whether t reads a fold accumulator of tc and nothing else but the
// parameters of the lambdas inside it.
func readsOnlyAccumulators(t core.ActionExpr, tc actionCtx) bool {
	inner := map[string]bool{}
	only, acc := true, false
	core.WalkActionExpr(t, func(x core.ActionExpr) {
		switch x := x.(type) {
		case *core.Lambda:
			for _, p := range x.Params {
				inner[p] = true
			}
		case *core.VarRef:
			only = false
		}
		name, param, ok := capRef(x)
		if !ok {
			return
		}
		if p, isParam := tc.params[name]; isParam && (param || tc.lambda) && p.acc {
			acc = true
		} else if !param || !inner[name] {
			only = false
		}
	})
	return only && acc
}
