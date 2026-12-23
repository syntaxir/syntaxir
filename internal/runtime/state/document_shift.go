//go:build !sxir_reference_document_copies

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// DocumentShifts reports that this build places reused Document values under shifts; the
// reference build sxir_reference_document_copies copies them.
const DocumentShifts = true

// documentCopies is empty: this build places reused values under shifts.
type documentCopies struct{}

// bytes returns 0: this build keeps no copies.
func (documentCopies) bytes() uint64 { return 0 }

// placeAt returns the value x of a reused result placed at the distance d: x under a shift object
// in normal form, which costs no step beyond the one of shiftStep.
func (p *Parser) placeAt(x *valueimpl.Node, d int32) *valueimpl.Node { return p.shift(x, d) }
