//go:build sxir_reference_document_copies

package libgo

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// documentShifts reports that this build places reused Document values under shifts; this reference
// build copies them.
const documentShifts = false

// documentCopies holds the copies of reused values that the parse made (valueimpl.Copies).
type documentCopies struct{ valueimpl.Copies }

// placeAt returns the value x of a reused result placed at the distance d: in the reference
// control of relative positions (record 082), a copy of x with its ranges resolved, made from the
// parse's storage, so that a copied node counts as a node toward the memory limit. The copy is
// work of the Document that a parse from scratch does not do, and counts no unit, as the placing
// of a shift does.
func (p *Parser) placeAt(x *valueimpl.Node, d int32) *valueimpl.Node {
	return p.copies.At(x, d, &valueimpl.CopyHost{Node: p.buildNode, Slots: p.Nodes, Fields: p.fields, Step: func() {}})
}
