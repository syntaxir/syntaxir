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
	edges := t.nestingEdges()
	// The conversions of the parser: of the results of its start rules, of the elements of its stream and, on the
	// views of a Document, of the values of every type.
	roots := map[string]bool{}
	for _, name := range t.G.Prog.StartRules {
		t.holds(t.ruleType(t.G.Prog.ByName[name]), roots)
	}
	if r := t.G.streamStart; r != nil {
		if v, ok := common.StreamValue(t.G.Prog, r.Def); ok {
			t.holds(t.ResolveValue(v), roots)
		}
	}
	for name := range edges {
		if name != untyped && t.G.Document {
			roots[name] = true
		}
	}
	t.nesting = map[string]bool{}
	for name := range reached(edges, roots) {
		if reached(edges, edges[name])[name] {
			t.nesting[name] = true
		}
	}
	return t.nesting
}

// nestingNodes returns the named node types whose nodes can contain another of the same type in the values of the
// typed library. A parser that builds the typed values directly converts such a node to its public form with those
// it contains, but no struct, which it has built: the paths through one are not of the conversion.
func (t *TypedGen) nestingNodes() map[string]bool {
	if t.nodesNesting != nil {
		return t.nodesNesting
	}
	edges := t.nestingEdges()
	for _, name := range t.structs {
		delete(edges, name)
	}
	t.nodesNesting = map[string]bool{}
	for _, name := range t.NodeTypes {
		if reached(edges, edges[name])[name] {
			t.nodesNesting[name] = true
		}
	}
	return t.nodesNesting
}

// reached returns the names that edges lead to from the names from, with those.
func reached(edges map[string]map[string]bool, from map[string]bool) map[string]bool {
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

// holds adds to out the names that a conversion to x reaches without passing through another name.
func (t *TypedGen) holds(x types.Ty, out map[string]bool) {
	rules := map[string]bool{}
	var holds func(x types.Ty)
	holds = func(x types.Ty) {
		switch x := x.(type) {
		case types.BasicTy:
			switch x {
			case types.TyInt, types.TyString, types.TyBool, types.TyErr:
				return
			}
		case common.Vrule:
			if !rules[x.Name] {
				rules[x.Name] = true
				holds(t.Vres[x.Name])
			}
			return
		case types.TupleTy:
			for _, e := range x.Elems {
				holds(e)
			}
			return
		case types.ListTy:
			holds(x.Elem)
			return
		case types.OptTy:
			holds(x.Elem)
			return
		case types.NodeTy:
			if x.Name != "" {
				out[x.Name] = true
			} else {
				holds(x.Value)
			}
			return
		case types.NamedTy:
			if x.Kind != 'c' {
				out[x.Name] = true
			}
			return
		case types.JoinTy:
			for _, m := range x.Alts {
				holds(m)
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
	holds(x)
}

// nestingEdges returns for each struct type, each named node type and untyped the names that its values hold.
func (t *TypedGen) nestingEdges() map[string]map[string]bool {
	edges := map[string]map[string]bool{untyped: {untyped: true}}
	add := func(name string, x types.Ty) {
		if edges[name] == nil {
			edges[name] = map[string]bool{}
			edges[untyped][name] = true
		}
		t.holds(x, edges[name])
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
	return edges
}
