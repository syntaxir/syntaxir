package complexity

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/ir/core"
)

// Counts of the held values. A copy that the value of a rule holds doubles that value on each level
// of a recursion when it holds the value of one call twice. One rule counts the reads:
//
//   - A read of a value, or of a part of it, is a read of each call in the body of the rule whose
//     value that part can hold. A part that is not known exactly can hold every call of the value.
//   - All the reads of one call count together, except reads of two parts of one value that are known
//     to hold different calls, or the values of different matches: different constant indexes, members
//     whose captures are around different calls, different fields, and the elements that different
//     steps of a fold take. Only the most read of such parts counts.
//   - A variable holds what its bindings bind.
//
// So a count can be too high, and is never too low.

// heldKey is a part of a value through which a call on a recursion with a rule is read.
type heldKey struct {
	// call is a call in the body of the rule, or in that of the rule whose binding a variable read.
	call core.Node
	// operand is the name of $lhs, $rhs or $value of an Operators Rule, which has no call.
	operand string
	// from is the value that path takes a part of. A path is the steps to the part, each after a
	// pathSep, up to the first step that cannot tell parts of the value apart.
	from partBase
	path string
}

// partBase is a value that is taken apart: a name of the rule, or a parameter of the lambda lam.
type partBase struct {
	lam  *core.Lambda
	name string
}

const pathSep = "/"

// The steps of a path begin with their kind: an index, a member that is a capture, and any other
// member, a field. The element of a fold begins with a mark: whether it is the one of this step,
// which the lambda reads, or one of an earlier step, which the accumulator holds.
const (
	indexStep   = "["
	captureStep = "$"
	fieldStep   = "."
	thisStep    = pathSep + "<"
	earlierStep = pathSep + ">"
)

// heldRead is the number of reads of a held value and the names that they go through, for messages.
type heldRead struct {
	n     int
	names string
}

type heldReads map[heldKey]heldRead

// readOf returns one read of the value h through name.
func readOf(h heldKey, name string) heldReads { return heldReads{h: {n: 1, names: name}} }

const namesSep = " and "

// joinNames returns the names in a or b, each once and sorted.
func joinNames(a, b string) string {
	if a == b || b == "" {
		return a
	}
	if a == "" {
		return b
	}
	all := append(strings.Split(a, namesSep), strings.Split(b, namesSep)...)
	slices.Sort(all)
	return strings.Join(slices.Compact(all), namesSep)
}

// merge returns the reads of h and d, with the counts of a value in both combined by count.
func (h heldReads) merge(d heldReads, count func(a, b int) int) heldReads {
	if len(d) == 0 {
		return h
	}
	m := maps.Clone(h)
	if m == nil {
		m = heldReads{}
	}
	for key, v := range d {
		w := m[key]
		m[key] = heldRead{n: count(w.n, v.n), names: joinNames(w.names, v.names)}
	}
	return m
}

// plus returns the reads of a value that holds both what h and what d read.
func (h heldReads) plus(d heldReads) heldReads {
	return h.merge(d, func(a, b int) int { return a + b })
}

// join returns the reads of a value that is one of two values.
func (h heldReads) join(d heldReads) heldReads {
	return h.merge(d, func(a, b int) int { return max(a, b) })
}

// atMostTwo caps the counts at 2.
func (h heldReads) atMostTwo() heldReads {
	m := maps.Clone(h)
	for key, v := range m {
		v.n = min(v.n, 2)
		m[key] = v
	}
	return m
}

// worstRead returns the most reads in h of the value of one call on a recursion with rule, and the
// names that they go through.
func (k *classifier) worstRead(h heldReads, rule string) (names string, count int) {
	type value struct {
		call    core.Node
		operand string
	}
	reads := map[value]map[partBase][]pathRead{}
	for key, v := range h {
		x := value{key.call, key.operand}
		if reads[x] == nil {
			reads[x] = map[partBase][]pathRead{}
		}
		var steps []string
		if key.path != "" {
			steps = strings.Split(key.path[len(pathSep):], pathSep)
		}
		reads[x][key.from] = append(reads[x][key.from], pathRead{steps, v})
	}
	w := &ownWalk{k: k, rule: rule}
	for _, bases := range reads {
		var sum heldRead
		for _, ps := range bases {
			sum = sum.plus(w.readsOnce(ps))
		}
		if sum.n > count || sum.n == count && sum.names < names {
			names, count = sum.names, sum.n
		}
	}
	return names, count
}

