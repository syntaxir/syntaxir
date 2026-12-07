package complexity

import (
	"maps"
	"math"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
)

// The units of the values that actions, predicates and bindings build and of the operations on
// values that they make (Compute Units in spec/runtime/parsing.md): 1 for each element of a list and
// each byte of a string that an operation builds, 1 for each element that map, filter, foldl and
// foldr visit, the bytes of the shorter operand of a comparison of strings, the bytes of a string
// whose len is taken, and in a grammar with #stream the length of each text. Everything else that an
// action does counts nothing.
//
// The derivation bounds these units by Lemma 6 of the linear-cost proof. For an evaluation of an
// operation, ρ is one more than the read input, the own spans of the evaluations that the operation
// reads, plus the iterations of their repetitions. The analysis gives each value a size, and each
// operation a cost, of the form c + Σ_d a_d·ρ_d: ρ_d is ρ over the evaluations that a chain of at most
// d calls on the recursion of the rule reaches, so that ρ_0 is that of the evaluation itself. A value
// whose size has no such bound is unbounded, and an operation whose cost reads an unbounded size
// leaves the budget absent.
//
// An operation is a scanning source over its read input (Lemma 6), so the derivation counts it as the
// body of a repetition at its place: the terms of ρ_d count once for each evaluation of the operation
// and, for it and each of the d evaluations around it that read the same input, the activations of
// a scanning source, budgetSourceActivations for each position and budgetSourceRestarts for each
// evaluation. m evaluations at one position of an operation of cost c + Σ_d a_d·ρ_d at its place
// count c·m + Σ_d a_d·(m + (d + 1)·(budgetSourceActivations + budgetSourceRestarts·m))
// (valueCost.units).

// sizeTerm is a size or a cost: c + Σ_d rho[d]·ρ_d + Σ_p par[p]·p, where p are the sizes of the
// parameters of the lambdas that enclose the expression (paramSize). inf marks a size with no bound.
type sizeTerm struct {
	c   uint64
	rho []uint64
	par map[paramSize]uint64
	inf bool
}

// paramSize is a size of a parameter of a lambda: the quantity at path of the value of its parameter
// idx. A path is a sequence of steps "E" (the elements of a list, summed) and "F:name" (a field),
// followed by "N" (the number of elements) or "T" (the bytes of its text or string).
type paramSize struct {
	lam  *core.Lambda
	idx  int
	path string
}

var unbounded = sizeTerm{inf: true}

func constSize(c uint64) sizeTerm { return sizeTerm{c: c} }

func rhoSize(d int, a uint64) sizeTerm {
	t := sizeTerm{rho: make([]uint64, d+1)}
	t.rho[d] = a
	return t
}

func (t sizeTerm) isConst() bool {
	if t.inf || len(t.par) > 0 {
		return false
	}
	for _, a := range t.rho {
		if a != 0 {
			return false
		}
	}
	return true
}

// bounded reports whether t has no term in ρ nor in a parameter.
func (t sizeTerm) hasRho() bool {
	for _, a := range t.rho {
		if a != 0 {
			return true
		}
	}
	return false
}

func satAdd(a, b uint64) (uint64, bool) {
	if a > math.MaxUint64-b {
		return math.MaxUint64, false
	}
	return a + b, true
}

func satMul(a, b uint64) (uint64, bool) {
	if a != 0 && b > math.MaxUint64/a {
		return math.MaxUint64, false
	}
	return a * b, true
}

func addSize(a, b sizeTerm) sizeTerm {
	if a.inf || b.inf {
		return unbounded
	}
	var ok bool
	out := sizeTerm{}
	if out.c, ok = satAdd(a.c, b.c); !ok {
		return unbounded
	}
	out.rho = make([]uint64, max(len(a.rho), len(b.rho)))
	for i := range out.rho {
		var x, y uint64
		if i < len(a.rho) {
			x = a.rho[i]
		}
		if i < len(b.rho) {
			y = b.rho[i]
		}
		if out.rho[i], ok = satAdd(x, y); !ok {
			return unbounded
		}
	}
	if len(a.par)+len(b.par) > 0 {
		out.par = maps.Clone(a.par)
		if out.par == nil {
			out.par = map[paramSize]uint64{}
		}
		for p, v := range b.par {
			if out.par[p], ok = satAdd(out.par[p], v); !ok {
				return unbounded
			}
		}
	}
	return out
}

// joinSize is a size at least both a and b.
func joinSize(a, b sizeTerm) sizeTerm {
	if a.inf || b.inf {
		return unbounded
	}
	out := sizeTerm{c: max(a.c, b.c), rho: make([]uint64, max(len(a.rho), len(b.rho)))}
	for i := range out.rho {
		if i < len(a.rho) {
			out.rho[i] = a.rho[i]
		}
		if i < len(b.rho) {
			out.rho[i] = max(out.rho[i], b.rho[i])
		}
	}
	if len(a.par)+len(b.par) > 0 {
		out.par = maps.Clone(a.par)
		if out.par == nil {
			out.par = map[paramSize]uint64{}
		}
		for p, v := range b.par {
			out.par[p] = max(out.par[p], v)
		}
	}
	return out
}

