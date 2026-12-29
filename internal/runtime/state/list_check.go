package state

import (
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// maxListLen is the most elements of a list that a parse builds: the maximum list length, valueimpl.MaxLen
// (spec/runtime/parsing.md#limits). It is a variable only so that a test can reach the LimitLength error with short
// lists; nothing else changes it.
var maxListLen uint64 = valueimpl.MaxLen

// ListCheck is list.check: an action that pushes n more elements above the mark of its kid stack would make a list
// of len(p.KidStack)-mark+n elements. If that is longer than the maximum list length, the sized event of the list
// counts its length, and then the parse fails with LimitLength, before any element is copied. Otherwise it counts
// nothing.
func (p *Parser) ListCheck(mark, n int) {
	if kids := len(p.KidStack) - mark + n; uint64(kids) > maxListLen {
		p.listTooLong(kids)
	}
}

// listTooLong ends the parse for a list of n elements, more than the maximum. It is a function of its own, so that
// ListCheck is inlined.
func (p *Parser) listTooLong(n int) {
	p.countUnits(n)
	p.checkListLen(n)
}

// checkListLen fails the parse with LimitLength if a list of n elements is longer than the maximum
// list length, as a fatal error: no list is built beyond it.
func (p *Parser) checkListLen(n int) {
	if uint64(n) > maxListLen {
		panic(Fatal{Err: &runtime.LimitError{Kind: runtime.LimitLength, Limit: maxListLen, Requested: uint64(n)}})
	}
}
