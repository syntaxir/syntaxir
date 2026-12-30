package print

import (
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
)

// untyped is the name in nestingTypes of the values without a static type: the nodes held as node[_] and every
// value that anyValue converts, which may hold any value of the grammar. No grammar type has this name.
const untyped = "_"

// nestingTypes returns the names of the types whose values can contain a value of the same type: struct types,
// named node types and untyped. Every way in which typed values nest without a bound passes through one of them,
// since every other type is written out in the type that holds it. It is empty for a grammar whose types bound the
// depth of its values.
//
// How deep a value of such a type gets is up to the input, and the nesting limit of a parse does not bound it: a
// left-recursive rule, a chain of left-associative operators and a fold nest values without nesting calls, and so
// does a call that the memo answers, whose value was built at another nesting. So the rules of the grammar do not
// narrow the set.
func (t *TypedGen) nestingTypes() map[string]bool {
	if t.nesting != nil {
		return t.nesting
	}
	// holds returns the names that a conversion to x reaches without passing through another name.
	var holds func(x types.Ty, out map[string]bool, rules map[string]bool)
	holds = func(x types.Ty, out, rules map[string]bool) {
		switch x := x.(type) {
		case types.BasicTy:
			switch x {
			case types.TyInt, types.TyString, types.TyBool, types.TyErr:
				return
			}
		case common.Vrule:
			if !rules[x.Name] {
				rules[x.Name] = true
				holds(t.Vres[x.Name], out, rules)
			}
			return
		case types.TupleTy:
			for _, e := range x.Elems {
				holds(e, out, rules)
			}
			return
		case types.ListTy:
			holds(x.Elem, out, rules)
			return
		case types.OptTy:
			holds(x.Elem, out, rules)
			return
		case types.NodeTy:
			if x.Name != "" {
				out[x.Name] = true
			} else {
				holds(x.Value, out, rules)
			}
			return
		case types.NamedTy:
			if x.Kind != 'c' {
				out[x.Name] = true
			}
			return
		case types.JoinTy:
			for _, m := range x.Alts {
				holds(m, out, rules)
			}
			if _, ok := t.Joins[x.String()]; ok {
				return
			}
			if _, ok := t.joinGoType(x); ok {
				return
			}
		}
		out[untyped] = true
	}
	edges := map[string]map[string]bool{untyped: {untyped: true}}
	add := func(name string, x types.Ty) {
		if edges[name] == nil {
			edges[name] = map[string]bool{}
			edges[untyped][name] = true
		}
		holds(x, edges[name], map[string]bool{})
	}
	for _, name := range t.structs {
		edges[name] = map[string]bool{}
		edges[untyped][name] = true
		for _, f := range t.Info.Fields[name] {
			add(name, f.T)
		}
	}
	for _, name := range t.NodeTypes {
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		add(name, n.Underlying())
	}
	reach := func(from map[string]bool) map[string]bool {
		seen := map[string]bool{}
		var visit func(map[string]bool)
		visit = func(names map[string]bool) {
			for n := range names {
				if !seen[n] {
					seen[n] = true
					visit(edges[n])
				}
			}
		}
		visit(from)
		return seen
	}
	// The conversions of the parser: of the results of its start rules, of the elements of its stream and, on the
	// views of a Document, of the values of every type.
	roots := map[string]bool{}
	for _, name := range t.G.Prog.StartRules {
		holds(t.ruleType(t.G.Prog.ByName[name]), roots, map[string]bool{})
	}
	if r := t.G.streamStart; r != nil {
		if v, ok := common.StreamValue(t.G.Prog, r.Def); ok {
			holds(t.ResolveValue(v), roots, map[string]bool{})
		}
	}
	for name := range edges {
		if name != untyped && t.G.Document {
			roots[name] = true
		}
	}
	t.nesting = map[string]bool{}
	for name := range reach(roots) {
		if reach(edges[name])[name] {
			t.nesting[name] = true
		}
	}
	return t.nesting
}
