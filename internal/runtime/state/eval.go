package state

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Values of actions and predicates are *Node, int, string, bool or nil.
// Nodes created by actions are not fresh, so they get no rule name.

// Evaluator evaluates an action expression (it differs per backend).
type Evaluator func(ctx *EvalCtx) (any, error)

type Local struct {
	Name string
	Val  any
	Next *Local
}

// EvalCtx is the context needed to evaluate value expressions.
type EvalCtx struct {
	P          *Parser
	Scope      *program.Scope
	Frame      *Frame
	Items      []*valueimpl.Node // elements referenced by $n
	Start, End int               // range matched by the rule
	Locals     *Local            // the locals of an OperatorsRule action ($value, $lhs, $rhs, $op)
	Cbase      int               // start, in p.Created, of the nodes created by this evaluation
	// built, bs and be are the build range (span), once setSpan has set it.
	built  bool
	bs, be int
}

// runAction evaluates the rule's action.
func (p *Parser) runAction(r *Rule, f *Frame, locals *Local, start, end int) *valueimpl.Node {
	ctx := p.UseCtx(EvalCtx{P: p, Scope: r.Scope, Frame: f, Locals: locals, Start: start, End: end, Cbase: len(p.Created)})
	return p.ActionResult(ctx, r.Act, r.WhereName())
}

func (p *Parser) ActionResult(ctx *EvalCtx, act Evaluator, where string) *valueimpl.Node {
	LiveFrame(ctx.Frame)
	v, err := act(ctx)
	if n, _ := v.(*valueimpl.Node); err == nil && n != nil {
		for _, c := range p.Created[ctx.Cbase:] {
			if c == n {
				nodes.D(n).Start, nodes.D(n).End = int32(ctx.Start), int32(ctx.End)
				break
			}
		}
	}
	p.DropCreated(ctx.Cbase)
	if err != nil {
		p.FailAction(where, err)
	}
	return p.ActionValue(v, ctx.Start, ctx.End)
}

// ActionValue returns the value v that an action over the input from start to end returned, as the
// rule's value: nil, a node or a value other than a node, which travels boxed with that range. It
// makes nothing else: the nodes that the action made were finished before.
func (p *Parser) ActionValue(v any, start, end int) *valueimpl.Node {
	if v == nil {
		return nil
	}
	n, ok := v.(*valueimpl.Node)
	if !ok {
		// A value other than a node travels boxed, with the range of the action's input.
		return p.NewBox(v, int32(start), int32(end))
	}
	if n != nil {
		// The value of an action is final: a node it returns from the rule body (=> $1) is not
		// labeled by the rules that receive it, which might share it through the memo.
		nodes.D(n).SetFresh(false)
	}
	return n
}

// SetAction makes the action program t the action of r. A program that only returns one capture of
// the frame (=> $x) has no effect but its result, and that result is what Finish reads from the
// frame when ActionDirect holds: no context, register or step of the program is observable.
func (r *Rule) SetAction(t *ActionProgram) {
	r.Act = t.Eval
	r.actCapture = 0
	if slot, ok := t.capturedSlot(); ok {
		r.actCapture = slot + 1
	}
}

// DropCreated releases tracking references without changing the created values.
func (p *Parser) DropCreated(base int) {
	clear(p.Created[base:])
	p.Created = cutStack(&p.peaks.created, p.Created, base)
}

// ValKind is the operation val.kind, for the action expression compositions that the engine's backends print into
// their own packages.
func ValKind(x any) int { return valKind(x) }

func TypeName(v any) string {
	switch v := v.(type) {
	case nil:
		return "nil"
	case *valueimpl.Node:
		if v == nil {
			return "nil"
		}
		v = valueimpl.Target(v)
		if nodes.D(v).Kind() == valueimpl.BoxKind {
			return TypeName(nodes.D(v).Box())
		}
		if nodes.D(v).Kind().IsNodeType() {
			return v.Type()
		}
		return nodes.ValueTypeName(nodes.ShapeOf(v), v.Type(), nodes.D(v).Len())
	case int:
		return "int"
	case string:
		return "string"
	case bool:
		return "bool"
	}
	return fmt.Sprintf("%T", v)
}

// Member reads x.name, as the composition member (action_exec.go) does.
func (c *EvalCtx) Member(x any, name string) (any, error) {
	kind, field := memberKind(name)
	return c.P.actionMember(c, kind, x, name, field)
}