// pathRead is the reads through the part of a value that steps lead to.
type pathRead struct {
	steps []string
	heldRead
}

func (v heldRead) plus(w heldRead) heldRead {
	return heldRead{n: v.n + w.n, names: joinNames(v.names, w.names)}
}

// readsOnce returns the most of the reads ps of one call through parts of one value that can be of
// the value of one match of it. Parts by steps of different kinds can be one part.
func (w *ownWalk) readsOnce(ps []pathRead) heldRead {
	var sum heldRead
	kinds := map[string]map[string][]pathRead{}
	for _, p := range ps {
		if len(p.steps) == 0 {
			sum = sum.plus(p.heldRead)
			continue
		}
		step := p.steps[0]
		kind := step[:1]
		if kind == thisStep[len(pathSep):] || kind == earlierStep[len(pathSep):] {
			kind = "element"
		}
		if kinds[kind] == nil {
			kinds[kind] = map[string][]pathRead{}
		}
		kinds[kind][step] = append(kinds[kind][step], pathRead{p.steps[1:], p.heldRead})
	}
	for kind, parts := range kinds {
		steps := slices.Sorted(maps.Keys(parts))
		apart := true
		if kind == captureStep {
			for i, a := range steps {
				for _, b := range steps[i+1:] {
					apart = apart && !w.nested(a, b)
				}
			}
		}
		var most heldRead
		for _, step := range steps {
			c := w.readsOnce(parts[step])
			switch {
			case !apart:
				most = most.plus(c)
			case c.n > most.n:
				most = c
			}
		}
		sum = sum.plus(most)
	}
	return sum
}

// ofStep returns h as the reads of the element base of this step of a fold, whose values are
// different from those of the elements of the other steps.
func (h heldReads) ofStep(base partBase) heldReads {
	return h.rekey(func(key heldKey) heldKey {
		key.from, key.path = base, thisStep
		return key
	})
}

// afterStep returns the reads h of the value of a step of the fold with lambda lam as the next step
// sees them.
func (h heldReads) afterStep(lam *core.Lambda) heldReads {
	return h.rekey(func(key heldKey) heldKey {
		if key.from.lam == lam && strings.HasPrefix(key.path, thisStep) {
			key.path = earlierStep + key.path[len(thisStep):]
		}
		return key
	})
}

// rekey returns h with each key replaced by f of it. Two reads that get one key are of values that
// f tells apart no more, and of which a value holds one or the other.
func (h heldReads) rekey(f func(heldKey) heldKey) heldReads {
	var out heldReads
	for key, v := range h {
		out = out.join(heldReads{f(key): v})
	}
	return out
}

// repeatsRead reports whether different elements of the list t can hold the value of one call.
func (k *classifier) repeatsRead(t core.ActionExpr, tc actionCtx) bool {
	var sum heldReads
	known := true
	var visit func(t core.ActionExpr)
	visit = func(t core.ActionExpr) {
		if _, param, ok := capRef(t); ok {
			known = known && !param
			sum = sum.plus(k.partReads(t, tc, false))
			return
		}
		switch t := builtValue(t).(type) {
		case *core.Tuple:
			for _, x := range t.Elems {
				visit(x)
			}
		case *core.Builtin:
			known = known && (t.Func == "list" || t.Func == "concat")
			for _, x := range t.Args {
				visit(x)
			}
		case *core.Const:
		case *core.SlotRef, *core.Local:
			visit(t)
		default:
			sum = sum.plus(k.partReads(t, tc, false))
			known = known && len(sum) == 0
		}
	}
	visit(t)
	_, n := k.worstRead(sum, tc.rule)
	return !known || n > 1
}

// projected returns the part of a list, a tuple or a struct built in t itself that t, an index or
// a member, takes, or nil when it is not known.
func projected(t core.ActionExpr) core.ActionExpr {
	switch t := t.(type) {
	case *core.Member:
		if s, ok := builtValue(t.X).(*core.New); ok {
			for _, f := range s.Fields {
				if f.Name == t.Name {
					return f.Value
				}
			}
		}
	case *core.Binary:
		c, ok := t.R.(*core.Const)
		if t.Op != "[]" || !ok {
			return nil
		}
		i, ok := c.Value.(int)
		if !ok || i < 0 {
			return nil
		}
		var xs []core.ActionExpr
		switch x := builtValue(t.L).(type) {
		case *core.Tuple:
			xs = x.Elems
		case *core.Builtin:
			if x.Func == "list" {
				xs = x.Args
			}
		}
		if i < len(xs) {
			return xs[i]
		}
	}
	return nil
}

