package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// This file checks actions in the value model: a capture has the value type of what it captured,
// a node exposes .Start, .End and .Value, and .$y reads a capture of a node.
//
// tyAny stands for a value the value model does not know yet, such as a variable of a predicate
// or the value of an inline action; it fits everywhere without an error. tyTop is the type _,
// which fits only _.

// valueEnv is the environment of an action: the captures of its scope, and the lambda parameters
// and Operators Rule names $lhs, $op and $rhs.
type valueEnv struct {
	caps   []CapIndex
	locals map[string]Ty
}

func (e *valueEnv) with(names []string, ts []Ty) *valueEnv {
	n := *e
	n.locals = map[string]Ty{}
	for k, t := range e.locals {
		n.locals[k] = t
	}
	for i, name := range names {
		n.locals[name] = ts[i]
	}
	return &n
}

func (v *ValueInference) errorf(pos ast.Pos, format string, args ...any) {
	if v.Quiet {
		return
	}
	if !pos.IsValid() && v.Rule != nil {
		pos = v.Rule.Diagnostic()
	}
	for i, a := range args {
		if t, ok := a.(Ty); ok {
			args[i] = v.shown(t)
		}
	}
	v.errs = append(v.errs, &diagnostic.Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

// shown returns t as a message shows it. The rule of an inline action has no name the author
// wrote, so inside a type it stands for the type of its result.
func (v *ValueInference) shown(t Ty) Ty {
	return v.shownSeen(t, nil)
}

func (v *ValueInference) shownSeen(t Ty, seen map[string]bool) Ty {
	if v.Checker == nil {
		return t
	}
	return types.MapTy(t, func(u Ty) (Ty, bool) {
		r, ok := u.(RuleTy)
		if !ok || seen[r.Name] {
			return nil, false
		}
		if rl := v.Checker.ByName[r.Name]; rl == nil || rl.Where == "" {
			return nil, false
		}
		next := maps.Clone(seen)
		if next == nil {
			next = map[string]bool{}
		}
		next[r.Name] = true
		return v.shownSeen(v.ruleValue(r.Name), next), true
	})
}

// resolve maps a type expression of the grammar to the value model.
func (v *ValueInference) resolve(t ast.TypeExpr) Ty {
	k := &TypeResolver{Checker: v.Checker}
	return k.Resolve(t)
}

// uncertain reports whether a value of type t may be one the value types do not know yet (tyAny),
// in its parts or in the captures of a node, so that a typed location checks it at run time.
func (v *ValueInference) uncertain(t Ty) bool {
	return v.uncertainIn(t, newKnownParts())
}

// uncertainIn is uncertain with the answers known of the parts.
func (v *ValueInference) uncertainIn(t Ty, known *knownParts) bool {
	return v.containsBasic(t, 0, false, true, known)
}

// knownParts records, for a capture's type (the T or Set of the capture held in one slot of a
// node type's captures) or a rule's type, the greatest depth at which containsBasic found no part
// of the type that is not known in it, in a search of uncertain, and for a capture's type and the
// capture type of a target (capPair), the greatest depth at which needsCastAt found no need of a
// cast. The captures of a node type have the types of the node's parts, so a node type nested in
// captures n deep holds 2^n paths to its innermost parts: the record bounds the searches of each
// slot by the depth limit instead, since each one starts deeper than the last. A search from a
// smaller depth stops at the limit later, so it finds no such part either, and the record answers
// it. searched counts the types that the searches visited, which the tests bound.
type knownParts struct {
	depth    map[any]int
	searched int
}

// newKnownParts returns an empty record.
func newKnownParts() *knownParts {
	return &knownParts{depth: map[any]int{}}
}

// capSlot names the type of the capture held in one slot of a node type's captures: its T, or its
// Set when set is true. A type is not changed once it is built, so the slot holds the same type
// for the whole search.
type capSlot struct {
	c   *CapIndex
	set bool
}

// needsCast reports whether a value of type t, which is assignable to target, may still not fit it
// because t is not known well enough where target is more specific: the value must be cast.
func (v *ValueInference) needsCast(t, target Ty) bool {
	known := newKnownParts()
	return v.uncertainIn(t, known) && v.needsCastAt(t, target, 0, known)
}

// needsCastAt follows t and target down to the parts of t that are not known: a part needs the cast
// where target is more specific than _ (or unknown) at its place. A join needs it where one of its
// types does, and a value fits a join, or an optional type, without it where it fits one of its
// types without it. A node fits node[_] whatever its value, an unnamed node fits a node type without
// a name where its value fits the type's value and its captures fit the type's captures
// (capsNeedCast), and lists, optional values and tuples fit where their elements do.
func (v *ValueInference) needsCastAt(t, target Ty, depth int, known *knownParts) bool {
	known.searched++
	if depth > 32 || !v.uncertainIn(t, known) {
		return depth > 32
	}
	if b, ok := target.(BasicTy); ok {
		return b != TyAny && b != TyTop
	}
	s := v.Expand(t)
	if j, ok := s.(JoinTy); ok {
		for _, a := range j.Alts {
			if v.needsCastAt(a, target, depth+1, known) {
				return true
			}
		}
		return false
	}
	switch target := target.(type) {
	case JoinTy:
		for _, a := range target.Alts {
			if v.assignable(s, a) && !v.needsCastAt(s, a, depth+1, known) {
				return false
			}
		}
	case OptTy:
		if o, ok := s.(OptTy); ok {
			return v.needsCastAt(o.Elem, target.Elem, depth+1, known)
		}
		return v.needsCastAt(s, target.Elem, depth+1, known)
	case ListTy:
		if l, ok := s.(ListTy); ok {
			return v.needsCastAt(l.Elem, target.Elem, depth+1, known)
		}
	case TupleTy:
		if u, ok := s.(TupleTy); ok && len(u.Elems) == len(target.Elems) {
			for i := range u.Elems {
				if v.needsCastAt(u.Elems[i], target.Elems[i], depth+1, known) {
					return true
				}
			}
			return false
		}
	case NodeTy:
		if n, ok := s.(NodeTy); ok && n.Name == "" && target.Name == "" {
			if anyNode(target) {
				return false
			}
			return v.needsCastAt(v.nodeValue(n), v.nodeValue(target), depth+1, known) || v.capsNeedCast(n.Caps, target.Caps, depth+1, known)
		}
	}
	return true
}

// narrowable reports whether a value of type t, which does not fit a location, may do so once it
// is cast: its type is not known (tyAny) or not specific (tyTop) in some part.
func (v *ValueInference) narrowable(t Ty) bool {
	return v.containsBasic(t, 0, true, true, nil)
}

// castHint is the hint appended to the message about a value of type t that does not fit a
// location of type target, if a cast may make it fit, and "" otherwise.
func (v *ValueInference) castHint(t Ty, target any) string {
	// A type that nests without end, as the type of a recursive rule does, is known: only a part
	// of type _ or unknown makes the hint true.
	if !v.narrowable(t) || !v.containsBasic(t, 0, true, false, nil) {
		return ""
	}
	// No cast helps a value whose known parts cannot be the target's.
	if tt, ok := target.(Ty); ok && !v.couldFit(t, tt, 0) {
		return ""
	}
	return fmt.Sprintf(": the type of the value is not known; convert it with a cast, as in value.(%v)", target)
}

// couldFit reports whether a value of type s may be a value of the type target once its unknown
// parts (of type _ or unknown) are known: it is false where a part of s that is known has the shape
// of no part of target at its place, a node where target has only a list and an int, for example, so
// that no cast succeeds. Types that it does not compare count as fitting.
func (v *ValueInference) couldFit(s, target Ty, depth int) bool {
	if depth > 32 {
		return true
	}
	s, target = v.Expand(s), v.Expand(target)
	if b, ok := s.(BasicTy); ok && (b == TyAny || b == TyTop) {
		return true
	}
	if b, ok := target.(BasicTy); ok && (b == TyAny || b == TyTop) {
		return true
	}
	if j, ok := target.(JoinTy); ok {
		return slices.ContainsFunc(j.Alts, func(a Ty) bool { return v.couldFit(s, a, depth+1) })
	}
	if j, ok := s.(JoinTy); ok {
		return slices.ContainsFunc(j.Alts, func(a Ty) bool { return v.couldFit(a, target, depth+1) })
	}
	if o, ok := target.(OptTy); ok {
		if s == Ty(TyNil) {
			return true
		}
		if so, ok := s.(OptTy); ok {
			s = v.Expand(so.Elem)
		}
		return v.couldFit(s, o.Elem, depth+1)
	}
	if o, ok := s.(OptTy); ok {
		return v.couldFit(o.Elem, target, depth+1)
	}
	switch s := s.(type) {
	case BasicTy:
		if s == types.TyNever || s == TyNode {
			return true // a node fits where a node does, and nothing fits nowhere
		}
		switch target.(type) {
		case BasicTy:
			return s == target
		case ListTy, TupleTy, NodeTy:
			return false
		}
	case ListTy:
		switch target := target.(type) {
		case ListTy:
			return v.couldFit(s.Elem, target.Elem, depth+1)
		case BasicTy, TupleTy, NodeTy:
			return false
		}
	case TupleTy:
		switch target := target.(type) {
		case TupleTy:
			// A tuple of another length is not compared: the value model has tuples that a cast
			// reads as another shape (the node of a sequence whose one item is a sequence).
			return len(s.Elems) != len(target.Elems) || v.couldFitAll(s.Elems, target.Elems, depth+1)
		case BasicTy, ListTy, NodeTy:
			return false
		}
	case NodeTy:
		switch target := target.(type) {
		case NodeTy:
			return (s.Name == "" || target.Name == "" || s.Name == target.Name) && v.couldFit(s.Value, target.Value, depth+1)
		case BasicTy:
			return target == TyNode
		case ListTy, TupleTy:
			return false
		}
	}
	return true
}

// couldFitAll reports whether each type of ss could fit the type of ts at its place.
func (v *ValueInference) couldFitAll(ss, ts []Ty, depth int) bool {
	for i := range ss {
		if !v.couldFit(ss[i], ts[i], depth) {
			return false
		}
	}
	return true
}

// containsBasic reports whether t has a part of type tyAny, or also of tyTop if top is set, where the
// parts of a node are those of its value and, if known is not nil, the types of its captures. A
// type nested deeper than the limit is taken to have such a part if deep is set. known, which
// needs deep, records the types of captures and rules found without such a part (knownParts).
func (v *ValueInference) containsBasic(t Ty, depth int, top, deep bool, known *knownParts) bool {
	if known != nil {
		known.searched++
	}
	if depth > 32 {
		return deep
	}
	r, isRule := t.(RuleTy)
	if isRule && known != nil {
		if d, ok := known.depth[r]; ok && depth <= d {
			return false
		}
	}
	found := v.containsBasicIn(v.Expand(t), depth, top, deep, known)
	if isRule && known != nil && !found {
		known.depth[r] = max(known.depth[r], depth)
	}
	return found
}

// containsBasicIn is containsBasic on the parts of t, which Expand returned.
func (v *ValueInference) containsBasicIn(t Ty, depth int, top, deep bool, known *knownParts) bool {
	switch t := t.(type) {
	case BasicTy:
		return t == TyAny || top && t == TyTop
	case ListTy:
		return v.containsBasic(t.Elem, depth+1, top, deep, known)
	case OptTy:
		return v.containsBasic(t.Elem, depth+1, top, deep, known)
	case NodeTy:
		// The value first: it holds the parts that the captures hold, deeper, so the captures
		// that follow find their types recorded.
		if v.containsBasic(t.Value, depth+1, top, deep, known) {
			return true
		}
		if known == nil {
			return false
		}
		for i := range t.Caps {
			c := &t.Caps[i]
			if v.capContainsBasic(capSlot{c, false}, c.T, depth+1, top, deep, known) ||
				c.Maybe && v.capContainsBasic(capSlot{c, true}, c.Set, depth+1, top, deep, known) {
				return true
			}
		}
		return false
	case JoinTy:
		return slices.ContainsFunc(t.Alts, func(a Ty) bool { return v.containsBasic(a, depth+1, top, deep, known) })
	case TupleTy:
		return slices.ContainsFunc(t.Elems, func(a Ty) bool { return v.containsBasic(a, depth+1, top, deep, known) })
	}
	return false
}

// capContainsBasic is containsBasic on the type t of the capture in slot, answered from known
// where a search from the same or a greater depth found no such part.
func (v *ValueInference) capContainsBasic(slot capSlot, t Ty, depth int, top, deep bool, known *knownParts) bool {
	if d, ok := known.depth[slot]; ok && depth <= d {
		return false
	}
	if v.containsBasic(t, depth, top, deep, known) {
		return true
	}
	known.depth[slot] = max(known.depth[slot], depth)
	return false
}

// checkResult rejects a value of type t that a rule or Operators Rule line (key) of rule rd
// produces when t is not known well enough to prove it fits the rule's declared type: the value
// must be converted explicitly.
func (v *ValueInference) checkResult(key any, rd *ast.RuleDef, t Ty) {
	if rd.Type == nil || !v.uncertain(t) {
		return
	}
	d := v.resolve(rd.Type)
	if dn, ok := v.Checker.convertsResult(key, rd); ok {
		d = dn.Underlying() // checked before it is converted
	}
	if NewFieldType(d) == nil || !v.needsCast(t, d) {
		return // every value fits
	}
	var pos ast.Pos
	if k, ok := key.(interface{ Diagnostic() ast.Pos }); ok {
		pos = k.Diagnostic()
	}
	v.errorf(pos, "cannot use %s as %s in result of rule %s: the type of the value is not known; convert it with a cast, as in value.(%s)", v.display(t), d, rd.Name, d)
}

// declared checks the value t of the rule rd against its declared type, which is then the rule's
// type. A declared node[T] keeps the inferred captures, which a type expression cannot write.
func (v *ValueInference) declared(rd *ast.RuleDef, t Ty) Ty {
	if rd.Type == nil {
		return t
	}
	d := v.resolve(rd.Type)
	if dn, ok := v.Checker.RuleNodeType(rd); ok {
		// The rule converts its value to its named node type.
		if !v.convertible(t, dn) {
			v.errorf(rd.Diagnostic(), "rule %s produces %s, which cannot be converted to %s", rd.Name, v.display(t), dn)
			return dn
		}
		v.checkResult(rd, rd, t)
		return dn
	}
	if !v.assignable(t, d) {
		v.errorf(rd.Diagnostic(), "rule %s produces %s, which is not assignable to %s%s", rd.Name, v.display(t), d, v.castHint(t, d))
		return d
	}
	if _, ok := rd.Expr.(*ast.OperatorsRule); !ok || rd.Action != nil {
		v.checkResult(rd, rd, t)
	}
	if dn, ok := d.(NodeTy); ok && dn.Name == "" && !anyNode(d) && len(dn.Caps) == 0 {
		if tn, ok := v.Expand(t).(NodeTy); ok {
			return NodeTy{Value: dn.Value, Caps: tn.Caps}
		}
	}
	return d
}

// Expand returns t with rule types replaced by the rules' value types, at the top level and in
// the arguments of joins and optional types.
func (v *ValueInference) Expand(t Ty) Ty {
	return v.expandSeen(t, nil)
}

// expandSeen is expand inside the rules seen. A chain of rules that only refer to each other has
// no value.
func (v *ValueInference) expandSeen(t Ty, seen map[string]bool) Ty {
	for {
		switch u := t.(type) {
		case RuleTy:
			if seen[u.Name] {
				return TyBottom
			}
			if seen == nil {
				seen = map[string]bool{}
			}
			seen[u.Name] = true
			t = v.ruleValue(u.Name)
			continue
		case JoinTy:
			alts := make([]Ty, len(u.Alts))
			for i, a := range u.Alts {
				alts[i] = v.expandSeen(a, maps.Clone(seen))
			}
			return Vjoin(alts...)
		case OptTy:
			return types.Vopt(v.expandSeen(u.Elem, seen))
		}
		return t
	}
}

// display returns t as a diagnostic prints it: expanded at the top level, with a reference to a
// rule that declares a type, at any depth, replaced by that type. A reference to a rule without a
// declared type keeps the rule's name.
func (v *ValueInference) display(t Ty) Ty {
	return types.MapTy(v.Expand(t), func(u Ty) (Ty, bool) {
		r, ok := u.(RuleTy)
		if !ok {
			return nil, false
		}
		if rd := v.Rules[r.Name]; rd != nil && rd.Type != nil {
			return v.resolve(rd.Type), true
		}
		return nil, false
	})
}

// alts returns the arguments of the expanded join t, or t itself.
func (v *ValueInference) alts(t Ty) []Ty {
	if u, ok := v.Expand(t).(JoinTy); ok {
		return u.Alts
	}
	return []Ty{v.Expand(t)}
}

// everyAlt reports whether ok holds for every argument of the expanded join t, looking through
// optional types. nil, unknown values and _|_ are accepted.
func (v *ValueInference) everyAlt(t Ty, ok func(Ty) bool) bool {
	for _, x := range v.alts(t) {
		if o, isOpt := x.(OptTy); isOpt {
			if !v.everyAlt(o.Elem, ok) {
				return false
			}
			continue
		}
		if x != TyNil && x != TyAny && x != TyBottom && !ok(x) {
			return false
		}
	}
	return true
}

// assignable reports whether a value of type s fits a location of type d. Subtyping is minimal:
// _|_ <= T <= _, T <= *T, nil <= *T, a join argument is below its join, lists, optional types
// and nodes are covariant, tuples are covariant element-wise, and structs compare by identity.
// node[_] is every node, and nodes whose captures differ are distinct.
func (v *ValueInference) assignable(s, d Ty) bool {
	s = v.Expand(s)
	if s == TyAny || d == TyAny || d == TyTop || s == TyBottom {
		return true
	}
	if u, ok := s.(JoinTy); ok {
		for _, a := range u.Alts {
			if !v.assignable(a, d) {
				return false
			}
		}
		return true
	}
	if o, ok := d.(OptTy); ok {
		if s == TyNil {
			return true
		}
		if so, ok := s.(OptTy); ok {
			return v.assignable(so.Elem, o.Elem)
		}
		return v.assignable(s, o.Elem)
	}
	if u, ok := d.(JoinTy); ok {
		for _, a := range u.Alts {
			if v.assignable(s, a) {
				return true
			}
		}
		return false
	}
	switch d := d.(type) {
	case ListTy:
		sl, ok := s.(ListTy)
		return ok && v.assignable(sl.Elem, d.Elem)
	case TupleTy:
		st, ok := s.(TupleTy)
		if !ok || len(st.Elems) != len(d.Elems) {
			return false
		}
		for i := range st.Elems {
			if !v.assignable(st.Elems[i], d.Elems[i]) {
				return false
			}
		}
		return true
	case NodeTy:
		sn, ok := s.(NodeTy)
		if !ok {
			return false
		}
		if d.Name != "" {
			// A named node type takes only its own values; others need a conversion.
			return sn.Name == d.Name
		}
		if anyNode(d) {
			return true
		}
		// A node type written in the grammar has no captures and takes nodes with any. An inferred
		// one takes the nodes that locate the same captures, each of a type assignable to its own.
		return (len(d.Caps) == 0 || v.capsAssignable(sn.Caps, d.Caps)) && v.assignable(v.nodeValue(sn), v.nodeValue(d))
	}
	if d == TyErr && s == TyMissing {
		return true // a missing token is an error value
	}
	return s == d
}

// capsAssignable reports whether a node with the captures s is a node with the captures d: they
// locate the same captures, and each capture of s has a type assignable to that of d, both as it
// may be read and as it is when it is made, and is always made where d says so.
func (v *ValueInference) capsAssignable(s, d []CapIndex) bool {
	if !types.SameCaps(s, d) {
		return false
	}
	for i := range s {
		if s[i].Maybe && !d[i].Maybe || !v.assignable(s[i].T, d[i].T) || !v.assignable(setType(s[i]), setType(d[i])) {
			return false
		}
	}
	return true
}

// capsNeedCast reports whether the captures s of a node need a cast to be the captures d of a node
// type: a capture of a type that is not known where d's capture is more specific, when it is made
// or not. A node type without captures asks nothing of them (assignable).
func (v *ValueInference) capsNeedCast(s, d []CapIndex, depth int, known *knownParts) bool {
	if len(d) == 0 || !types.SameCaps(s, d) {
		return false
	}
	for i := range s {
		if v.capNeedsCast(capPair{&s[i], &d[i], false}, s[i].T, d[i].T, depth, known) ||
			v.capNeedsCast(capPair{&s[i], &d[i], true}, setType(s[i]), setType(d[i]), depth, known) {
			return true
		}
	}
	return false
}

// capPair names the types of the captures held in a slot of a node type's captures and in the
// slot of the target's captures that it must fit: their Ts, or their Set types when set is true.
type capPair struct {
	s, d *CapIndex
	set  bool
}

// capNeedsCast is needsCastAt on the types t and target of the captures in pair, answered from
// known where a search from the same or a greater depth found that they need no cast: a search
// from a smaller depth stops at the limit later, so it finds no need either. As for uncertain
// (knownParts), the captures repeat the node's parts, which needsCastAt has followed in the value.
func (v *ValueInference) capNeedsCast(pair capPair, t, target Ty, depth int, known *knownParts) bool {
	if d, ok := known.depth[pair]; ok && depth <= d {
		return false
	}
	if v.needsCastAt(t, target, depth, known) {
		return true
	}
	known.depth[pair] = max(known.depth[pair], depth)
	return false
}

// anyNode reports whether t is node[_], the type of every node.
func anyNode(t Ty) bool {
	n, ok := t.(NodeTy)
	return ok && n.Value == TyTop && len(n.Caps) == 0 && n.Name == ""
}

// convertNew returns the type of the node type constructor t, N{x}, which converts x to the
// named node type n.
func (v *ValueInference) convertNew(t *ast.Constructor, n NodeTy, env *valueEnv) Ty {
	for _, fi := range t.Fields {
		v.actionExpr(fi.Value, env)
	}
	args := make([]Ty, len(t.Args))
	for i, x := range t.Args {
		args[i] = v.actionExpr(x, env)
	}
	if len(t.Fields) != 0 || len(t.Args) != 1 {
		return n // reported where the constructor is checked (Compiler.CheckActionExpr)
	}
	x := args[0]
	if v.rec != nil && !v.Quiet {
		v.rec.Proven[t] = v.convertible(x, n) && !v.needsCast(x, n.Underlying())
	}
	if !v.convertible(x, n) {
		v.errorf(t.Diagnostic(), "cannot convert %s to %s%s", v.display(x), n, v.castHint(x, n.Underlying()))
	} else if v.needsCast(x, n.Underlying()) {
		v.errorf(t.Diagnostic(), "cannot convert %s to %s: the type of the value is not known; convert it with a cast first, as in %s{value.(%s)}", v.display(x), n, t.Type, n.Underlying())
	}
	return n
}

// convertible reports whether a value of type s converts to the named node type d: every value of
// s is a node, named or not, whose underlying node type is assignable to that of d. A value not
// known statically is checked when it is converted.
func (v *ValueInference) convertible(s Ty, d NodeTy) bool {
	under := d.Underlying()
	for _, x := range v.alts(s) {
		switch x := x.(type) {
		case NodeTy:
			if !v.assignable(NodeTy{Value: v.nodeValue(x), Caps: x.Caps}, under) {
				return false
			}
		case NamedTy:
			return false // a struct or Missing is no node of a named node type's underlying type
		default:
			if x != TyAny && x != TyBottom {
				return false
			}
		}
	}
	return true
}

// nodeValue returns the type of the value of a node of type n. The value of a named node type is
// read from its definition, which also gives the value of the type where it occurs inside itself.
func (v *ValueInference) nodeValue(n NodeTy) Ty {
	return v.Checker.nodeValueOf(n)
}

// nodeValueOf returns the type of the value of a node of type n, reading the value of a named
// node type from its definition.
func (c *Checker) nodeValueOf(n NodeTy) Ty {
	if n.Name != "" {
		if d, ok := c.NodeTypeOf(n.Name); ok {
			return d.Value
		}
	}
	return n.Value
}

// NodeTypeOf returns the named node type that the type name names, through aliases. Its value is
// resolved once and cached.
func (c *Checker) NodeTypeOf(name string) (NodeTy, bool) {
	switch c.typeDecls()[name].(type) {
	case *ast.TypeDef, *ast.TypeAlias:
	default:
		return NodeTy{}, false
	}
	if c, ok := c.nodeTypeCache.Load(name); ok {
		n, ok := c.(NodeTy)
		return n, ok
	}
	k := &TypeResolver{Checker: c}
	n, ok := k.ResolveNamed(name, ast.Pos{}).(NodeTy)
	if !ok || n.Name == "" {
		c.nodeTypeCache.Store(name, false)
		return NodeTy{}, false
	}
	c.nodeTypeCache.Store(name, n)
	return n, true
}

// RuleNodeType returns the named node type that the value of rule rd is converted to: its declared
// type, through aliases, when that is exactly a named node type. An Operators Rule without a
// whole-rule action converts the nodes of its operators instead (OperatorsNodeType), never its
// value as a whole; with one, it converts the action's result, as an ordinary rule does.
func (c *Checker) RuleNodeType(rd *ast.RuleDef) (NodeTy, bool) {
	if _, ok := rd.Expr.(*ast.OperatorsRule); ok && rd.Action == nil {
		return NodeTy{}, false
	}
	return c.declaredNodeType(rd)
}

// OperatorsNodeType returns the named node type that every operator node of the Operators Rule
// rd is converted to: the rule's declared type, through aliases, when that is exactly a named node
// type and the rule has no whole-rule action, whose result the declared type describes instead.
// The values of its operand lines are not converted.
func (c *Checker) OperatorsNodeType(rd *ast.RuleDef) (NodeTy, bool) {
	if _, ok := rd.Expr.(*ast.OperatorsRule); !ok || rd.Action != nil {
		return NodeTy{}, false
	}
	return c.declaredNodeType(rd)
}

// declaredNodeType returns the named node type that is the declared type of rule rd, through
// aliases.
func (c *Checker) declaredNodeType(rd *ast.RuleDef) (NodeTy, bool) {
	if rd.Type == nil {
		return NodeTy{}, false
	}
	k := &TypeResolver{Checker: c}
	n, ok := k.Resolve(rd.Type).(NodeTy)
	return n, ok && n.Name != ""
}

// convertsResult reports whether the value that key produces (see checkInfo.results) is converted
// to a named node type, which its run-time check then sees converted: a rule's value, or the value
// of an operator of an Operators Rule.
func (c *Checker) convertsResult(key any, rd *ast.RuleDef) (NodeTy, bool) {
	switch key.(type) {
	case *ast.RuleDef:
		if key == any(rd) {
			return c.RuleNodeType(rd)
		}
	case *ast.OperatorsRuleOperator:
		return c.OperatorsNodeType(rd)
	}
	return NodeTy{}, false
}

// actionExpr returns the type of the value expression t.
func (v *ValueInference) actionExpr(t ast.ActionExpr, env *valueEnv) Ty {
	r := v.actionExprType(t, env)
	if v.rec != nil && !v.Quiet {
		v.rec.ActionExprs[t] = r
	}
	return r
}

func (v *ValueInference) actionExprType(t ast.ActionExpr, env *valueEnv) Ty {
	v.control.Poll()
	switch t := t.(type) {
	case *ast.ActionGroup:
		return v.actionExpr(t.Action, env)
	case *ast.IntLit:
		return TyInt
	case *ast.StringLit:
		return TyString
	case *ast.BoolLit:
		return TyBool
	case *ast.NilLit:
		return TyNil
	case *ast.CaptureRef:
		if lt, ok := env.locals[t.Name]; ok {
			return lt
		}
		if ct, ok := CapType(env.caps, t.Name); ok {
			return ct
		}
		// Undefined captures were reported when names were resolved; this one has no value.
		v.errorf(t.Diagnostic(), "$%s has no value in its scope", t.Name)
		return TyAny
	case *ast.VarRef:
		if d := v.Checker.Vars.Lookup(t.Name); d != nil {
			return d.Typ
		}
		return TyAny // an undeclared variable was reported when names were resolved
	case *ast.FieldAccess:
		return v.member(v.actionExpr(t.X, env), t)
	case *ast.Constructor:
		if nt, ok := v.Checker.NodeTypeOf(t.Type); ok {
			return v.convertNew(t, nt, env)
		}
		for _, x := range t.Args {
			v.actionExpr(x, env)
		}
		name, st := v.Checker.StructType(t.Type)
		for _, fi := range t.Fields {
			vt := v.actionExpr(fi.Value, env)
			if st == nil {
				continue
			}
			if f := FieldOf(st, fi.Name); f != nil {
				if ft := v.resolve(f.Type); ft == TyBottom {
					// A field without values is reported where it is declared.
				} else if !v.assignable(vt, ft) {
					v.errorf(fi.Diagnostic(), "cannot use %s as %s in field %s of %s%s", v.display(vt), ft, fi.Name, t.Type, v.castHint(vt, ft))
				} else if NewFieldType(ft) != nil && v.needsCast(vt, ft) {
					v.errorf(fi.Diagnostic(), "cannot use %s as %s in field %s of %s: the type of the value is not known; convert it with a cast, as in value.(%s)", v.display(vt), ft, fi.Name, t.Type, ft)
				}
			}
		}
		if st == nil {
			return TyAny
		}
		v.unsetFields(t, st)
		return NamedTy{Name: name, Kind: 's'}
	case *ast.TupleLit:
		elems := make([]Ty, len(t.Elems))
		for i, x := range t.Elems {
			elems[i] = v.actionExpr(x, env)
		}
		return TupleTy{Elems: elems}
	case *ast.ListConstructor:
		elem := v.resolve(t.Elem)
		for _, item := range t.Items {
			it := v.actionExpr(item, env)
			// An element that is not known is an error even in []_{...}; a part that is not
			// known, also inside a node, needs a cast where elem is more specific than _ there.
			if elem != TyAny && (v.unknown(it) || v.needsCast(it, elem)) || !v.assignable(it, elem) {
				v.errorf(ActionExprPos(item, t.Diagnostic()), "cannot use %s as %s in list constructor%s", v.display(it), elem, v.castHint(it, elem))
			}
		}
		return ListTy{Elem: elem}
	case *ast.Call:
		return v.call(t, env)
	case *ast.Cast:
		x, to := v.actionExpr(t.X, env), v.resolve(t.Type)
		if to != TyBottom && !v.overlaps(x, to, 0) { // a cast to _|_ is reported where names are resolved
			v.errorf(t.Diagnostic(), "cannot cast %s to %s", v.display(x), to)
		}
		return to
	case *ast.Lambda:
		v.errorf(ast.Pos{}, "functions can only be passed to filter, foldl, foldr, or map")
		return TyAny
	case *ast.Unary:
		x := v.actionExpr(t.X, env)
		want := TyInt
		if t.Op == "!" {
			want = TyBool
		}
		if !v.assignable(x, want) {
			v.errorf(t.Diagnostic(), "invalid operand %s for unary %s", v.display(x), t.Op)
		}
		return want
	case *ast.Binary:
		return v.binary(t, env)
	}
	// Bindings are checked with the predicates that make them, and statement blocks are rejected
	// when the program is compiled.
	return TyAny
}

func (v *ValueInference) binary(t *ast.Binary, env *valueEnv) Ty {
	l, r := v.actionExpr(t.L, env), v.actionExpr(t.R, env)
	both := func(want Ty) bool { return v.assignable(l, want) && v.assignable(r, want) }
	bad := func() Ty {
		v.errorf(t.Diagnostic(), "invalid operands %s and %s for %s", v.display(l), v.display(r), t.Op)
		return TyAny
	}
	switch t.Op {
	case "[]":
		return v.index(l, r, t)
	case "==", "!=":
		v.checkComparison(t, l, r)
		return TyBool
	case "&&", "||":
		if !both(TyBool) {
			return bad()
		}
		return TyBool
	case "<", "<=", ">", ">=":
		if !both(TyInt) && !both(TyString) {
			return bad()
		}
		return TyBool
	case "+":
		if v.Expand(l) == TyAny || v.Expand(r) == TyAny {
			return TyAny
		}
		// A value of type _|_ is assignable to both int and string. When both operands have no value
		// yet, as the values of a rule that its own action reads before its other alternatives
		// give it a type, the sum is as open as they are; settling it as int here would make the
		// rule produce int | string. The type of the operands settles it on a later round.
		if v.Expand(l) == TyBottom && v.Expand(r) == TyBottom {
			return TyBottom
		}
		if both(TyInt) {
			return TyInt
		}
		if both(TyString) {
			return TyString
		}
		return bad()
	}
	if !both(TyInt) {
		return bad()
	}
	return TyInt
}

// comparisonHint is added to the diagnostic about comparing a node or another structured value,
// which == and != do not compare (see Operators in the language specification). The run-time
// error has the same text.
const comparisonHint = "nodes and other structured values cannot be compared; use text(x), or .Start and .End"

// valueKinds is what a value of some type can be, for the operands of == and !=.
type valueKinds struct {
	scalars    map[BasicTy]bool // int, string and bool
	nilOK      bool             // nil, also as an optional value
	structured bool             // a node, struct, list, tuple or error
	unknown    bool             // not known statically: checked at run time
}

// kindsOf adds to k the kinds that a value of type t can have.
func (v *ValueInference) kindsOf(t Ty, k *valueKinds, depth int) {
	if depth > 32 {
		k.unknown = true
		return
	}
	switch u := v.Expand(t).(type) {
	case JoinTy:
		for _, a := range u.Alts {
			v.kindsOf(a, k, depth+1)
		}
	case OptTy:
		k.nilOK = true
		v.kindsOf(u.Elem, k, depth+1)
	case BasicTy:
		switch u {
		case TyInt, TyString, TyBool:
			k.scalars[u] = true
		case TyNil:
			k.nilOK = true
		case TyBottom:
		case TyAny, TyTop:
			k.unknown = true
		default: // node, and the error of a recovered expression
			k.structured = true
		}
	default:
		k.structured = true
	}
}

// checkComparison reports the operands of == or != that may not be comparable: == and != compare
// ints, strings and bools of one type, and any value with nil, so every value other than nil that
// one operand may have must be of the one scalar type of every such value of the other. Only an
// operand of the type that is not known or of _, or nested too deep to follow, is checked at run
// time.
func (v *ValueInference) checkComparison(t *ast.Binary, l, r Ty) {
	lk, rk := valueKinds{scalars: map[BasicTy]bool{}}, valueKinds{scalars: map[BasicTy]bool{}}
	v.kindsOf(l, &lk, 0)
	v.kindsOf(r, &rk, 0)
	if lk.unknown || rk.unknown {
		return
	}
	if len(lk.scalars) == 0 && !lk.structured || len(rk.scalars) == 0 && !rk.structured {
		return // a side that is only nil, or without values
	}
	if !lk.structured && !rk.structured && len(lk.scalars) == 1 && len(rk.scalars) == 1 {
		for s := range lk.scalars {
			if rk.scalars[s] {
				return
			}
		}
	}
	hint := ""
	if lk.structured || rk.structured {
		hint = ": " + comparisonHint
	}
	v.errorf(t.Diagnostic(), "invalid operands %s and %s for %s%s", v.display(l), v.display(r), t.Op, hint)
}

// index returns the type of x[i]: an element of a list or of a tuple. A node is indexed through
// its Value.
func (v *ValueInference) index(x, i Ty, t *ast.Binary) Ty {
	if !v.assignable(i, TyInt) {
		v.errorf(t.Diagnostic(), "index must be int, got %s", i)
	}
	var out []Ty
	var elems func(a Ty) bool
	elems = func(a Ty) bool {
		switch a := a.(type) {
		case ListTy:
			out = append(out, a.Elem)
			return true
		case TupleTy:
			if lit, ok := UngroupActionExpr(t.R).(*ast.IntLit); ok {
				if lit.Value < 0 || lit.Value >= len(a.Elems) {
					v.errorf(t.Diagnostic(), "index %d is out of range for %s", lit.Value, a)
					return false
				}
				out = append(out, a.Elems[lit.Value])
			} else {
				out = append(out, a.Elems...)
			}
			return true
		case NodeTy:
			// A node indexes the elements of its tuple or list value.
			for _, b := range v.alts(v.nodeValue(a)) {
				switch b.(type) {
				case ListTy, TupleTy:
				default:
					if b != TyAny && b != TyBottom {
						v.errorf(t.Diagnostic(), "cannot index %s", a)
						return false
					}
				}
				if !elems(b) {
					return false
				}
			}
			return true
		case BasicTy:
			switch a {
			case TyAny:
				out = append(out, TyAny)
				return true
			case TyBottom:
				return true
			}
		}
		v.errorf(t.Diagnostic(), "cannot index %s", a)
		return false
	}
	for _, a := range v.alts(x) {
		if !elems(a) {
			return TyAny
		}
	}
	return Vjoin(out...)
}

func UngroupActionExpr(t ast.ActionExpr) ast.ActionExpr {
	for {
		g, ok := t.(*ast.ActionGroup)
		if !ok {
			return t
		}
		t = g.Action
	}
}

// member returns the type of x.Name. On a join every argument must have the member, and the
// result is the join of their types (optional if a recovered value may be read); .$y needs every argument to capture y.
func (v *ValueInference) member(x Ty, m *ast.FieldAccess) Ty {
	x = v.Expand(x)
	if x == TyAny || x == TyBottom {
		v.noteMember(m, x == TyBottom)
		v.noteMayReadNode(m, x == TyAny)
		return x
	}
	switch m.Name {
	case "Source":
		v.errorf(m.Diagnostic(), "the source information of a node is not accessible from actions")
		return TyAny
	case "startPos", "endPos":
		v.errorf(m.Diagnostic(), ".%s is removed: use .Start or .End", m.Name)
		return TyInt
	case "children":
		v.errorf(m.Diagnostic(), ".children is removed: use .Value")
		return TyAny
	}
	if _, ok := x.(OptTy); ok {
		v.errorf(m.Diagnostic(), "cannot access .%s of %s: the value may be nil", m.Name, x)
		return TyAny
	}
	if name, ok := strings.CutPrefix(m.Name, "$"); ok {
		return v.captureAccess(x, name, m)
	}
	alts := v.alts(x)
	v.noteMayReadNode(m, slices.ContainsFunc(alts, func(a Ty) bool {
		_, node := a.(NodeTy)
		return node || a == TyAny
	}))
	v.noteMember(m, !slices.ContainsFunc(alts, func(a Ty) bool {
		_, node := a.(NodeTy)
		return !node && a != TyErr && a != TyMissing && a != TyBottom
	}))
	var found, missing []Ty
	recovered := false
	for _, a := range alts {
		n := len(found)
		switch a := a.(type) {
		case NodeTy:
			switch m.Name {
			case "Start", "End":
				found = append(found, TyInt)
			case "Value":
				found = append(found, v.nodeValue(a))
			}
		case BasicTy:
			switch {
			case a == TyAny:
				return TyAny
			case a == TyErr:
				found = append(found, recoveredMember(m.Name, false)...)
			}
		case NamedTy:
			if a == TyMissing {
				found = append(found, recoveredMember(m.Name, true)...)
			}
			if st, ok := v.Checker.typeDecls()[a.Name].(*ast.TypeDef); ok {
				if f := FieldOf(st, m.Name); f != nil {
					found = append(found, v.resolve(f.Type))
				}
			}
		}
		if len(found) == n && a != TyBottom {
			if a == TyErr || a == TyMissing {
				recovered = true // a recovered value reads as nil: the result is optional
			} else {
				missing = append(missing, a)
			}
		}
	}
	if len(found) == 0 {
		if n, ok := x.(NodeTy); ok && slices.ContainsFunc(n.Caps, func(c CapIndex) bool { return c.Name == m.Name }) {
			v.errorf(m.Diagnostic(), "%s has no field %s: read the capture with .$%s", x, m.Name, m.Name)
		} else {
			v.errorf(m.Diagnostic(), "%s has no field %s", x, m.Name)
		}
		return TyAny
	}
	if len(missing) > 0 {
		names := make([]string, len(missing))
		for i, a := range missing {
			names[i] = a.String()
		}
		v.errorf(m.Diagnostic(), "%s has no field %s in every member: %s lacks it; cast the value to a member that has it, as in x.(T).%s",
			x, m.Name, strings.Join(names, ", "), m.Name)
		return TyAny
	}
	if recovered {
		return types.Vopt(Vjoin(found...))
	}
	return Vjoin(found...)
}

// recoveredMember returns the type of the member name of a recovered value, an error value of recovery
// if missing is false and a missing token if it is true, none if the value has no such member: a recovered
// value is a node with a range and no value, so .Start and .End are ints and .Value is nil, and a missing
// token also has the string fields expected and message.
func recoveredMember(name string, missing bool) []Ty {
	switch name {
	case "Start", "End":
		return []Ty{TyInt}
	case "Value":
		return []Ty{TyNil}
	case "expected", "message":
		if missing {
			return []Ty{TyString}
		}
	}
	return nil
}

// noteMember records whether the member access m reads only members of nodes and recovered values
// (.Start, .End and .Value, and the fields expected and message of missing), never a struct field,
// which holds when every type its receiver may have is a node, a recovered value or _|_: an access
// typed several times (in a lambda body) must read such members every time.
func (v *ValueInference) noteMember(m *ast.FieldAccess, nodeOnly bool) {
	if v.nodeMembers == nil || v.Quiet {
		return
	}
	if prev, ok := v.nodeMembers[m]; ok && !prev {
		return
	}
	v.nodeMembers[m] = nodeOnly
}

// noteMayReadNode records, for the member access m, that its receiver may be a node or of unknown type (it is
// never cleared, also not while the checker is quiet: an access typed several times reads a node if any typing
// does).
func (v *ValueInference) noteMayReadNode(m *ast.FieldAccess, may bool) {
	if v.rec != nil && may {
		v.rec.MayReadNode[m] = true
	}
}

// mayBeStringNode reports whether a value of type t may be a string node: some alternative of it is a node whose
// value may be a string, or is not known.
func (v *ValueInference) mayBeStringNode(t Ty) bool {
	return slices.ContainsFunc(v.alts(t), func(x Ty) bool {
		switch x := x.(type) {
		case OptTy:
			return v.mayBeStringNode(x.Elem)
		case NodeTy:
			return slices.ContainsFunc(v.alts(x.Underlying().Value), func(e Ty) bool {
				switch e.(type) {
				case ListTy, TupleTy:
					return false
				}
				return true
			})
		}
		return x == TyAny
	})
}

// captureAccess returns the type of x.$name: every argument of x must be a node that captures
// name, and the type is the join of their capture types.
func (v *ValueInference) captureAccess(x Ty, name string, m *ast.FieldAccess) Ty {
	var found []Ty
	for _, a := range v.alts(x) {
		if a == TyAny {
			return TyAny
		}
		if a == TyBottom {
			continue
		}
		n, _ := a.(NodeTy)
		ct, ok := CapType(n.Caps, name)
		if !ok {
			v.errorf(m.Diagnostic(), "%s has no capture %s", a, name)
			return TyAny
		}
		found = append(found, ct)
	}
	return Vjoin(found...)
}

// CapType returns the type of the capture name in caps. A name captured several times in one
// match holds the last capture that matched, which may be any of them, so its type is the join of
// their types; it is not nil if one of them always matches.
func CapType(caps []CapIndex, name string) (Ty, bool) {
	var ts, sets []Ty
	always := false // some capture of the name is always made, so the name is always set
	for _, c := range caps {
		if c.Name == name {
			ts = append(ts, c.T)
			sets = append(sets, setType(c))
			always = always || !c.Maybe
		}
	}
	if len(ts) == 0 {
		return nil, false
	}
	if always {
		return Vjoin(sets...), true
	}
	return Vjoin(ts...), true
}

// elemOf returns the type of the elements that list functions read from x: the elements of a
// list, or of the list a node holds, as for the node of a repetition. nil has no elements.
func (v *ValueInference) elemOf(fn string, x Ty, pos ast.Pos) Ty {
	// An error value from recovery counts as an empty list for the list arguments of foldl,
	// foldr, map, filter and concat (spec/language/type-checking.md).
	t, ok := v.elemsOf(x)
	if !ok {
		v.errorf(pos, "%s: expected a list, got %s", fn, v.display(x))
		return TyAny
	}
	return t
}

// elemsOf returns the type of the elements of the list x, or false if x is not a list. An error
// value is the empty list.
func (v *ValueInference) elemsOf(x Ty) (Ty, bool) {
	switch x := v.Expand(x).(type) {
	case ListTy:
		return x.Elem, true
	case NodeTy:
		if l, ok := v.Expand(v.nodeValue(x)).(ListTy); ok {
			return l.Elem, true
		}
	case OptTy:
		return v.elemsOf(x.Elem)
	case JoinTy:
		ts := make([]Ty, len(x.Alts))
		for i, a := range x.Alts {
			t, ok := v.elemsOf(a)
			if !ok {
				return nil, false
			}
			ts[i] = t
		}
		return Vjoin(ts...), true
	case BasicTy:
		switch x {
		case TyAny:
			return TyAny, true
		case TyNil, TyBottom:
			return TyBottom, true
		case TyErr:
			return TyBottom, true
		}
	}
	return nil, false
}

// lambda returns the function argument of the call t with n parameters.
func (v *ValueInference) lambda(t *ast.Call, arg, n int) (*ast.Lambda, bool) {
	l, ok := t.Args[arg].(*ast.Lambda)
	if !ok || len(l.Params) != n {
		v.errorf(t.Diagnostic(), "%s: expected a function of %d parameters", t.Func, n)
		return nil, false
	}
	return l, true
}

// lambdaParam records the type elem of the parameter of the lambda l of map or filter.
func (v *ValueInference) lambdaParam(l *ast.Lambda, elem Ty) {
	if v.rec != nil && !v.Quiet {
		v.rec.LambdaParams[l] = v.Expand(elem)
	}
}

// unknown reports whether a value of type t may be one the value types do not know (tyAny), as
// itself or as an element of a list, an optional value or a join. A node is known to be a node.
func (v *ValueInference) unknown(t Ty) bool {
	for range 32 {
		switch u := v.Expand(t).(type) {
		case BasicTy:
			return u == TyAny
		case ListTy:
			t = u.Elem
			continue
		case OptTy:
			t = u.Elem
			continue
		case JoinTy:
			return slices.ContainsFunc(u.Alts, v.unknown)
		}
		return false
	}
	return true
}

// overlaps reports whether some value has both type a and type b, so that a cast from one to the
// other can succeed. Nodes overlap when their values may: the captures of a node are static and do
// not decide what a cast accepts. Lists overlap when their elements may, since an empty list has
// every list type, and a list node is cast to a list type through its list.
func (v *ValueInference) overlaps(a, b Ty, depth int) bool {
	if depth > 16 || v.assignable(a, b) || v.assignable(b, a) {
		return true
	}
	split := func(t Ty) []Ty {
		var out []Ty
		for _, x := range v.alts(t) {
			if o, ok := x.(OptTy); ok {
				out = append(out, v.alts(o.Elem)...)
				out = append(out, TyNil)
			} else {
				out = append(out, x)
			}
		}
		return out
	}
	for _, x := range split(a) {
		for _, y := range split(b) {
			if v.assignable(x, y) || v.assignable(y, x) {
				return true
			}
			_, okx := x.(ListTy)
			_, oky := y.(ListTy)
			if okx && oky {
				return true // both admit the empty list
			}
			xn, ok1 := x.(NodeTy)
			yn, ok2 := y.(NodeTy)
			if ok1 && ok2 && (xn.Name == "" || yn.Name == "" || xn.Name == yn.Name) && v.overlaps(v.nodeValue(xn), v.nodeValue(yn), depth+1) {
				return true
			}
			if _, list := y.(ListTy); ok1 && list && v.overlaps(xn.Value, y, depth+1) {
				return true
			}
			if _, list := x.(ListTy); ok2 && list && v.overlaps(x, yn.Value, depth+1) {
				return true
			}
		}
	}
	return false
}

func (v *ValueInference) call(t *ast.Call, env *valueEnv) Ty {
	if n, ok := builtins[t.Func]; !ok || n >= 0 && n != len(t.Args) {
		return TyAny // reported when the action is compiled
	}
	arg := func(i int) Ty { return v.actionExpr(t.Args[i], env) }
	switch t.Func {
	case "len":
		a := arg(0)
		if !v.everyAlt(a, func(x Ty) bool {
			switch x.(type) {
			case NodeTy, ListTy, TupleTy:
				return true
			}
			return x == TyString || x == TyErr || x == TyMissing
		}) {
			v.errorf(t.Diagnostic(), "len: invalid argument %s", a)
		}
		if v.rec != nil && v.mayBeStringNode(a) {
			v.rec.MayMeasureNode[t] = true // never cleared, as MayReadNode
		}
		return TyInt
	case "text":
		// text(x) is the input that node x spans, a recovered value among them; nil and strings are kept as
		// they are.
		a := arg(0)
		if !v.everyAlt(a, func(x Ty) bool {
			_, ok := x.(NodeTy)
			return ok || x == TyString || x == TyErr || x == TyMissing
		}) {
			v.errorf(t.Diagnostic(), "text: invalid argument %s", a)
		}
		return TyString
	case "foldl", "foldr":
		acc := arg(0)
		elem := v.elemOf(t.Func, arg(1), t.Diagnostic())
		l, ok := v.lambda(t, 2, 2)
		if !ok {
			return TyAny
		}
		// If the body's type does not fit the initial value's type, take the join and check again.
		// A body that fits only because a part of its type is not known, which assignable accepts
		// so that a typed location checks it at run time, may hold any value there: the accumulator
		// is then not known either.
		quietBody := func() Ty {
			saved := v.Quiet
			v.Quiet = true
			defer func() { v.Quiet = saved }()
			return v.actionExpr(l.Body, env.with(l.Params, []Ty{acc, elem}))
		}
		converged := false
		for range 3 {
			body := quietBody()
			fits := v.assignable(body, acc)
			if fits && v.needsCast(body, acc) {
				acc = TyAny
				continue
			}
			// The accumulator is stable when the body fits it, or when widening it adds nothing
			// (a rule type that assignable compares by name does not always fit its own value).
			widened := Vjoin(acc, body)
			if fits || types.Identical(widened, acc) {
				converged = true
				break
			}
			acc = widened
		}
		if !converged {
			// The last widening is checked as well, so that the parameters have the final type.
			if body := quietBody(); v.assignable(body, acc) && v.needsCast(body, acc) {
				acc = TyAny
			}
		}
		body := v.actionExpr(l.Body, env.with(l.Params, []Ty{acc, elem}))
		if !converged && !v.assignable(body, acc) && !types.Identical(Vjoin(acc, body), acc) {
			v.errorf(t.Diagnostic(), "%s: the accumulator type does not converge (the callback produces %s, which is not assignable to %s); cast the result of the callback", t.Func, body, acc)
		}
		return acc
	case "filter":
		elem := v.elemOf("filter", arg(0), t.Diagnostic())
		l, ok := v.lambda(t, 1, 1)
		if !ok {
			return TyAny
		}
		v.lambdaParam(l, elem)
		if body := v.actionExpr(l.Body, env.with(l.Params, []Ty{elem})); !v.assignable(body, TyBool) {
			v.errorf(t.Diagnostic(), "filter: predicate must produce a bool, got %s", body)
		}
		return ListTy{Elem: elem}
	case "map":
		elem := v.elemOf("map", arg(0), t.Diagnostic())
		l, ok := v.lambda(t, 1, 1)
		if !ok {
			return TyAny
		}
		v.lambdaParam(l, elem)
		return ListTy{Elem: v.actionExpr(l.Body, env.with(l.Params, []Ty{elem}))}
	case "list":
		ts := make([]Ty, len(t.Args))
		for i := range t.Args {
			ts[i] = arg(i)
		}
		return ListTy{Elem: Vjoin(ts...)}
	case "concat":
		ts := make([]Ty, len(t.Args))
		for i := range t.Args {
			ts[i] = v.elemOf("concat", arg(i), t.Diagnostic())
		}
		return ListTy{Elem: Vjoin(ts...)}
	}
	return TyAny
}

// madeBefore returns e for a predicate that runs where the captures named in made are certainly
// made and no other: a name in made holds the value of one of its captures, and any other may be
// nil.
func (e *valueEnv) madeBefore(made map[string]bool) *valueEnv {
	n := *e
	n.caps = slices.Clone(e.caps)
	for i, c := range n.caps {
		if made[c.Name] {
			n.caps[i].T, n.caps[i].Maybe, n.caps[i].Set = setType(c), false, nil
		} else {
			n.caps[i] = maybeCap(c)
		}
	}
	return &n
}
