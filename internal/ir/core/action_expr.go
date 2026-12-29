package core

// ActionExpr is an action expression: the expression of an action, a predicate or a binding, with
// its names resolved, its checked type (TypeOf) and its ID in its module (ActionExprIDOf).
type ActionExpr interface{ exprBase() *actionExprBase }

// actionExprBase holds the checked type and the ID of an action expression.
type actionExprBase struct {
	t  Type
	id ActionExprID
}

func (b *actionExprBase) exprBase() *actionExprBase { return b }

// TypeOf returns the checked type of the action expression t: the type of its value, nil for a lambda, which
// only built-ins call.
func TypeOf(t ActionExpr) Type { return t.exprBase().t }

// SetType sets the checked type of the action expression t.
func SetType(t ActionExpr, typ Type) { t.exprBase().t = typ }

// ActionExprIDOf returns the ID of the action expression t in its module (Number), 0 for one that
// no module numbered.
func ActionExprIDOf(t ActionExpr) ActionExprID { return t.exprBase().id }

// Const is a constant: an int, a string, a bool or nil.
type Const struct {
	actionExprBase
	Value any
}

// SlotRef reads a capture slot of the scope that encloses the action expression.
type SlotRef struct {
	actionExprBase
	Slot int
	Name string
}

// LocalKind is the kind of a local name.
type LocalKind uint8

const (
	// LocalParam is a lambda parameter.
	LocalParam LocalKind = iota
	// LocalLhs, LocalRhs and LocalOp are $lhs, $rhs and $op of an Operators Rule operator line.
	LocalLhs
	LocalRhs
	LocalOp
	// LocalValue is $value, the folded value, in the whole-rule action of an Operators Rule.
	LocalValue
)

// Local reads a lambda parameter or an Operators Rule local.
type Local struct {
	actionExprBase
	Kind LocalKind
	Name string
	// Lambda is the lambda that binds a parameter.
	Lambda *Lambda
}

// VarRef reads a variable.
type VarRef struct {
	actionExprBase
	Name string
}

// Member reads a member of a value: a field or a node member ($o, .Start, ...).
type Member struct {
	actionExprBase
	X    ActionExpr
	Name string
	// Field is the capture of the value that a projection of an element can stand for: the member
	// name without its $ for a read of a capture (x.$f and x.f give f), and empty for a node member
	// (.Start, .End, ...).
	Field string
}

// New makes a struct.
type New struct {
	actionExprBase
	// Type is the struct type.
	Type string
	// Fields are the fields given, in the order written.
	Fields []FieldInit
	// Declared holds the struct's field names in declaration order.
	Declared []string
	// Final reports that the struct is the rule's or line's result: its range is the rule's.
	Final bool
}

// FieldInit is a field given to New.
type FieldInit struct {
	Name  string
	Value ActionExpr
}

// Convert converts a value to a named node type.
type Convert struct {
	actionExprBase
	NodeType string
	X        ActionExpr
	// Proven reports that the checker proved that every value of X converts.
	Proven bool
}

// Tuple makes a tuple.
type Tuple struct {
	actionExprBase
	Elems []ActionExpr
}

// Builtin calls a built-in function: len, text, foldl, foldr, map, filter, list or concat.
type Builtin struct {
	actionExprBase
	Func string
	Args []ActionExpr
	// ElementWise marks an element-wise occurrence of map or filter (ElementWiseMarks); the zero value marks
	// none. Elaboration sets it (MarkElementWise) and Verify requires the marks that ElementWiseMarks derives.
	ElementWise ElementWise
	// ElemsNoScalar reports that the checked type of the call is a list whose elements admit no int, string, bool or
	// nil, so that each element adds its range to the list (elaboration computes it from the checked type). It is
	// false where the type is no list, admits one or is not known, as in an untyped module.
	ElemsNoScalar bool
}

// FusableConcat reports whether every argument of the concat call t is a call of list or map or a
// fusable concat. Their elements can then be pushed as they are made, without building the lists of
// the arguments (concat(list($first), map($rest, ...)) is the common way to build a list), and errors
// still arise in the same order as when the arguments are evaluated first: each call checks its
// elements as it makes them, and concat has nothing left to check. With any other argument, concat
// would check it only after all arguments are evaluated.
func FusableConcat(t *Builtin) bool {
	for _, a := range t.Args {
		call, ok := a.(*Builtin)
		switch {
		case ok && call.Func == "list", ok && call.Func == "map" && len(call.Args) == 2:
		case ok && call.Func == "concat" && FusableConcat(call):
		default:
			return false
		}
	}
	return true
}

// Lambda is a function literal, an argument of a built-in.
type Lambda struct {
	actionExprBase
	Params []string
	// ParamNoScalar reports that the checked type of the parameter of a lambda of map or filter, the type of the
	// elements of its list, admits no int, string, bool or nil (elaboration computes it from the checked type).
	// It is false where the type admits one or is not known: an untyped module, a lambda of another built-in.
	ParamNoScalar bool
	Body          ActionExpr
}

// Binary is a binary operation.
type Binary struct {
	actionExprBase
	Op   string
	L, R ActionExpr
}

// Unary is a unary operation.
type Unary struct {
	actionExprBase
	Op string
	X  ActionExpr
}

// Cast converts a value to a checked type. Check and Key are the backend's handles to the
// checked type and to the cast; Check is nil for a type that every value fits, which checks nothing.
type Cast struct {
	actionExprBase
	X         ActionExpr
	Check     any
	Key       any
	Line, Col int
}

// ActionExprChildren returns the direct subexpressions of t.
func ActionExprChildren(t ActionExpr) []ActionExpr {
	switch t := t.(type) {
	case *Member:
		return []ActionExpr{t.X}
	case *New:
		xs := make([]ActionExpr, len(t.Fields))
		for i, f := range t.Fields {
			xs[i] = f.Value
		}
		return xs
	case *Convert:
		return []ActionExpr{t.X}
	case *Tuple:
		return t.Elems
	case *Builtin:
		return t.Args
	case *Lambda:
		return []ActionExpr{t.Body}
	case *Binary:
		return []ActionExpr{t.L, t.R}
	case *Unary:
		return []ActionExpr{t.X}
	case *Cast:
		return []ActionExpr{t.X}
	}
	return nil
}

// WalkActionExpr calls f for t and its subexpressions in preorder.
func WalkActionExpr(t ActionExpr, f func(ActionExpr)) {
	if t == nil {
		return
	}
	f(t)
	for _, c := range ActionExprChildren(t) {
		WalkActionExpr(c, f)
	}
}

// Raises reports whether evaluating t can end the parse with an error. Constants and reads of
// slots, locals and variables cannot, nor can a conversion that the checker proved; every other
// operation can (a missing field, a type error, a failed conversion or cast).
func Raises(t ActionExpr) bool {
	switch t := t.(type) {
	case *Const, *SlotRef, *Local, *VarRef:
		return false
	case *Lambda:
		return Raises(t.Body)
	case *Convert:
		return !t.Proven || Raises(t.X)
	}
	return true
}