func scaleSize(t sizeTerm, k uint64) sizeTerm {
	if t.inf {
		if k == 0 {
			return sizeTerm{}
		}
		return unbounded
	}
	var ok bool
	out := sizeTerm{rho: make([]uint64, len(t.rho))}
	if out.c, ok = satMul(t.c, k); !ok {
		return unbounded
	}
	for i, a := range t.rho {
		if out.rho[i], ok = satMul(a, k); !ok {
			return unbounded
		}
	}
	if len(t.par) > 0 {
		out.par = map[paramSize]uint64{}
		for p, v := range t.par {
			if out.par[p], ok = satMul(v, k); !ok {
				return unbounded
			}
		}
	}
	return out
}

// mulSize is a size at least a·b: a product of two sizes that are not constants is no size of the
// form, which the class Linear excludes (Lemma 6, size degrees), and is unbounded.
func mulSize(a, b sizeTerm) sizeTerm {
	switch {
	case a.isConst():
		return scaleSize(b, a.c)
	case b.isConst():
		return scaleSize(a, b.c)
	}
	return unbounded
}

// minSize is a size at most both a and b and at least one of them: the constant one if either is.
func minSize(a, b sizeTerm) sizeTerm {
	switch {
	case a.isConst() && b.isConst():
		return constSize(min(a.c, b.c))
	case a.isConst():
		return a
	case b.isConst():
		return b
	case a.inf:
		return b
	}
	return a
}

// mapRho returns t with each term in ρ_d replaced by f(d).
func mapRho(t sizeTerm, f func(d int) sizeTerm) sizeTerm {
	if t.inf {
		return t
	}
	out := sizeTerm{c: t.c, par: t.par}
	for d, a := range t.rho {
		if a != 0 {
			out = addSize(out, scaleSize(f(d), a))
		}
	}
	return out
}

// shape is what the analysis knows of a value: the number of its elements, if it is a list or a
// tuple, the bytes of its string or of the text of its range, and the summed shape of its elements
// and the shapes of its fields. A nil part is empty: no elements, no bytes. top marks a value of which
// nothing is known, whose every size is unbounded unless its type is a scalar. sym marks the value of a
// lambda parameter, whose parts are its sizes (paramSize).
type shape struct {
	N, T   sizeTerm
	el     *shape
	fields map[string]*shape
	top    bool
	sym    *paramSize // the parameter and the path to this value, which has no final "N" or "T"
}

var topShape = &shape{top: true, N: unbounded, T: unbounded}

func (s *shape) sizeN() sizeTerm {
	switch {
	case s == nil:
		return sizeTerm{}
	case s.top:
		return unbounded
	case s.sym != nil:
		return s.symSize("N")
	}
	return s.N
}

func (s *shape) sizeT() sizeTerm {
	switch {
	case s == nil:
		return sizeTerm{}
	case s.top:
		return unbounded
	case s.sym != nil:
		return s.symSize("T")
	}
	return s.T
}

// symMaxPath bounds the paths of the sizes of a parameter, beyond which a part is unknown.
const symMaxPath = 6

func (s *shape) symSize(last string) sizeTerm {
	p := *s.sym
	p.path = joinPath(p.path, last)
	return sizeTerm{par: map[paramSize]uint64{p: 1}}
}

func joinPath(path, step string) string {
	if path == "" {
		return step
	}
	return path + "." + step
}

func (s *shape) symPart(step string) *shape {
	p := *s.sym
	p.path = joinPath(p.path, step)
	if strings.Count(p.path, ".") >= symMaxPath {
		return topShape
	}
	return &shape{sym: &p}
}

func (s *shape) elem() *shape {
	switch {
	case s == nil:
		return nil
	case s.top:
		return topShape
	case s.sym != nil:
		return s.symPart("E")
	}
	return s.el
}

func (s *shape) field(name string) *shape {
	switch {
	case s == nil, s.top:
		return topShape
	case s.sym != nil:
		return s.symPart("F:" + name)
	}
	// A struct that the analysis built holds every field of its type; a field that a shape does
	// not hold is not known to be empty.
	if f, ok := s.fields[name]; ok {
		return f
	}
	return topShape
}

// joinShape is a shape at least both a and b.
func joinShape(a, b *shape) *shape {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case a.top || b.top:
		return topShape
	case a.sym != nil || b.sym != nil:
		if a.sym != nil && b.sym != nil && *a.sym == *b.sym {
			return a
		}
		return materialize(a, b)
	}
	out := &shape{N: joinSize(a.N, b.N), T: joinSize(a.T, b.T), el: joinShape(a.el, b.el)}
	for name := range a.fields {
		out.setField(name, joinShape(a.field(name), b.field(name)))
	}
	for name := range b.fields {
		if _, ok := a.fields[name]; !ok {
			out.setField(name, topShape)
		}
	}
	return out
}

