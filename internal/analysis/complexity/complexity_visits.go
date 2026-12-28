package complexity

import (
	"maps"

	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The copying operations of this file build nothing from the elements of a list: a fold visits them,
// and a cast to a type with a list type in it examines them. Both cost the number of the elements,
// as a copy of the list does (condition 4).

// foldVisitsOn makes the visits of a fold a copying operation on the elements of its list, as
// condition 4 requires. It is on by default; the variable is a test hook, whose off setting is the
// classifier that counted only what the lambda copies, which classified
// r = "(" v:r => foldl($v, $v, (a, e) => a) / b:"b"* => $b linear, though each level of the
// recursion visits the whole list.
var foldVisitsOn = true

// castVisitsOn makes the check of the elements of a list by a cast a copying operation on them, as
// condition 4 requires. It is on by default; the variable is a test hook, whose off setting is the
// classifier that took every cast for a constant, which classified
// r = "(" v:r => $v.(node[[]node[string]]) / b:"b"* => $b linear.
var castVisitsOn = true

// foldStepFloorOn makes each step of a fold cost at least a constant whatever its accumulator
// (checkFoldGrowth). It is on by default; the variable is a test hook, whose off setting is the
// classifier that gave no cost to the steps of a fold whose accumulator is not an int and whose
// lambda copies nothing, which classified such a fold inside a lambda over another list linear.
var foldStepFloorOn = true

// convertSizeOn makes a conversion N{x} to a named node type hold what x holds. It is on by
// default; the variable is a test hook, whose off setting is the classifier that took the
// converted node for a value of constant size, which hid the size of x from the copying operations
// on N{x}.
var convertSizeOn = true

// foldVisits checks the visits of the fold call to the elements of its list, which cost their
// number whatever the lambda does. The value of the fold holds nothing of the list through them.
//
// The visits inside the lambdas around the fold, over lists that are not bounded, are the steps
// that checkFoldGrowth counts with the evaluations of those lambdas, so a list from outside them or
// built from the accumulator of one is not reported here again. What is left is what the list holds
// of the input: a call on the recursion, a capture in a positive lookahead, or any part that is
// not bounded, which makes the fold a scanning source. No list is the value of a variable, which
// is an int, a string or a Boolean.
func (k *classifier) foldVisits(call *core.Builtin, tc actionCtx) {
	if !foldVisitsOn {
		return
	}
	c := k.sizeOf(call.Args[1], tc, listSize)
	c.outer, c.vars, c.acc, c.sum = false, false, nil, 0
	k.copiedAs(call, k.actionPos(call), tc.part(false), c, "visits")
}

// castVisits checks the elements that the cast t examines. A cast to a list type examines each
// element of the list, and a cast to a type with a list type inside a tuple or a list type also
// those of lists inside the value.
func (k *classifier) castVisits(t *core.Cast, tc actionCtx) {
	if !castVisitsOn {
		return
	}
	var c content
	switch k.castElems(t) {
	case noElems:
		return
	case listElems:
		c = k.sizeOf(t.X, tc, listSize)
	case nestedElems:
		if constant(t.X) {
			return
		}
		// The elements of the lists inside the value, each counted as often as the value holds
		// it, are at most the size of the value, which can be more than the input when a lambda
		// put one list into the value many times without copying it.
		c = k.sizeOfAny(t.X, tc)
		// The value of a call on a recursion is refused with degree 2 already, so a degree that is not
		// known adds nothing to it.
		if d := shapeDegs(k.valueShape(t.X, tc))[0]; d >= 2 && (d < unknownDeg || len(c.rec) == 0) {
			c.sum = max(c.sum, d)
		}
	}
	c.vars = false
	// The cast examines the accumulator once on each step, and builds nothing from it.
	c.acc = maps.Clone(c.acc)
	for n := range c.acc {
		c.acc[n] = 1
	}
	k.copiedAs(t, k.actionPos(t), tc.part(false), c, "examines")
}

// checkedElems says which elements of its operand a cast examines.
type checkedElems uint8

const (
	noElems     checkedElems = iota // at most a constant number, for the type
	listElems                       // those of the operand, a list
	nestedElems                     // also those of lists inside the operand
)

// castElems returns the elements that the cast t examines. It reads the checked type of the cast.
// Without one, in a grammar whose types do not check, only a cast to a basic type is known to
// examine none.
func (k *classifier) castElems(t *core.Cast) checkedElems {
	if ty, ok := core.TypeOf(t).(types.Ty); ok {
		return elemsOfCheck(types.NewFieldType(ty))
	}
	if c, ok := k.actionOrigin(t).(*ast.Cast); ok {
		if r, ok := c.Type.(*ast.TypeRef); ok {
			switch r.Name {
			case "int", "string", "bool", "node":
				return noElems
			}
		}
	}
	return nestedElems
}

// elemsOfCheck returns the elements that a check of a value against t examines, nil being the type
// that every value fits. A struct type and a named node type are checked by their names, and a list
// of elements of any type by being a list.
func elemsOfCheck(t *types.FieldType) checkedElems {
	if t == nil {
		return noElems
	}
	switch t.Kind {
	case types.FtList:
		switch {
		case t.Elem == nil || t.Elem.Kind == types.FtTop:
			return noElems
		case elemsOfCheck(t.Elem) == noElems:
			return listElems
		}
		return nestedElems
	case types.FtOptional, types.FtNodeOf:
		return elemsOfCheck(t.Elem)
	case types.FtJoin:
		most := noElems
		for _, a := range t.Alts {
			most = max(most, elemsOfCheck(a))
		}
		return most
	case types.FtTuple:
		for _, a := range t.Alts {
			if elemsOfCheck(a) != noElems {
				return nestedElems
			}
		}
	}
	return noElems
}