// builtValue removes the casts and conversions around t, which keep the parts of its value.
func builtValue(t core.ActionExpr) core.ActionExpr {
	for {
		switch x := t.(type) {
		case *core.Cast:
			t = x.X
		case *core.Convert:
			t = x.X
		default:
			return t
		}
	}
}

// walkProjected walks x, the value that t, an index or a member, takes a part of. The value of t
// holds that part: the one that it names, when x builds it here, or any other.
func (k *classifier) walkProjected(t, x core.ActionExpr, tc actionCtx) {
	part := projected(t)
	if part == nil {
		k.walkAction(x, tc)
		return
	}
	for _, y := range core.ActionExprChildren(builtValue(x)) {
		k.walkAction(y, tc.part(y == part))
	}
	// The casts around the value examine it, and hold none of it that t does not take.
	for {
		switch y := x.(type) {
		case *core.Cast:
			k.castVisits(y, tc)
			x = y.X
		case *core.Convert:
			x = y.X
		default:
			return
		}
	}
}

// partReads returns the values of calls on a recursion with the rule of tc that a part of the value
// of t, or the value itself, can hold, each as often as the part that holds it most. With covered they are the calls whose input
// a part can cover (content.reads).
func (k *classifier) partReads(t core.ActionExpr, tc actionCtx, covered bool) heldReads {
	of := func(c content) heldReads {
		if covered {
			return c.reads
		}
		return c.held
	}
	if parts, ok := k.partsOf(t, tc); ok {
		if covered {
			return k.coveredBy(parts, tc).eachTime(t, tc)
		}
		return k.readsOf(parts, tc, partSize).eachTime(t, tc)
	}
	if name, param, ok := capRef(t); ok {
		if p, ok := tc.params[name]; ok && (param || tc.lambda) {
			return of(p.elem).eachTime(t, tc)
		}
		d, _ := k.operandValue(tc.rule, name, partSize)
		return of(d).eachTime(t, tc)
	}
	var out heldReads
	switch t := t.(type) {
	case *core.VarRef:
		return k.varReads(t.Name, tc, covered).eachTime(t, tc)
	case *core.Cast:
		return k.partReads(t.X, tc, covered)
	case *core.Convert:
		return k.partReads(t.X, tc, covered)
	case *core.New:
		for _, f := range t.Fields {
			out = out.join(k.partReads(f.Value, tc, covered))
		}
	case *core.Tuple:
		for _, x := range t.Elems {
			out = out.join(k.partReads(x, tc, covered))
		}
	case *core.Member:
		if x := projected(t); x != nil {
			return k.partReads(x, tc, covered)
		}
		return k.partReads(t.X, tc, covered)
	case *core.Binary:
		switch t.Op {
		case "+":
			return of(k.sizeOf(t, tc, textSize))
		case "[]":
			if x := projected(t); x != nil {
				return k.partReads(x, tc, covered)
			}
			return k.partReads(t.L, tc, covered)
		}
	case *core.Builtin:
		switch t.Func {
		case "text":
			return of(k.sizeOf(t, tc, textSize))
		case "list", "concat":
			for _, a := range t.Args {
				out = out.join(k.partReads(a, tc, covered))
			}
		case "filter":
			if len(t.Args) > 0 {
				return k.partReads(t.Args[0], tc, covered)
			}
		case "map":
			if lam, ok := lambdaArg(t, 1); ok {
				return k.partReads(lam.Body, k.partLambdaCtx(t, 0, lam, tc), covered)
			}
		case "foldl", "foldr":
			if len(t.Args) > 0 {
				out = k.partReads(t.Args[0], tc, covered)
			}
			if lam, ok := lambdaArg(t, 2); ok {
				out = out.join(k.partReads(lam.Body, k.partLambdaCtx(t, 1, lam, tc), covered))
			}
		}
	}
	return out
}