// materialize joins a and b where one is a parameter: the parts are joined as sizes, to the depth of
// the parts that the other has.
func materialize(a, b *shape) *shape {
	out := &shape{N: joinSize(a.sizeN(), b.sizeN()), T: joinSize(a.sizeT(), b.sizeT())}
	concrete := a
	if a.sym != nil {
		concrete = b
	}
	if concrete.sym != nil {
		return topShape
	}
	if concrete.el != nil {
		out.el = joinShape(a.elem(), b.elem())
	}
	for name := range concrete.fields {
		out.setField(name, joinShape(a.field(name), b.field(name)))
	}
	return out
}

func (s *shape) setField(name string, f *shape) {
	if s.fields == nil {
		s.fields = map[string]*shape{}
	}
	s.fields[name] = f
}

// mapShape applies f to every size of s; a parameter is kept as it is.
func mapShape(s *shape, f func(sizeTerm) sizeTerm) *shape {
	if s == nil || s.top || s.sym != nil {
		return s
	}
	out := &shape{N: f(s.N), T: f(s.T), el: mapShape(s.el, f)}
	for name, x := range s.fields {
		out.setField(name, mapShape(x, f))
	}
	return out
}

// valueCost is the cost of an operation or an expression, and its validity.
type valueCost struct{ sizeTerm }

// units returns the units at the place of the operation as a count of its evaluations at one
// position, by the counting of ρ above, and false if the cost has no bound.
func (v valueCost) units() (budgetCount, bool) {
	if v.inf || len(v.par) > 0 {
		return budgetCount{}, false
	}
	var s sat
	total := budgetCount{0, v.c}
	for d, a := range v.rho {
		reads := s.plus(once, s.scale(uint64(d+1), budgetActivations))
		total = s.plus(total, s.scale(a, reads))
	}
	return total, !s.over
}

// valueAnalysis computes the shapes of the values of rules and the costs of action expressions over
// the module of the grammar.
type valueAnalysis struct {
	k      *classifier
	stream bool
	rules  map[string]*shape
	active map[string]bool
	// spans are the bytes of the matches of the rules, in the ρ of their evaluations.
	spans      map[string]sizeTerm
	spanActive map[string]bool
	parents    map[core.Node][]core.Node // the ancestors of each node of a rule body, root first
	owner      map[core.Node]*core.Rule  // the rule whose body holds the node
	lineOf     map[core.Node]*core.OpLine
}

func (k *classifier) values() *valueAnalysis {
	if k.budgetValues != nil {
		return k.budgetValues
	}
	v := &valueAnalysis{k: k, rules: map[string]*shape{}, active: map[string]bool{}, spans: map[string]sizeTerm{},
		spanActive: map[string]bool{}, parents: map[core.Node][]core.Node{},
		owner: map[core.Node]*core.Rule{}, lineOf: map[core.Node]*core.OpLine{}}
	for _, r := range k.facts.source.Module.Rules {
		if r == nil {
			continue
		}
		v.index(r, r.Body, nil, nil)
		if k.reach[r.Name] {
			core.Walk(r.Body, func(n core.Node) {
				if _, ok := n.(*core.Stream); ok {
					v.stream = true
				}
			})
		}
	}
	k.budgetValues = v
	return v
}

// index records the ancestors of each node of the body n of r.
func (v *valueAnalysis) index(r *core.Rule, n core.Node, path []core.Node, line *core.OpLine) {
	if n == nil {
		return
	}
	v.parents[n] = path
	v.owner[n] = r
	if line != nil {
		v.lineOf[n] = line
	}
	inner := append(slices.Clip(path), n)
	if o, ok := n.(*core.OperatorsRule); ok {
		for _, l := range o.Lines() {
			v.index(r, l.Body, inner, l)
		}
		return
	}
	for _, c := range core.Children(n) {
		v.index(r, c, inner, line)
	}
}

// recursive reports whether a call of callee from caller is a call on the recursion of caller.
func (v *valueAnalysis) recursive(caller, callee string) bool {
	k := v.k
	return k.recursive[caller] && k.recursive[callee] && k.scc[caller] == k.scc[callee]
}

// ruleShape returns the shape of the value of the rule name, in the ρ of its evaluation. A rule whose
// value is being computed, on a cycle of values, has no known shape.
func (v *valueAnalysis) ruleShape(name string) *shape {
	if s, ok := v.rules[name]; ok {
		return s
	}
	if v.active[name] {
		return topShape
	}
	r := v.k.facts.source.Module.Rules[v.k.ruleIDs[name]]
	v.active[name] = true
	var s *shape
	switch r.Finish.Kind {
	case core.FinishNone:
	case core.FinishAction:
		if _, ok := r.Body.(*core.OperatorsRule); ok {
			s = topShape
		} else {
			s, _ = v.expr(r.Finish.Action, &exprCtx{rule: r, place: r.Body})
		}
	case core.FinishSplice:
		s = v.match(r, r.Body)
	case core.FinishScope:
		s = v.match(r, r.Body)
		if s == nil {
			s = &shape{}
		} else if s.sym == nil && !s.top {
			c := *s
			s = &c
		}
		if !s.top {
			for name, f := range v.scopeFields(r, r.Body) {
				s.setField(name, f)
			}
		}
	}
	if _, ok := r.Body.(*core.OperatorsRule); ok {
		s = topShape
	}
	delete(v.active, name)
	v.rules[name] = s
	return s
}

