package check

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The static shapes of values in the value model. Every backend builds the values of an
// expression from these, so that they agree with the inferred types (value_types.go).

// ShapeElems returns the elements e contributes to the tuple of its scope, without types of rule
// calls (they do not change the shape).
func ShapeElems(p *Checker, e ast.Expr) []ValueElem {
	var control *cancel.Control
	if p != nil {
		control = p.shapeControl
	}
	return (&ValueInference{Checker: p, control: control}).elems(e)
}

// SpliceBody returns the body of the rule name if it is a splice rule: a rule that makes no node of
// its own, so that a call of it contributes what its body does, as a group (Rule.Splice).
func (c *Checker) SpliceBody(name string) (ast.Expr, bool) {
	if c == nil {
		return nil, false
	}
	if r := c.ByName[name]; r != nil && r.Splice {
		return r.Def.Expr, true
	}
	return nil, false
}

// isSeq reports whether e is a sequence, as grouped, with attributes other than recovery, or as the
// body of a splice rule it calls.
func isSeq(p *Checker, e ast.Expr) bool { return IsSeqOf(p.SpliceBody, e) }

// IsSeqOf is isSeq with spliceBody, which returns the body of a splice rule, in place of a program.
func IsSeqOf(spliceBody func(string) (ast.Expr, bool), e ast.Expr) bool {
	var seen map[string]bool
	for {
		switch x := UngroupExpr(e).(type) {
		case *ast.Seq:
			return true
		case *ast.Attributed:
			// An attribute other than recovery only labels e; recovery makes it one element.
			if Recovers(x) {
				return false
			}
			e = x.Expr
		case *ast.Ref:
			body, ok := spliceBody(x.Name)
			if !ok || seen[x.Name] {
				return false
			}
			if seen == nil {
				seen = map[string]bool{}
			}
			seen[x.Name] = true
			e = body
		default:
			return false
		}
	}
}

// ValuedCount returns the number of tuple elements e contributes: its elements with a value.
// Elements without one only hold captures kept beside the tuple.
func ValuedCount(p *Checker, e ast.Expr) int { return valuedCount(ShapeElems(p, e)) }

func valuedCount(elems []ValueElem) int {
	n := 0
	for _, el := range elems {
		if el.t != nil {
			n++
		}
	}
	return n
}

// IsElems reports whether e builds the sequence of its elements, a tuple node that a sequence
// containing e flattens: a sequence, possibly grouped or with attributes other than recovery.
func IsElems(p *Checker, e ast.Expr) bool {
	return isElemsSeen(p, e, nil)
}

func isElemsSeen(p *Checker, e ast.Expr, seen map[string]bool) bool {
	switch e := UngroupExpr(e).(type) {
	case *ast.Seq:
		return true
	case *ast.Attributed:
		return !Recovers(e) && isElemsSeen(p, e.Expr, seen)
	case *ast.Ref:
		if body, ok := p.SpliceBody(e.Name); ok && !seen[e.Name] {
			if seen == nil {
				seen = map[string]bool{}
			}
			seen[e.Name] = true
			return isElemsSeen(p, body, seen)
		}
	}
	return false
}

// Recovers reports whether e has #recover or #missing, which make it one element.
func Recovers(e *ast.Attributed) bool {
	for _, a := range e.Attrs {
		if a.Name == "recover" || a.Name == "missing" {
			return true
		}
	}
	return false
}

// SingleMode is how single (value_types.go) takes the value of an expression where it takes one
// element: an alternative, the operand of ?, a capture or a recovered expression.
type SingleMode = program.SingleMode

// The modes of SingleMode.
const (
	SingleNone  = program.SingleNone
	SinglePass  = program.SinglePass
	SingleTuple = program.SingleTuple
)

// SingleModeOf returns how single takes the value of e.
func SingleModeOf(p *Checker, e ast.Expr) SingleMode {
	return singleMode(ValuedCount(p, e), isSeq(p, e))
}

func singleMode(k int, seq bool) SingleMode {
	switch {
	case k == 0:
		return SingleNone
	case k == 1 && !seq:
		return SinglePass
	}
	return SingleTuple
}

// ScopeTuple reports whether the value of a scope with the body e (a rule body, a repetition
// element or an Operators Rule line) is the node of its tuple, rather than its one element.
func ScopeTuple(p *Checker, e ast.Expr) bool { return scopeTuple(ShapeElems(p, e), isSeq(p, e)) }

func scopeTuple(elems []ValueElem, seq bool) bool {
	return seq || len(elems) != 1 || elems[0].t == nil || len(elems[0].caps) != 0
}