// partLambdaCtx returns the context of the body of the lambda lam of the call over its argument
// list, whose parameters hold what the parts of that argument, or the initial value of a fold, do.
func (k *classifier) partLambdaCtx(call *core.Builtin, list int, lam *core.Lambda, tc actionCtx) actionCtx {
	bounded := k.sizeOf(call.Args[list], tc, listSize).bounded()
	params := map[string]param{}
	for n, p := range tc.params {
		p.outside = p.outside || !bounded
		params[n] = p
	}
	elem := param{lam: lam, elems: k.elemExprs(call.Args[list], tc)}
	elem.elem.held, elem.elem.reads = k.partReads(call.Args[list], tc, false), k.partReads(call.Args[list], tc, true)
	for j, n := range lam.Params {
		p := elem
		p.parts = k.elemParts(call.Args[list], partBase{lam: lam, name: n}, tc)
		if list == 1 && j == 0 {
			p = param{acc: true, lam: lam}
			p.elem.held, p.elem.reads = k.partReads(call.Args[0], tc, false), k.partReads(call.Args[0], tc, true)
		}
		params[n] = p
	}
	tc.params, tc.lambda, tc.repeat = params, true, tc.repeat || !bounded
	return tc
}

// valuePart is a match in the rule whose value a value, or a part of it, can be.
type valuePart struct {
	n core.Node // in the body of the rule, or in that of a rule whose value call has
	// call is the call in the body of the rule that n is in the value of, or nil.
	call core.Node
	// any is set when the value is some part of the value of n, not known which.
	any  bool
	from partBase
	path string
	// ends is set when path stopped at a step that does not tell parts apart.
	ends bool
	name string // for messages
}

// partsOf returns the matches whose values, or parts of them, t can be. ok is false when t is built
// by operations other than indexes, members and casts.
func (k *classifier) partsOf(t core.ActionExpr, tc actionCtx) (parts []valuePart, ok bool) {
	if name, param, isRef := capRef(t); isRef {
		if p, isParam := tc.params[name]; isParam && (param || tc.lambda) {
			return p.parts, p.parts != nil && !p.acc
		}
		for _, e := range k.captured(tc.rule, name) {
			parts = append(parts, valuePart{n: e, from: partBase{name: name}, name: "$" + name})
		}
		return parts, parts != nil
	}
	x := projected(t)
	if x != nil {
		return k.partsOf(x, tc)
	}
	switch t := t.(type) {
	case *core.Cast:
		return k.partsOf(t.X, tc)
	case *core.Convert:
		return k.partsOf(t.X, tc)
	case *core.Member:
		if t.Name == "" {
			return nil, false
		}
		of, ok := k.partsOf(t.X, tc)
		if !ok {
			return nil, false
		}
		for _, p := range of {
			for _, l := range leaves(p) {
				parts = append(parts, k.memberPart(l, t.Name, tc.rule)...)
			}
		}
		return parts, true
	case *core.Binary:
		if t.Op != "[]" {
			return nil, false
		}
		of, ok := k.partsOf(t.L, tc)
		if !ok {
			return nil, false
		}
		step := ""
		if c, isConst := t.R.(*core.Const); isConst {
			if i, isInt := c.Value.(int); isInt {
				step = indexStep + strconv.Itoa(i)
			}
		}
		for _, p := range of {
			for _, l := range leaves(p) {
				parts = append(parts, k.indexPart(l, step, tc.rule))
			}
		}
		return parts, true
	}
	return nil, false
}

// leaves returns the matches whose value the value of p is, through captures, options and choices.
func leaves(p valuePart) []valuePart {
	if p.any {
		return []valuePart{p}
	}
	of := func(n core.Node) []valuePart { p.n = n; return leaves(p) }
	switch x := p.n.(type) {
	case *core.Capture:
		return of(x.Body)
	case *core.Text:
		return of(x.Body)
	case *core.Drop:
		return of(x.Body)
	case *core.Opt:
		return of(x.Body)
	case *core.Choice:
		var out []valuePart
		for _, alt := range x.Alts {
			out = append(out, of(alt.Body)...)
		}
		return out
	}
	return []valuePart{p}
}

// step adds step to the path of p, which ends when the step does not tell apart the parts of p.
func (p valuePart) step(step string, apart bool) valuePart {
	if step == "" || !apart {
		p.ends = true
	}
	if !p.ends {
		p.path += pathSep + step
	}
	return p
}

// indexPart returns the element of the value of the leaf p that step takes, or any for no step.
func (k *classifier) indexPart(p valuePart, step, rule string) valuePart {
	if r, isRep := p.n.(*core.Repeat); isRep && !p.any {
		p = p.step(step, true)
		p.n = r.Body
		return p
	}
	p = p.step(step, k.partsOnce(p, rule))
	p.any = true
	return p
}

