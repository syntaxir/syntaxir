//go:build !sxir_reference_flat_document_runs

package state

import "syntaxir.dev/sxir/pkg/runtime/value/impl"

// testRunList returns the list of the values vals of a record, nil for none.
func testRunList(vals []*valueimpl.Node) runList {
	if vals == nil {
		return nil
	}
	return valueimpl.NewChunked(vals)
}

// runValues returns the values of l in order, placed at their positions.
func runValues(p *Parser, l runList) []*valueimpl.Node { return l.AppendTo(nil, p.placeAt) }