// callShape returns the shape of the value of a call of callee from the body of caller, in the ρ of
// the caller's evaluation: on the recursion of the caller, the evaluation of the callee is one that a
// chain reaches, one call further; otherwise its match and the evaluations that it reads lie in the
// own span of the caller.
func (v *valueAnalysis) callShape(caller, callee string) *shape {
	s := v.ruleShape(callee)
	if v.recursive(caller, callee) {
		return mapShape(s, func(t sizeTerm) sizeTerm {
			return mapRho(t, func(d int) sizeTerm { return rhoSize(d+1, 1) })
		})
	}
	return mapShape(s, func(t sizeTerm) sizeTerm {
		return mapRho(t, func(int) sizeTerm { return rhoSize(0, 1) })
	})
}

// match returns the shape of the value of the expression n of the rule r. The text of a value that
// the grammar builds is the input of its match (span), and that of the value of a call is at most the
// input of the callee's match or the text of the value that its action builds.
func (v *valueAnalysis) match(r *core.Rule, n core.Node) *shape {
	switch x := n.(type) {
	case nil:
		return nil
	case *core.Lit, *core.ClassNode, *core.Any, *core.ClassRun, *core.Text:
		return &shape{T: v.span(r, n)}
	case *core.Scan:
		s := v.repeated(&shape{T: constSize(budgetClassWidth)}, x.Max)
		s.T = v.span(r, n)
		return s
	case *core.Seq:
		out := &shape{N: constSize(uint64(len(x.Items))), T: v.span(r, n)}
		for _, it := range x.Items {
			out.el = sumShape(out.el, v.match(r, it))
		}
		return out
	case *core.Choice:
		var out *shape
		for _, a := range x.Alts {
			out = joinShape(out, v.match(r, a.Body))
		}
		return out
	case *core.Opt:
		return v.match(r, x.Body)
	case *core.Repeat:
		body := v.match(r, x.Body)
		if x.Scope != nil {
			body = v.scoped(r, x.Body, body)
		}
		if x.Project != "" {
			body = body.field(x.Project)
		}
		s := v.repeated(body, x.Max)
		if !s.top {
			s.T = v.span(r, n)
		}
		return s
	case *core.Capture:
		if x.Project != "" {
			if rep, ok := x.Body.(*core.Repeat); ok {
				el := v.match(r, rep.Body)
				if rep.Scope != nil {
					el = v.scoped(r, rep.Body, el)
				}
				s := v.repeated(el.field(x.Project), rep.Max)
				if !s.top {
					s.T = v.span(r, rep)
				}
				return s
			}
		}
		return v.match(r, x.Body)
	case *core.Call:
		return v.callValue(r, v.k.facts.source.Module.Rules[x.Rule].Name, n)
	case *core.Nest:
		return v.callValue(r, v.k.facts.source.Module.Rules[x.Rule].Name, n)
	case *core.Recover:
		return joinShape(v.match(r, x.Body), &shape{T: v.span(r, n)})
	case *core.Label:
		return v.match(r, x.Body)
	case *core.Terminal:
		return v.match(r, x.Body)
	case *core.Missing:
		return v.match(r, x.Body)
	case *core.Look, *core.Drop, *core.Pred, *core.BindNode, *core.Cut, *core.Succeed, *core.FailNode, *core.Anchor:
		return nil
	}
	return topShape
}

// callValue returns the shape of the value of the call n of callee in r, with the text of the match.
func (v *valueAnalysis) callValue(r *core.Rule, callee string, n core.Node) *shape {
	s := v.callShape(r.Name, callee)
	t := v.span(r, n)
	switch {
	case s == nil:
		return &shape{T: t}
	case s.top:
		return s
	case s.sym != nil:
		return topShape
	}
	c := *s
	c.T = joinSize(c.T, t)
	return &c
}