// memberPart returns the parts of the value of the leaf p that its member name can be: the values
// of the captures of that name in it, and those in the rules that it calls.
func (k *classifier) memberPart(p valuePart, name, rule string) []valuePart {
	member, isCapture := strings.CutPrefix(name, "$")
	if !isCapture {
		p = p.step(fieldStep+name, k.partsOnce(p, rule))
		p.any = true
		return []valuePart{p}
	}
	p = p.step(captureStep+member, k.partsOnce(p, rule))
	var parts []valuePart
	seen := map[string]bool{}
	var visit func(p valuePart)
	visit = func(p valuePart) {
		if callee, isCall := k.calledRule(p.n); isCall {
			if p.call == nil {
				p.call = p.n
			}
			if k.byName[callee] == nil || seen[callee] {
				return
			}
			seen[callee] = true
			if !p.any && k.ruleAction(callee) == nil && !isOperators(k.byName[callee].Body) {
				p.n = k.ruleBody(callee)
				for _, l := range leaves(p) {
					visit(l)
				}
				return
			}
			// The value can be the node of any rule that the action takes it from.
			p.any = true
			for r := range k.reachable(callee) {
				if len(k.captured(r, member)) > 0 {
					parts = append(parts, p)
					return
				}
			}
			return
		}
		walkNodes(p.n, func(x core.Node) {
			q := p
			q.n = x
			if c, isCap := x.(*core.Capture); isCap && c.Name == member {
				q.n, q.any = c.Body, false
				parts = append(parts, q)
			} else if _, isCall := k.calledRule(x); isCall && p.any {
				visit(q)
			}
		})
	}
	visit(p)
	for i := range parts {
		parts[i].name = name
	}
	if parts == nil {
		p.any = true
		parts = []valuePart{p}
	}
	return parts
}

// partsOnce reports whether different parts of the value of p hold the values of different calls or
// matches: the parts of a sequence or a repetition do, and those of a value that a call returns when
// the rules that it is built by hold the value of each call once.
func (k *classifier) partsOnce(p valuePart, rule string) bool {
	once := true
	check := func(n core.Node) {
		if callee, isCall := k.calledRule(n); isCall && k.onRecursion(rule, callee) {
			once = once && k.heldOnce(callee, rule)
		}
	}
	if p.any {
		walkNodes(p.n, check)
	} else {
		check(p.n)
	}
	return once
}

// readsOf returns the reads of the calls on a recursion with the rule of tc that the values of
// parts, measured in mode, hold, where the value of the call holds that of the rule in turn. The
// parts are alternatives.
func (k *classifier) readsOf(parts []valuePart, tc actionCtx, mode sizeMode) heldReads {
	var out heldReads
	for _, p := range parts {
		for _, l := range leaves(p) {
			read := func(n core.Node, mode sizeMode) {
				callee, isCall := k.calledRule(n)
				if !isCall || k.byName[callee] == nil || !k.onRecursion(tc.rule, callee) || !k.feeds(callee, mode, tc.rule) {
					return
				}
				key := heldKey{call: l.call, from: l.from, path: l.path}
				if key.call == nil {
					key.call = n
				}
				out = out.join(readOf(key, l.name))
			}
			if l.any || mode == partSize {
				walkNodes(l.n, func(n core.Node) { read(n, partSize) })
			} else {
				read(l.n, mode)
			}
		}
	}
	return out
}

// coveredBy returns the reads of the calls on a recursion with the rule of tc in the matches whose
// values parts are, whose text the values hold or are built from.
func (k *classifier) coveredBy(parts []valuePart, tc actionCtx) heldReads {
	var out heldReads
	for _, p := range parts {
		for _, l := range leaves(p) {
			walkNodes(l.n, func(n core.Node) {
				callee, isCall := k.calledRule(n)
				if !isCall || k.byName[callee] == nil || !k.onRecursion(tc.rule, callee) {
					return
				}
				key := heldKey{call: l.call, from: l.from, path: l.path}
				if key.call == nil {
					key.call = n
				}
				out = out.join(readOf(key, l.name))
			})
		}
	}
	return out
}

