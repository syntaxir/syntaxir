package common

import (
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TypedDirect holds what decides whether the typed entry points of a rule can build its values
// directly while parsing, the same for every backend that has typed output: the program, its type
// facts, the names of its struct types, and whether an optional value of a type has a scalar form of
// the backend's own (OptScalar: an int, a string or a bool, which a struct field reads back as the
// Node field holds it).
type TypedDirect struct {
	Prog      *Program
	Info      *check.TypeInfo
	Structs   []string // the struct type names, sorted
	OptScalar func(elem types.Ty) bool
}

// FieldReads returns the names of the fields of the struct types that an action or a predicate reads: those
// of a member access that is not a read of the range or the value of a node. A name that is also that of a
// capture is in it too.
func (t *TypedDirect) FieldReads() map[string]bool {
	reads := map[string]bool{}
	for _, m := range t.fieldReadMembers() {
		reads[m.Name] = true
	}
	return reads
}

// DirectOK reports whether a typed library can build every value that an entry point of a rule of
// type st may return: st and the field types of every struct type are representable, and no action
// or predicate reads a field of a struct in a way that a typed value cannot mirror (readsFields).
func (t *TypedDirect) DirectOK(st types.Ty) bool {
	if !t.Representable(st) || t.readsFields() {
		return false
	}
	for _, name := range t.Structs {
		for _, f := range t.Info.Fields[name] {
			if !t.Representable(f.T) {
				return false
			}
		}
	}
	return true
}

// plainField reports whether a field of type x reads from a typed value as it reads from a node: an int,
// string or bool, an optional one, a struct, and a tuple or list of these. A node, a named node type, a
// join, an any or a record has a typed form that differs from its value in a node.
func (t *TypedDirect) plainField(x types.Ty) bool {
	switch x := x.(type) {
	case types.BasicTy:
		return x == types.TyInt || x == types.TyString || x == types.TyBool
	case types.NamedTy:
		return x.Kind == 's'
	case types.OptTy:
		return t.OptScalar(x.Elem)
	case types.TupleTy:
		for _, e := range x.Elems {
			if !t.plainField(e) {
				return false
			}
		}
		return true
	case types.ListTy:
		return t.plainField(x.Elem)
	}
	return false
}

// nodeMember reports whether the member access m reads only members of nodes and recovered values, never a
// struct field (check.TypeInfo.NodeMembers).
func (t *TypedDirect) nodeMember(m *ast.FieldAccess) bool {
	return t.Info.NodeMembers[m]
}

// readsFields reports whether an action or predicate may read a field of a struct in a way the typed
// library cannot mirror: a member access whose name is a field of some struct type. A typed value keeps
// its fields converted to their types (a list as an array, an Error where a struct is expected as nil),
// so reading them back would not give what the node's fields hold. Two kinds of reads give the same
// result anyway:
//
//   - A field of a plain type (see plainField) reads the same where every struct with a field of that
//     name declares it with the same plain type: a constructor that leaves it out gives the zero
//     value, a nil list or struct, which the typed library reads as the zero value of the type.
//   - A transfer (transfers) only carries the value into a field of the same type, where it is
//     converted again; the conversion to a type gives the same value for a value that the conversion to
//     that type made, so the target field holds what the conversion of the node's field gives.
func (t *TypedDirect) readsFields() bool {
	fields := map[string]bool{}
	// plain reports whether every struct with a field of that name declares it with the same plain type.
	plain := map[string]bool{}
	fieldType := map[string]string{}
	for _, name := range t.Structs {
		for _, f := range t.Info.Fields[name] {
			if !fields[f.Name] {
				plain[f.Name] = true
				fieldType[f.Name] = f.T.String()
			}
			fields[f.Name] = true
			plain[f.Name] = plain[f.Name] && t.plainField(f.T) && f.T.String() == fieldType[f.Name]
		}
	}
	transfers := t.transfers()
	for _, m := range t.fieldReadMembers() {
		if !plain[m.Name] && !transfers[m] {
			return true
		}
	}
	return false
}

// fieldType returns the declared type of the field name of the struct type st, and whether st declares
// it.
func (t *TypedDirect) fieldType(st, name string) (types.Ty, bool) {
	for _, f := range t.Info.Fields[st] {
		if f.Name == name {
			return f.T, true
		}
	}
	return nil, false
}

// transfers returns the member accesses of actions and predicates that only carry the value of a field
// into a field of the same type: x.F, where every value of x is of one struct type, written in a place
// that holds a value of the declared type of F:
//
//   - the value of a field of that type in a struct constructor;
//   - in such a place of a list type, an argument of concat (which appends the elements of its
//     arguments), an argument of list, or the body of the function of map, for an element.
//
// Each place converts the value it holds to its type and nothing else reads it.
func (t *TypedDirect) transfers() map[*ast.FieldAccess]bool {
	rec := t.Prog.Check.ValueRecord()
	out := map[*ast.FieldAccess]bool{}
	if rec == nil {
		return out
	}
	var into func(x ast.ActionExpr, want types.Ty)
	into = func(x ast.ActionExpr, want types.Ty) {
		for {
			g, ok := x.(*ast.ActionGroup)
			if !ok {
				break
			}
			x = g.Action
		}
		switch x := x.(type) {
		case *ast.FieldAccess:
			st, ok := oneStruct(rec, rec.ActionExprs[x.X])
			if !ok {
				return
			}
			if ft, ok := t.fieldType(st, x.Name); ok && ft.String() == want.String() {
				out[x] = true
			}
		case *ast.Call:
			l, ok := want.(types.ListTy)
			if !ok {
				return
			}
			switch x.Func {
			case "concat":
				for _, a := range x.Args {
					into(a, want)
				}
			case "list":
				for _, a := range x.Args {
					into(a, l.Elem)
				}
			case "map":
				if len(x.Args) == 2 {
					if f, ok := x.Args[1].(*ast.Lambda); ok {
						into(f.Body, l.Elem)
					}
				}
			}
		}
	}
	for _, actionExpr := range t.actionExprs() {
		astinspect.WalkAction(actionExpr, func(y ast.ActionExpr) {
			n, ok := y.(*ast.Constructor)
			if !ok {
				return
			}
			st, def := t.Prog.Check.StructType(n.Type)
			if def == nil {
				return
			}
			for _, fi := range n.Fields {
				if ft, ok := t.fieldType(st, fi.Name); ok {
					into(fi.Value, ft)
				}
			}
		})
	}
	return out
}

// oneStruct returns the struct type of every value of type x, a rule's value standing for the value type
// of the rule, and whether there is one.
func oneStruct(rec *check.ValueRecord, x types.Ty) (string, bool) {
	name := ""
	seen := map[string]bool{}
	var walk func(x types.Ty) bool
	walk = func(x types.Ty) bool {
		switch x := x.(type) {
		case types.RuleTy:
			if seen[x.Name] {
				return true
			}
			seen[x.Name] = true
			v, ok := rec.Rules[x.Name]
			return ok && walk(v)
		case types.JoinTy:
			for _, a := range x.Alts {
				if !walk(a) {
					return false
				}
			}
			return len(x.Alts) > 0
		case types.NamedTy:
			if x.Kind != 's' || name != "" && name != x.Name {
				return false
			}
			name = x.Name
			return true
		}
		return false
	}
	return name, walk(x) && name != ""
}

// fieldReadMembers returns the member accesses of actions and predicates whose name is that of a field of
// a struct type and that are not reads of the range or the value of a node.
func (t *TypedDirect) fieldReadMembers() []*ast.FieldAccess {
	fields := map[string]bool{}
	for _, name := range t.Structs {
		for _, f := range t.Info.Fields[name] {
			fields[f.Name] = true
		}
	}
	var out []*ast.FieldAccess
	for _, x := range t.actionExprs() {
		astinspect.WalkAction(x, func(y ast.ActionExpr) {
			if m, ok := y.(*ast.FieldAccess); ok && fields[m.Name] && !t.nodeMember(m) {
				out = append(out, m)
			}
		})
	}
	return out
}

// actionExprs returns the action expressions of the actions and predicates of the grammar.
func (t *TypedDirect) actionExprs() []ast.ActionExpr {
	var actionExprs []ast.ActionExpr
	var expr func(e ast.Expr)
	expr = func(e ast.Expr) {
		astinspect.WalkExpr(e, func(x ast.Expr) {
			switch x := x.(type) {
			case *ast.Predicate:
				actionExprs = append(actionExprs, x.Action)
			case *ast.InlineAction:
				if x.Action != nil {
					actionExprs = append(actionExprs, x.Action)
				}
			case *ast.OperatorsRule:
				for _, o := range x.Operands {
					expr(o.Expr)
					if o.Action != nil {
						actionExprs = append(actionExprs, o.Action)
					}
				}
				for _, l := range x.Levels {
					for _, op := range l.Operators {
						expr(op.Expr)
						if op.Action != nil {
							actionExprs = append(actionExprs, op.Action)
						}
					}
				}
			}
		})
	}
	for _, r := range t.Prog.RuleList {
		expr(r.Def.Expr)
		if r.Def.Action != nil {
			actionExprs = append(actionExprs, r.Def.Action)
		}
	}
	return actionExprs
}

// Representable reports whether a typed library can build values of type x and read them back
// from a field: every type of a value, but not a function.
func (t *TypedDirect) Representable(x types.Ty) bool {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt, types.TyString, types.TyBool, types.TyNode, types.TyAny, types.TyErr, types.TyTop:
			return true
		}
		return false
	case types.NamedTy, types.RecordTy, Vrule:
		return true
	case types.TupleTy:
		for _, e := range x.Elems {
			if !t.Representable(e) {
				return false
			}
		}
		return true
	case types.NodeTy:
		if x.Name != "" {
			return t.Representable(x.Underlying())
		}
		// The value of a node is its text, a tuple or a list.
		switch v := x.Value.(type) {
		case types.BasicTy:
			return v == types.TyString || v == types.TyTop || v == types.TyAny
		case types.TupleTy, types.ListTy:
			return t.Representable(v)
		}
		return false
	case types.ListTy:
		return t.Representable(x.Elem)
	case types.OptTy:
		return t.Representable(x.Elem)
	case types.JoinTy:
		for _, a := range x.Alts {
			if !t.Representable(a) {
				return false
			}
		}
		return true
	}
	return false
}