// span returns the bytes of the input of a match of the expression n of r, in the ρ of the evaluation
// of r. The match of a call on the recursion of r holds input outside the read input, and the bytes of
// a repetition with no maximum are those of its iterations, at most one more than each own size for
// each iteration (repeated).
func (v *valueAnalysis) span(r *core.Rule, n core.Node) sizeTerm {
	switch x := n.(type) {
	case nil:
		return sizeTerm{}
	case *core.Lit:
		return constSize(uint64(len(x.Text)))
	case *core.ClassNode, *core.Any:
		return constSize(budgetClassWidth)
	case *core.ClassRun:
		return constSize(uint64(len(x.Classes)) * budgetClassWidth)
	case *core.Scan:
		return v.repeated(&shape{T: constSize(budgetClassWidth)}, x.Max).sizeT()
	case *core.Seq:
		var t sizeTerm
		for _, it := range x.Items {
			t = addSize(t, v.span(r, it))
		}
		return t
	case *core.Choice:
		var t sizeTerm
		for _, a := range x.Alts {
			t = joinSize(t, v.span(r, a.Body))
		}
		return t
	case *core.Repeat:
		return v.repeated(&shape{T: v.span(r, x.Body)}, x.Max).sizeT()
	case *core.Call:
		return v.callSpan(r.Name, v.k.facts.source.Module.Rules[x.Rule].Name)
	case *core.Nest:
		return v.callSpan(r.Name, v.k.facts.source.Module.Rules[x.Rule].Name)
	case *core.Recover:
		return joinSize(v.span(r, x.Body), v.span(r, x.Skip))
	case *core.Opt:
		return v.span(r, x.Body)
	case *core.Capture:
		return v.span(r, x.Body)
	case *core.Text:
		return v.span(r, x.Body)
	case *core.Drop:
		return v.span(r, x.Body)
	case *core.Label:
		return v.span(r, x.Body)
	case *core.Terminal:
		return v.span(r, x.Body)
	case *core.Missing:
		return v.span(r, x.Body)
	case *core.Look, *core.Pred, *core.BindNode, *core.Cut, *core.Succeed, *core.FailNode, *core.Anchor:
		return sizeTerm{}
	}
	return unbounded
}

// callSpan returns the bytes of the match of a call of callee from caller, in the ρ of the caller.
func (v *valueAnalysis) callSpan(caller, callee string) sizeTerm {
	if v.recursive(caller, callee) {
		return unbounded
	}
	t, ok := v.spans[callee]
	if !ok {
		if v.spanActive[callee] {
			return unbounded
		}
		v.spanActive[callee] = true
		r := v.k.facts.source.Module.Rules[v.k.ruleIDs[callee]]
		t = v.span(r, r.Body)
		delete(v.spanActive, callee)
		v.spans[callee] = t
	}
	return mapRho(t, func(int) sizeTerm { return rhoSize(0, 1) })
}

// repeated returns the shape of the list of the iterations of a repetition of at most max iterations
// (max < 0 for no maximum) whose iterations have the value body. Without a maximum, the iterations of
// one activation number at most ρ_0, and the own sizes of their values add up to at most one more than
// each for each iteration: the iterations are disjoint parts of the read input.
func (v *valueAnalysis) repeated(body *shape, maxIter int) *shape {
	if maxIter >= 0 {
		k := uint64(maxIter)
		return &shape{N: constSize(k), T: scaleSize(body.sizeT(), k), el: scaleShape(body, k)}
	}
	n := rhoSize(0, 1)
	sum := func(t sizeTerm) sizeTerm {
		if t.inf {
			return t
		}
		out := scaleSize(n, t.c)
		for d, a := range t.rho {
			if a != 0 {
				out = addSize(out, scaleSize(addSize(n, rhoSize(d, 1)), a))
			}
		}
		return out
	}
	if body == nil {
		return &shape{N: n}
	}
	if body.top || body.sym != nil {
		return &shape{N: n, T: unbounded, el: topShape}
	}
	return &shape{N: n, T: sum(body.sizeT()), el: mapShape(body, sum)}
}

func scaleShape(s *shape, k uint64) *shape {
	if s == nil {
		return nil
	}
	if s.top || s.sym != nil {
		if k == 0 {
			return nil
		}
		return topShape
	}
	return mapShape(s, func(t sizeTerm) sizeTerm { return scaleSize(t, k) })
}

// sumShape is the shape of the elements a and b together.
func sumShape(a, b *shape) *shape {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case a.top || b.top || a.sym != nil || b.sym != nil:
		return topShape
	}
	out := &shape{N: addSize(a.N, b.N), T: addSize(a.T, b.T), el: sumShape(a.el, b.el)}
	for name := range a.fields {
		out.setField(name, sumShape(a.field(name), b.field(name)))
	}
	for name := range b.fields {
		if _, ok := a.fields[name]; !ok {
			out.setField(name, topShape)
		}
	}
	return out
}

// scoped returns the value of an element of a scope with the body n: the node of its captures.
func (v *valueAnalysis) scoped(r *core.Rule, n core.Node, body *shape) *shape {
	out := &shape{T: body.sizeT()}
	for name, f := range v.scopeFields(r, n) {
		out.setField(name, f)
	}
	return out
}

// scopeFields returns the shapes of the captures of the scope whose body is n, by name: the captures
// of n outside the scopes of its repetitions and inlined calls.
func (v *valueAnalysis) scopeFields(r *core.Rule, n core.Node) map[string]*shape {
	out := map[string]*shape{}
	for _, c := range v.scopeCaptures(n) {
		out[c.Name] = joinShape(out[c.Name], v.captureShape(r, c))
	}
	return out
}