// memberZero is the operation node.zero: the zero value of the declared type of the field name of the
// struct n, and false if its type declares no such field. Under budget controls it charges for the
// declared fields it scans, and for the values it makes.
func (p *Parser) memberZero(c *EvalCtx, n *valueimpl.Node, name string) (any, bool) {
	if !p.HasValueField(p.Prog.Types[n.Type()], name) {
		return nil, false
	}
	v, err := c.zeroValue(p.Prog.StructZeroOf(n.Type()).Zeros[name])
	if err != nil {
		// Making a zero value fails only on a function, which no zero value holds.
		panic("core: zero value of " + n.Type() + "." + name + ": " + err.Error())
	}
	return v, true
}

// zeroValue builds the zero value of the descriptor d (check.Checker.ZeroDesc).
func (c *EvalCtx) zeroValue(d string) (any, error) {
	v, _, err := c.zeroFrom(d)
	return v, err
}

// zeroFrom builds the zero value that d starts with and returns it with the rest of d.
func (c *EvalCtx) zeroFrom(d string) (any, string, error) {
	if d == "" {
		return nil, d, nil
	}
	switch d[0] {
	case 'i':
		return 0, d[1:], nil
	case 's':
		return "", d[1:], nil
	case 'b':
		return false, d[1:], nil
	case 'l':
		return c.ListNode(c.P.ElemsAbove(len(c.P.KidStack))), d[1:], nil
	case '(':
		p := c.P
		kb := len(p.KidStack)
		d = d[1:]
		for d != "" && d[0] != ')' {
			var e any
			var err error
			e, d, err = c.zeroFrom(d)
			if err == nil {
				err = c.Push("tuple", e)
			}
			if err != nil {
				p.DropKids(kb)
				return nil, d, err
			}
		}
		return c.TupleNode(p.ElemsAbove(kb)), strings.TrimPrefix(d, ")"), nil
	case '{':
		// The zero value of a struct type is a struct with no field set, whose fields read as their own
		// zero values, so that making it costs the same whatever the type holds.
		name, rest, _ := strings.Cut(d[1:], "}")
		n, err := c.NewStruct(name, nil, nil)
		if err != nil {
			return nil, rest, err
		}
		return n, rest, nil
	}
	return nil, d[1:], nil
}

// NewStruct creates a struct node. Its range covers the ranges of the fields whose values are
// nodes, or is the rule's range if there are none.
func (c *EvalCtx) NewStruct(typ string, names []string, vals []any) (*valueimpl.Node, error) {
	n := c.P.NewNode(valueimpl.NewData(c.P.Prog.TypeKind(typ), 0, 0, 0).WithFields(c.P.fields(len(names))))
	first := true
	for i, name := range names {
		v := vals[i]
		c.P.SetValueField(n, name, v)
		first = c.P.actionCover(n, v, first)
	}
	c.P.actionMade(c, n, first)
	return n, nil
}

func (c *EvalCtx) NewList(items []*valueimpl.Node) *valueimpl.Node {
	kids := c.P.Nodes(len(items))
	copy(kids, items)
	return c.ListNode(kids)
}

// newListOf is NewList for the elements of the list x, which it takes from their places into the list that it makes.
func (c *EvalCtx) newListOf(x *valueimpl.Node) *valueimpl.Node {
	t, d := valueimpl.Follow(x, 0)
	kids := c.P.Nodes(D(t).Len())
	return c.ListNode(D(t).AppendElemsAt(kids[:0], d, c.P.shift))
}

// ListNode returns a list value with the child slice kids (which it takes over). Its range,
// which the value model does not show, covers the elements that are nodes.
func (c *EvalCtx) ListNode(kids []*valueimpl.Node) *valueimpl.Node {
	return c.P.actionHull(c, false, kids)
}

// TupleNode is ListNode for a tuple value.
func (c *EvalCtx) TupleNode(kids []*valueimpl.Node) *valueimpl.Node {
	return c.P.actionHull(c, true, kids)
}

// ValueListItems returns the items of the list node v that the built-in fn reads: none for nil, and
// an error for a value that is not a list.
func (p *Parser) ValueListItems(fn string, v any) ([]*valueimpl.Node, error) {
	return p.actionItems(fn, v)
}

// Push pushes v onto KidStack as the next element of the list or the tuple that the built-in or literal
// fn makes, as the composition push does. An int, string or bool travels boxed, with the range of the
// action's input, as the result of an action does.
func (c *EvalCtx) Push(fn string, v any) error {
	return c.P.actionPush(c, fn, v)
}

// Keep returns c, or a copy of c on the heap if it belongs to a lambda call (closure.apply),
// whose context and parameters are freed when the call returns while a lambda created in it can
// be returned from it.
func (c *EvalCtx) Keep() *EvalCtx {
	if c == &c.P.ectx {
		return c
	}
	k := *c
	var head *Local
	for l, link := c.Locals, &head; l != nil; l = l.Next {
		*link = &Local{Name: l.Name, Val: l.Val}
		link = &(*link).Next
	}
	k.Locals = head
	return &k
}