// RuleShape is the static shape from which the value of a rule or of a line of an Operators Rule is made.
type RuleShape struct {
	Elems  bool       // IsElems
	K      int        // ValuedCount
	Mode   SingleMode // SingleModeOf
	Tuple  bool       // ScopeTuple
	Shared bool       // SharesTuple of a body with Elems
}

// RuleShapeOf returns the shape of e, the body of a rule or a line of an Operators Rule; value reports that
// the value of e is that of the rule, which has no action, is no splice rule and builds its value, or that
// of an operand, whose line has no action and is of a rule that builds its value. Such an e that makes the
// tuple of the value in its parts (ShapeCache.BodyTuple) has the shape of a sequence, whose value is the
// tuple node itself.
func RuleShapeOf(p *Checker, e ast.Expr, value bool) RuleShape {
	if value && NewShapeCache(p).BodyTuple(e) {
		return RuleShape{Elems: true, K: 1, Mode: SingleTuple, Tuple: true}
	}
	k, mode, tuple := ShapeFacts(p, e)
	elems := IsElems(p, e)
	return RuleShape{Elems: elems, K: k, Mode: mode, Tuple: tuple, Shared: elems && SharesTuple(p, e)}
}

// ShapeFacts returns what ValuedCount, SingleModeOf and ScopeTuple return for e, from one
// computation of its elements.
func ShapeFacts(p *Checker, e ast.Expr) (k int, mode SingleMode, tuple bool) {
	return shapeFacts(p, ShapeElems(p, e), e)
}

func shapeFacts(p *Checker, elems []ValueElem, e ast.Expr) (k int, mode SingleMode, tuple bool) {
	seq := isSeq(p, e)
	k = valuedCount(elems)
	return k, singleMode(k, seq), scopeTuple(elems, seq)
}

// ShapeCache computes the shapes of the expressions of one program, such as each node of its
// backend code needs, remembering the elements of each expression so that those of the
// expressions inside it are not computed again. The program must not change while it is in use.
type ShapeCache struct {
	p     *Checker
	elems map[ast.Expr][]ValueElem
	gives map[ast.Expr]bool
}

// NewShapeCache returns a ShapeCache of the program p.
func NewShapeCache(p *Checker) *ShapeCache {
	return &ShapeCache{p: p, elems: map[ast.Expr][]ValueElem{}, gives: map[ast.Expr]bool{}}
}

// inference returns the value inference that computes with the memory of c.
func (c *ShapeCache) inference() *ValueInference {
	var control *cancel.Control
	if c.p != nil {
		control = c.p.shapeControl
	}
	return &ValueInference{Checker: c.p, control: control, memo: c.elems, gives: c.gives}
}

// Facts returns ShapeFacts(p, e) for the program p of c.
func (c *ShapeCache) Facts(e ast.Expr) (k int, mode SingleMode, tuple bool) {
	return shapeFacts(c.p, c.inference().elems(e), e)
}

// BodyTuple reports whether e, the body of a rule without an action or of a repetition, or an operand of an
// Operators Rule without an action, makes the tuple of the value of the rule, of an iteration or of the
// operand in its parts (spec/language/parser-expressions.md, Capture):
// the body is not a sequence, has captures, which need a tuple to belong to, and gives a tuple of its own
// in some match (GivesTuple). Each part then gives the tuple of the value: its own or, for a value that is
// not one, a tuple of that one value. Every backend builds the values from this one decision, through the
// Core IR (core.Shape.Scope) and RuleShapeOf, and the types of rules and lists follow it
// (ValueInference.BodyValue).
func (c *ShapeCache) BodyTuple(e ast.Expr) bool { return c.inference().bodyTuple(e) }

// GivesTuple reports whether e, where it takes one element, gives in some match a tuple node that e
// makes itself: the tuple of a sequence with a value, as the whole of e or as what a choice, an optional
// or a recovered expression in e gives. The value of a call, of a capture, of a repetition or of a
// terminal is not such a tuple. A call of a splice rule whose body is a sequence is that sequence, as
// isSeq has it; any other call gives the value of the called rule, which its memo entry shares.
func (c *ShapeCache) GivesTuple(e ast.Expr) bool { return c.inference().givesTuple(e) }

// Shaper converts the result of an expression's matcher to the value where it takes one element
// or is a scope.
type Shaper = program.Shaper

// SharesTuple reports whether the tuple node e builds (isElems) is the result of a splice rule,
// shared through its memo entry: a node that takes it as its own takes a copy.
func SharesTuple(p *Checker, e ast.Expr) bool {
	for {
		switch x := UngroupExpr(e).(type) {
		case *ast.Attributed:
			if Recovers(x) {
				return false
			}
			e = x.Expr
		case *ast.Ref:
			_, ok := p.SpliceBody(x.Name)
			return ok
		default:
			return false
		}
	}
}