func (v *valueAnalysis) scopeCaptures(n core.Node) []*core.Capture {
	var out []*core.Capture
	var walk func(n core.Node)
	walk = func(n core.Node) {
		switch x := n.(type) {
		case nil, *core.Nest, *core.OperatorsRule:
			return
		case *core.Repeat:
			if x.Scope != nil {
				return
			}
		case *core.Capture:
			out = append(out, x)
		}
		for _, c := range core.Children(n) {
			walk(c)
		}
	}
	walk(n)
	return out
}

// captureShape returns the shape of the value of the capture c of r. A capture in a positive
// lookahead holds input that the match does not consume, outside the read input, so its sizes are
// unbounded but for constants.
func (v *valueAnalysis) captureShape(r *core.Rule, c *core.Capture) *shape {
	s := v.match(r, c)
	for _, p := range v.parents[c] {
		if l, ok := p.(*core.Look); ok && !l.Neg {
			return mapShape(s, dropRho)
		}
	}
	return s
}

// dropRho makes a size that is not a constant unbounded.
func dropRho(t sizeTerm) sizeTerm {
	if t.inf || t.hasRho() || len(t.par) > 0 {
		return unbounded
	}
	return t
}

// exprCtx is the place of an action expression: its rule, and the node where it is evaluated (the
// predicate or binding, the body of a line, or the body of the rule).
type exprCtx struct {
	rule  *core.Rule
	place core.Node
}

// slotShape returns the shape of the value of the capture name that the action expression at the
// place of ctx reads: the captures of that name in the scope of the place. Where a repetition encloses
// the place and not the capture, the action reads the same capture in each iteration, as Lemma 6 does
// not count, so a size of it that is not a constant is unbounded.
func (v *valueAnalysis) slotShape(ctx *exprCtx, name string) *shape {
	scope, around := v.scopeOf(ctx.place)
	var out *shape
	found := false
	for _, c := range v.scopeCaptures(scope) {
		if c.Name != name {
			continue
		}
		found = true
		s := v.captureShape(ctx.rule, c)
		if !encloses(v.parents[c], around) {
			s = mapShape(s, dropRho)
		}
		out = joinShape(out, s)
	}
	if !found {
		return topShape
	}
	return out
}

// scopeOf returns the body of the scope that holds the place, and the repetitions with no maximum
// of 1 that enclose the place inside it.
func (v *valueAnalysis) scopeOf(place core.Node) (core.Node, []*core.Repeat) {
	path := append(slices.Clip(v.parents[place]), place)
	var around []*core.Repeat
	for i := len(path) - 1; i >= 0; i-- {
		switch x := path[i].(type) {
		case *core.Repeat:
			if x.Scope != nil && i < len(path)-1 {
				return x.Body, around
			}
			if x.Max != 1 && i < len(path)-1 {
				around = append(around, x)
			}
		case *core.Nest:
			if i < len(path)-1 {
				return x.Body, around
			}
		}
		if l, ok := v.lineOf[path[i]]; ok && (i == 0 || v.lineOf[path[i-1]] != l) {
			return l.Body, around
		}
	}
	return v.owner[place].Body, around
}

// encloses reports whether every repetition of around is among the ancestors path.
func encloses(path []core.Node, around []*core.Repeat) bool {
	for _, r := range around {
		if !slices.Contains(path, core.Node(r)) {
			return false
		}
	}
	return true
}

// scalar reports whether the checked type of t holds no string, list or node: an int, a bool or nil.
func scalar(t core.ActionExpr) bool {
	ty, ok := core.TypeOf(t).(types.BasicTy)
	return ok && (ty == types.TyInt || ty == types.TyBool || ty == types.TyNil)
}

// expr returns the shape of the value of the action expression t and the cost of its evaluation.
func (v *valueAnalysis) expr(t core.ActionExpr, ctx *exprCtx) (*shape, sizeTerm) {
	s, cost := v.expr1(t, ctx)
	if scalar(t) {
		s = nil
	}
	return s, cost
}

func (v *valueAnalysis) expr1(t core.ActionExpr, ctx *exprCtx) (*shape, sizeTerm) {
	switch x := t.(type) {
	case *core.Const:
		if s, ok := x.Value.(string); ok {
			return &shape{T: constSize(uint64(len(s)))}, sizeTerm{}
		}
		return nil, sizeTerm{}
	case *core.SlotRef:
		return v.slotShape(ctx, x.Name), sizeTerm{}
	case *core.Local:
		if x.Kind == core.LocalParam {
			return &shape{sym: &paramSize{lam: x.Lambda, idx: slices.Index(x.Lambda.Params, x.Name)}}, sizeTerm{}
		}
		return topShape, sizeTerm{}
	case *core.VarRef:
		return topShape, sizeTerm{}
	case *core.Member:
		s, cost := v.expr(x.X, ctx)
		if x.Field == "" {
			// A node member. Value is the value of the node, of the shape that the analysis gives
			// the node; the others are positions, scalars that expr makes empty, or values that the
			// analysis does not follow.
			if x.Name == "Value" && s != nil {
				return s, cost
			}
			return topShape, cost
		}
		return s.field(x.Field), cost
	case *core.New:
		// The fields not given hold their zero values, which are empty.
		out := &shape{}
		for _, name := range x.Declared {
			out.setField(name, nil)
		}
		var cost sizeTerm
		for _, f := range x.Fields {
			s, c := v.expr(f.Value, ctx)
			out.setField(f.Name, s)
			cost = addSize(cost, c)
		}
		return out, cost
	case *core.Convert:
		return v.expr(x.X, ctx)
	case *core.Cast:
		return v.expr(x.X, ctx)
	case *core.Tuple:
		return v.list(x.Elems, ctx)
	case *core.Unary:
		_, cost := v.expr(x.X, ctx)
		return nil, cost
	case *core.Binary:
		return v.binary(x, ctx)
	case *core.Builtin:
		return v.builtin(x, ctx)
	}
	return topShape, unbounded
}