// levelDegree returns the degree of the size that each level of a recursion adds to the value of the
// copying operation t of the size c, or 0 when the levels add parts of distinct matches, which add up
// to at most the input. A level that reads one call twice, as text($x) + $y with a capture y in x,
// adds the text of all the levels in it. An operand that holds no call on the recursion adds the size
// of its value, which is part of the input of the level when its degree is 1, unless it comes from a
// variable.
func (k *classifier) levelDegree(t core.ActionExpr, c content, tc actionCtx) int {
	level := 0
	if _, n := k.worstRead(c.reads, tc.rule); n > 1 {
		level = 1
	}
	var operands []core.ActionExpr
	measure := 0
	switch x := t.(type) {
	case *core.Binary:
		operands = k.joined(x, nil)
	case *core.Builtin:
		if x.Func != "concat" {
			return level
		}
		operands, measure = x.Args, 2
	}
	mode := textSize
	if measure == 2 {
		mode = listSize
	}
	for _, x := range operands {
		o := k.sizeOf(x, tc, mode)
		level = max(level, k.levelVars(x, tc.rule, tc.rule))
		if len(o.rec) > 0 || len(o.acc) > 0 || o.bounded() {
			continue
		}
		// The parameter of a lambda over what a variable holds is no variable itself.
		if d := shapeDegs(k.valueShape(x, tc))[measure]; d >= 2 || d == 1 && o.vars {
			level = max(level, d)
		}
	}
	return level
}

// elemParts returns the matches whose values the elements of the list t can be, as the value base,
// or nil when t is built by operations.
func (k *classifier) elemParts(t core.ActionExpr, base partBase, tc actionCtx) []valuePart {
	for {
		// A filter keeps elements.
		f, isCall := t.(*core.Builtin)
		if !isCall || f.Func != "filter" || len(f.Args) == 0 {
			break
		}
		t = f.Args[0]
	}
	of, ok := k.partsOf(t, tc)
	if !ok {
		return nil
	}
	var parts []valuePart
	for _, p := range of {
		for _, l := range leaves(p) {
			e := k.indexPart(l, "", tc.rule)
			e.from, e.path, e.ends = base, "", false
			parts = append(parts, e)
		}
	}
	return parts
}

// heldOnce reports whether the value of callee holds the value of each call on the recursion at
// most once, as do the values of the other rules of it but rule, which the value is followed to.
func (k *classifier) heldOnce(callee, rule string) bool {
	key := heldOnceKey{callee == rule, rule}
	if v, ok := k.onceMemo[key]; ok {
		return v
	}
	var rules []string
	for _, r := range k.rules {
		if k.onRecursion(rule, r.Name) && (r.Name != rule || callee == rule) {
			rules = append(rules, r.Name)
		}
	}
	v := false
	k.afresh(func() { v = k.recOnce(rules) })
	k.onceMemo[key] = v
	return v
}

// heldOnceKey is a rule, and whether its own value is taken apart.
type heldOnceKey struct {
	self bool
	rule string
}

// inRepetition reports whether n is in a repetition of the body of rule, which can evaluate it more than
// once in one match of the rule.
func (k *classifier) inRepetition(n core.Node, rule string) bool {
	found := false
	walkNodes(k.ruleBody(rule), func(r core.Node) {
		if r, ok := r.(*core.Repeat); ok {
			walkNodes(r.Body, func(x core.Node) { found = found || x == n })
		}
	})
	return found
}

// othersOf returns the reads h that the values of the calls in own, in the body of rule, make
// through variables, without those of these calls themselves: the value of a match does not hold
// itself, and only in a repetition can it hold that of an earlier match of the same call.
func (k *classifier) othersOf(h, own heldReads, rule string) heldReads {
	calls := map[core.Node]bool{}
	for key := range own {
		if key.call != nil && !k.inRepetition(key.call, rule) {
			calls[key.call] = true
		}
	}
	m := maps.Clone(h)
	maps.DeleteFunc(m, func(key heldKey, _ heldRead) bool { return calls[key.call] })
	return m
}

// heldVar reports whether the value of some rule can hold a value of the variable v: the value of
// an action, or of a binding of such a variable, reads v other than for a comparison, an int or a
// length.
func (k *classifier) heldVar(v string) bool {
	if k.heldVars == nil {
		k.heldVars = map[string]bool{}
		var visit func(t core.ActionExpr)
		visit = func(t core.ActionExpr) {
			switch t := t.(type) {
			case *core.VarRef:
				if !k.heldVars[t.Name] {
					k.heldVars[t.Name] = true
					for _, b := range k.varBinds(t.Name) {
						visit(b.n.Action)
					}
				}
				return
			case *core.Binary:
				if scalarOps[t.Op] {
					return
				}
			case *core.Builtin:
				if t.Func == "len" {
					return
				}
			}
			for _, x := range core.ActionExprChildren(t) {
				visit(x)
			}
		}
		for _, r := range k.rules {
			if isOperators(r.Body) {
				for _, l := range valueLines(r.Body.(*core.OperatorsRule)) {
					visit(l.Action)
				}
			}
			visit(k.ruleAction(r.Name))
		}
	}
	return k.heldVars[v]
}
