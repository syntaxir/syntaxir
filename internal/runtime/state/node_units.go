package state

import valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"

// nodeStart and nodeEnd are the start and end of the node n in the parse's position unit. The
// shared action_value.go holds the byte spans of the node, so the engine converts them here.
func (p *Parser) nodeStart(n *valueimpl.Node) int { return p.Input.PositionOf(n.Start()) }

// nodeEnd is nodeStart for the end of n.
func (p *Parser) nodeEnd(n *valueimpl.Node) int { return p.Input.PositionOf(n.End()) }

// nodeWidth is the width of the node n in the position unit: the units of its byte span, at the
// distance of n (a shifted node's range moves with the shift, as nodeSpan gives it).
func (p *Parser) nodeWidth(n *valueimpl.Node) int {
	s, e := nodeSpan(n)
	return p.Input.PositionOf(e) - p.Input.PositionOf(s)
}
