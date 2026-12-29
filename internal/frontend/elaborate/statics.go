package elaborate

import (
	"slices"
	"strings"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// statics gives each of the rules whose value has a static value type (core.Static) the name of the type,
// and each whose value is a list of the type that some field has, or a node of one, the name of that type.
// It returns the static value types, with those of their fields, in the order of their names. specs are
// the type declarations of the grammar by name, which k resolves.
func statics[S any](rules []*core.Rule, specs map[string]S, k *check.TypeResolver) []*core.Static {
	s := &staticTypes{by: map[string]*core.Static{}, fields: func(name string) []*ast.Field {
		spec, ok := any(specs[name]).(*ast.TypeDef)
		if !ok {
			return nil
		}
		return check.DefFields(spec)
	}, resolve: k.Resolve}
	byName := ruleTypes(rules)
	for _, r := range rules {
		// A rule whose type is that of another rule, which it gives on, has the static type of that rule.
		if t, ok := r.Type.(types.Ty); ok {
			r.Static = s.of(valueOf(t, byName))
		} else {
			r.Static = s.of(r.Type)
		}
	}
	for _, r := range rules {
		l, ok := elementsOf(r.Type)
		if !ok {
			continue
		}
		if name := (types.ListTy{Elem: valueOf(l.Elem, byName)}).String(); s.by[name] != nil {
			r.List = name
		}
	}
	out := make([]*core.Static, 0, len(s.by))
	for _, t := range s.by {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b *core.Static) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// ruleTypes returns the value types of the rules by name.
func ruleTypes(rules []*core.Rule) map[string]types.Ty {
	byName := map[string]types.Ty{}
	for _, r := range rules {
		if t, ok := r.Type.(types.Ty); ok {
			byName[r.Name] = t
		}
	}
	return byName
}

// elementsOf returns the type of the list whose elements a value of the type t has: t itself, or the
// list that a node without captures and without a kind of its own holds.
func elementsOf(t core.Type) (types.ListTy, bool) {
	if n, ok := t.(types.NodeTy); ok && n.Name == "" && len(n.Caps) == 0 {
		t = n.Value
	}
	l, ok := t.(types.ListTy)
	return l, ok
}

// valueOf returns the type of the values of t: of a rule's name, the type of the rule in rules, and of a join, the
// join of the types of the values of its members (spec/language/type-checking.md, Rule call and `a / b`). A rule
// whose type reaches its own name again keeps that name there.
func valueOf(t types.Ty, rules map[string]types.Ty) types.Ty {
	return (&ruleValues{rules: rules, done: map[string]types.Ty{}, open: map[string]bool{}}).of(t)
}

// ruleValues resolves the names of rules in types (valueOf): done holds the resolved type of each rule, and open the
// rules whose types are being resolved.
type ruleValues struct {
	rules map[string]types.Ty
	done  map[string]types.Ty
	open  map[string]bool
}

func (v *ruleValues) of(t types.Ty) types.Ty {
	switch u := t.(type) {
	case types.RuleTy:
		if r, ok := v.done[u.Name]; ok {
			return r
		}
		if v.rules[u.Name] == nil || v.open[u.Name] {
			return t
		}
		v.open[u.Name] = true
		r := v.of(v.rules[u.Name])
		delete(v.open, u.Name)
		v.done[u.Name] = r
		return r
	case types.JoinTy:
		alts := make([]types.Ty, len(u.Alts))
		for i, a := range u.Alts {
			alts[i] = v.of(a)
		}
		return types.Vjoin(alts...)
	}
	return t
}

// staticTypes collects the static value types.
type staticTypes struct {
	by      map[string]*core.Static
	fields  func(name string) []*ast.Field
	resolve func(ast.TypeExpr) types.Ty
}

// field is of for the type t of a field of a struct type, where a list is a static value type too.
func (s *staticTypes) field(t core.Type) string {
	l, ok := t.(types.ListTy)
	if !ok {
		return s.of(t)
	}
	name := l.String()
	if s.by[name] == nil {
		x := &core.Static{Name: name, Type: t, List: true}
		s.by[name] = x
		x.Elem = s.of(l.Elem)
	}
	return name
}

// of returns the name of the static value type that t is, which it collects, or "" if t is none: an
// optional type is none, since its nil is no struct.
func (s *staticTypes) of(t core.Type) string {
	switch t := t.(type) {
	case types.NamedTy:
		if t.Kind != 's' {
			return ""
		}
		if s.by[t.Name] == nil {
			// The type is collected before its fields, which may have the type themselves.
			x := &core.Static{Name: t.Name, Type: t}
			s.by[t.Name] = x
			for _, f := range s.fields(t.Name) {
				x.Fields = append(x.Fields, core.StaticField{Name: f.Name, Static: s.field(s.resolve(f.Type))})
			}
		}
		return t.Name
	case types.NodeTy:
		if !stringNode(t) {
			return ""
		}
		name := t.Name
		if name == "" {
			name = core.PlainString
		}
		if s.by[name] == nil {
			s.by[name] = &core.Static{Name: name, String: true, Type: t}
		}
		return name
	case types.JoinTy:
		var members []string
		for _, a := range t.Alts {
			switch n := a.(type) {
			case types.NamedTy:
				if n.Kind != 's' {
					return ""
				}
				members = append(members, n.Name)
			case types.NodeTy:
				if !stringNode(n) || n.Name == "" {
					return ""
				}
				members = append(members, n.Name)
			default:
				return ""
			}
		}
		for _, a := range t.Alts {
			s.of(a)
		}
		name := t.String()
		if s.by[name] == nil {
			s.by[name] = &core.Static{Name: name, Members: members, Type: t}
		}
		return name
	}
	return ""
}

// stringNode reports whether t is a string node type: a node type whose value is a string and which has no
// captures, named or the plain node[string] (core.PlainString). A join holds only named ones.
func stringNode(t types.NodeTy) bool {
	return t.Value == types.TyString && len(t.Caps) == 0
}