// list builds a list of the values of elems: 1 for each element.
func (v *valueAnalysis) list(elems []core.ActionExpr, ctx *exprCtx) (*shape, sizeTerm) {
	out := &shape{N: constSize(uint64(len(elems)))}
	cost := constSize(uint64(len(elems)))
	for _, e := range elems {
		s, c := v.expr(e, ctx)
		out.el = sumShape(out.el, orEmpty(s))
		cost = addSize(cost, c)
	}
	return out, cost
}

func orEmpty(s *shape) *shape {
	if s == nil {
		return &shape{}
	}
	return s
}

func (v *valueAnalysis) binary(x *core.Binary, ctx *exprCtx) (*shape, sizeTerm) {
	l, cl := v.expr(x.L, ctx)
	r, cr := v.expr(x.R, ctx)
	cost := addSize(cl, cr)
	switch x.Op {
	case "+":
		if scalar(x) || scalar(x.L) || scalar(x.R) {
			return nil, cost
		}
		// A string built from both operands: 1 for each of its bytes.
		t := addSize(l.sizeT(), r.sizeT())
		return &shape{T: t}, addSize(cost, t)
	case "==", "!=", "<", "<=", ">", ">=":
		if scalar(x.L) || scalar(x.R) {
			return nil, cost
		}
		// A comparison of strings: the bytes of the shorter operand.
		return nil, addSize(cost, minSize(l.sizeT(), r.sizeT()))
	}
	return nil, cost
}

func (v *valueAnalysis) builtin(x *core.Builtin, ctx *exprCtx) (*shape, sizeTerm) {
	switch x.Func {
	case "len":
		s, cost := v.expr(x.Args[0], ctx)
		if v.k.mayBeString(x.Args[0]) {
			// The length of a string value: its bytes.
			cost = addSize(cost, s.sizeT())
		}
		return nil, cost
	case "text":
		s, cost := v.expr(x.Args[0], ctx)
		t := s.sizeT()
		if v.stream && budgetStreamTextOn {
			// In a stream, a text counts the position units of its result, at most its bytes.
			cost = addSize(cost, t)
		}
		return &shape{T: t}, cost
	case "list":
		return v.list(x.Args, ctx)
	case "concat":
		out := &shape{}
		var cost sizeTerm
		for _, a := range x.Args {
			s, c := v.expr(a, ctx)
			cost = addSize(cost, c)
			out.N = addSize(out.N, s.sizeN())
			out.el = sumShape(out.el, s.elem())
		}
		// The list built: 1 for each of its elements.
		return out, addSize(cost, out.N)
	case "map", "filter":
		ls, cost := v.expr(x.Args[0], ctx)
		lam, ok := x.Args[1].(*core.Lambda)
		if !ok {
			return topShape, unbounded
		}
		n := ls.sizeN()
		body, bc := v.expr(lam.Body, ctx)
		// The elements visited and the list built, at most one for each element visited.
		cost = addSize(cost, addSize(scaleSize(n, 2), v.sumOver(bc, lam, 0, ls)))
		if x.Func == "filter" {
			return &shape{N: n, el: ls.elem()}, cost
		}
		return &shape{N: n, el: v.sumShapeOver(body, lam, 0, ls)}, cost
	case "foldl", "foldr":
		return v.fold(x, ctx)
	}
	return topShape, unbounded
}

// sumOver returns the sum of the size t over the elements of the list ls, t being a size of an
// evaluation of a lambda lam with its parameter idx bound to the element: a term in a size of the
// parameter adds up to that size of the elements, summed (shape.el); any other term is counted once
// for each element.
func (v *valueAnalysis) sumOver(t sizeTerm, lam *core.Lambda, idx int, ls *shape) sizeTerm {
	if t.inf {
		return t
	}
	rest := sizeTerm{c: t.c, rho: t.rho}
	var own sizeTerm
	for p, a := range t.par {
		if p.lam == lam && p.idx == idx {
			own = addSize(own, scaleSize(pathSize(ls.elem(), p.path), a))
			continue
		}
		if rest.par == nil {
			rest.par = map[paramSize]uint64{}
		}
		rest.par[p] = a
	}
	return addSize(own, mulSize(rest, ls.sizeN()))
}

