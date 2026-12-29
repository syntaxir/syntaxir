package libgo

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// The operations of the ends of rules (Rule.End), which generated code prints from the rule's grammar.
// Those that finish a value take the range of the rule in positions, as a node holds it, so that a caller that
// has the positions converts nothing. None reads the position or a frame of the parse.

// RuleCtx returns the context of the evaluation of a rule's action over the range from start to end.
// It holds no frame: a rule end passes the captures that its action reads as values.
//
// RuleCtx is for generated parsers; not a stable API.
func (p *Parser) RuleCtx(start, end int) *ActCtx {
	p.ac = ActCtx{P: p, start: start, end: end, cbase: len(p.created)}
	return &p.ac
}

// LineCtx is RuleCtx over a range in positions, for the action of a line of an Operators Rule.
//
// LineCtx is for generated parsers; not a stable API.
func (p *Parser) LineCtx(start, end int32) *ActCtx {
	p.ac = ActCtx{P: p, start: int(start), end: int(end), conv: true, cbase: len(p.created)}
	return &p.ac
}

// FinishMade returns the struct n, which the action of a rule made as its value without recording it
// among the values made, as the value of the rule from start to end.
//
// FinishMade is for generated parsers; not a stable API.
func (p *Parser) FinishMade(n *valueimpl.Node, start, end int32) *valueimpl.Node {
	D(n).Start, D(n).End = start, end
	return n
}

// FinishRead returns the result v of an action, which is no struct that the action recorded as made, as
// the value of the rule from start to end: a node is final as it is, and another value but nil travels
// boxed.
//
// FinishRead is for generated parsers; not a stable API.
func (p *Parser) FinishRead(v any, start, end int32) *valueimpl.Node {
	if n, ok := v.(*valueimpl.Node); ok {
		return n
	}
	if v == nil {
		return nil
	}
	return p.NewBox(v, start, end)
}

// FinishBox returns the scalar v, the result of an action, as the value of the rule from start to end.
//
// FinishBox is for generated parsers; not a stable API.
func (p *Parser) FinishBox(v any, start, end int32) *valueimpl.Node {
	return p.NewBox(v, start, end)
}

// Finish returns the result v of the action evaluated in c as the value of its rule: a struct that the
// action made takes the range of the rule. It forgets the values that the action made.
//
// Finish is for generated parsers; not a stable API.
func (c *ActCtx) Finish(v any) *valueimpl.Node {
	n, ok := v.(*valueimpl.Node)
	if ok && n != nil {
		for _, x := range c.P.created[c.cbase:] {
			if x == n {
				s, e := c.rng()
				D(n).Start, D(n).End = int32(s), int32(e)
				break
			}
		}
	} else if !ok && v != nil {
		s, e := c.rng()
		n = c.P.NewBox(v, int32(s), int32(e))
	}
	c.P.dropCreated(c.cbase)
	return n
}

// DropCreated forgets the values that the action evaluated in c made.
//
// DropCreated is for generated parsers; not a stable API.
func (c *ActCtx) DropCreated() { c.P.dropCreated(c.cbase) }

// RuleFailed ends the parse with the failure f of the action of the rule r, evaluated in c.
//
// RuleFailed is for generated parsers; not a stable API.
func (c *ActCtx) RuleFailed(r *Rule, f any) {
	c.P.dropCreated(c.cbase)
	c.P.actionFailed(r.where(), f)
}

// FinishScope returns the value v of the scope of the rule r as the value of r: a node that the rule
// made is named by the rule in a parse with source information and is final, and the value converts to
// the node type of the rule, in place where the rule made it.
//
// FinishScope is for generated parsers; not a stable API.
func (p *Parser) FinishScope(r *Rule, v *valueimpl.Node) *valueimpl.Node {
	owned := v != nil && D(v).Fresh()
	p.FinishLine(r, v)
	if r.nodeKinds == nil || owned && r.nodeKinds.convertOwned(v) {
		return v
	}
	return p.convertResult(r, v)
}

// FinishText returns the value of the text rule r (a rule whose value is the text of its match), which
// matched the positions [start, end) with the text: the node that FinishScope makes of a fresh terminal
// of them, made with its final kind. It charges nothing, as NewTerminal.
//
// FinishText is for generated parsers; not a stable API.
func (p *Parser) FinishText(r *Rule, start, end int32, text string) *valueimpl.Node {
	k := valueimpl.MatchKind
	if r.nodeKinds != nil {
		k = r.nodeKinds[valueimpl.BaseString]
	} else if p.sourceInfo {
		k = r.kinds.Named(k, r.Name)
	}
	// The node is made in its place in the slab, as in NewTerminal.
	if len(p.nodeSlab) == 0 {
		p.nodeSlab = make([]valueimpl.Node, nodeChunk>>p.ownShift)
		p.nodeChunks++
	}
	n := &p.nodeSlab[0]
	p.nodeSlab = p.nodeSlab[1:]
	*D(n) = valueimpl.NewString(k, start, end, text, valueimpl.FlagTerminal)
	return n
}

// FinishConvert converts v, the value of the rule r, to the node type of r.
//
// FinishConvert is for generated parsers; not a stable API.
func (p *Parser) FinishConvert(r *Rule, v *valueimpl.Node) *valueimpl.Node {
	return p.convertResult(r, v)
}

// OperatorNode returns the value of the operator of a span-valued line that matched the offsets [start, end):
// the string node of its text.
//
// OperatorNode is for generated parsers; not a stable API.
func (p *Parser) OperatorNode(start, end int) *valueimpl.Node {
	return p.buildNode(valueimpl.NewString(valueimpl.MatchKind, p.At(start), p.At(end), p.Text(start, end), valueimpl.FlagTerminal))
}

// OperatorStart returns the position where the application of an operator to the left operand lhs starts:
// where lhs does, or the offset start of the operator if there is none.
//
// OperatorStart is for generated parsers; not a stable API.
func (p *Parser) OperatorStart(lhs *valueimpl.Node, start int) int32 {
	if lhs == nil {
		return p.At(start)
	}
	return int32(lhs.Start())
}

// FinishOperator converts v, the value of an application in the Operators Rule r, to the named node type of
// the operators of r.
//
// FinishOperator is for generated parsers; not a stable API.
func (p *Parser) FinishOperator(r *Rule, v *valueimpl.Node) *valueimpl.Node {
	return p.convertOperator(r, v)
}

// FinishLine returns v, the value that an operand line of the Operators Rule r without an action and without
// captures passes on, as the value of the line: a node that the line made is named by the rule in a parse with
// source information and is final.
//
// FinishLine is for generated parsers; not a stable API.
func (p *Parser) FinishLine(r *Rule, v *valueimpl.Node) *valueimpl.Node {
	if v != nil && D(v).Fresh() {
		if p.sourceInfo && D(v).Kind().Rule == "" {
			D(v).SetKind(r.kinds.Named(D(v).Kind(), r.Name))
		}
		D(v).SetFresh(false)
	}
	return v
}