// pathSize returns the size at path of the value s.
func pathSize(s *shape, path string) sizeTerm {
	steps := strings.Split(path, ".")
	for _, st := range steps[:len(steps)-1] {
		if st == "E" {
			s = s.elem()
		} else {
			s = s.field(strings.TrimPrefix(st, "F:"))
		}
	}
	if steps[len(steps)-1] == "N" {
		return s.sizeN()
	}
	return s.sizeT()
}

// pathShape returns the value at path (no final size) of the value s.
func pathShape(s *shape, path string) *shape {
	if path == "" {
		return s
	}
	for _, st := range strings.Split(path, ".") {
		if st == "E" {
			s = s.elem()
		} else {
			s = s.field(strings.TrimPrefix(st, "F:"))
		}
	}
	return s
}

// sumShapeOver returns the summed shape of the values s of a lambda over the elements of ls.
func (v *valueAnalysis) sumShapeOver(s *shape, lam *core.Lambda, idx int, ls *shape) *shape {
	switch {
	case s == nil:
		return nil
	case s.top:
		return topShape
	case s.sym != nil:
		if s.sym.lam == lam && s.sym.idx == idx {
			return pathShape(ls.elem(), s.sym.path)
		}
		return topShape
	}
	out := &shape{N: v.sumOver(s.N, lam, idx, ls), T: v.sumOver(s.T, lam, idx, ls), el: v.sumShapeOver(s.el, lam, idx, ls)}
	for name, f := range s.fields {
		out.setField(name, v.sumShapeOver(f, lam, idx, ls))
	}
	return out
}

// fold returns the shape and the cost of foldl(init, xs, f) or foldr: 1 for each element visited, and
// the cost of each step. The accumulator grows at most by addition: each size of the value of a step
// is at most the same size of the accumulator, once, plus sizes of the element and constants. A step
// whose value holds a size of the accumulator more than once or in another place, or whose cost reads
// a size of the accumulator, has no linear bound (Lemma 6), and the cost is unbounded.
func (v *valueAnalysis) fold(x *core.Builtin, ctx *exprCtx) (*shape, sizeTerm) {
	if len(x.Args) != 3 {
		return topShape, unbounded
	}
	init, cost := v.expr(x.Args[0], ctx)
	ls, c := v.expr(x.Args[1], ctx)
	cost = addSize(cost, c)
	lam, ok := x.Args[2].(*core.Lambda)
	if !ok || len(lam.Params) != 2 {
		return topShape, unbounded
	}
	body, step := v.expr(lam.Body, ctx)
	if sizeReadsParam(step, lam, 0) {
		return topShape, unbounded
	}
	cost = addSize(cost, addSize(ls.sizeN(), v.sumOver(step, lam, 1, ls)))
	return v.foldShape(init, body, lam, ls, ""), cost
}

func sizeReadsParam(t sizeTerm, lam *core.Lambda, idx int) bool {
	for p := range t.par {
		if p.lam == lam && p.idx == idx {
			return true
		}
	}
	return false
}

// foldShape returns the shape of the result of a fold whose accumulator starts as init and whose steps
// have the value body, at the path of the accumulator.
func (v *valueAnalysis) foldShape(init, body *shape, lam *core.Lambda, ls *shape, path string) *shape {
	switch {
	case body == nil:
		return init
	case body.top:
		return topShape
	case body.sym != nil:
		if body.sym.lam == lam && body.sym.idx == 0 && body.sym.path == path {
			return init
		}
		if body.sym.lam == lam && body.sym.idx == 1 {
			return joinShape(init, pathShape(ls.elem(), body.sym.path))
		}
		return topShape
	}
	size := func(t sizeTerm, last string) sizeTerm {
		own := joinPath(path, last)
		var grow sizeTerm
		rest := sizeTerm{c: t.c, rho: t.rho, inf: t.inf}
		for p, a := range t.par {
			switch {
			case p.lam == lam && p.idx == 0 && p.path == own && a == 1:
			case p.lam == lam && p.idx == 0:
				return unbounded
			default:
				if rest.par == nil {
					rest.par = map[paramSize]uint64{}
				}
				rest.par[p] = a
			}
		}
		grow = v.sumOver(rest, lam, 1, ls)
		var start sizeTerm
		if last == "N" {
			start = init.sizeN()
		} else {
			start = init.sizeT()
		}
		return addSize(start, grow)
	}
	out := &shape{N: size(body.N, "N"), T: size(body.T, "T")}
	if body.el != nil {
		out.el = v.foldShape(init.elem(), body.el, lam, ls, joinPath(path, "E"))
	}
	for name, f := range body.fields {
		out.setField(name, v.foldShape(init.field(name), f, lam, ls, joinPath(path, "F:"+name)))
	}
	return out
}

// actionCost returns the units of one evaluation of the action expression t at its place, and false
// when they have no bound.
func (k *classifier) actionCost(t core.ActionExpr, r *core.Rule, place core.Node) (budgetCount, bool) {
	_, cost := k.values().expr(t, &exprCtx{rule: r, place: place})
	return valueCost{cost}.units()
}
