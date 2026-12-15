package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTSValuesHaveTheirTypes is TestGeneratedValuesHaveTheirTypes of the Go generator for the
// TypeScript parsers.
func TestTSValuesHaveTheirTypes(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.TSValueTypesMismatches(t, node, codegentest.ValueTypeCases(t), common.GenOptions{}, nil) {
			t.Error(m)
		}
	})
}

// TestTSCapturesHaveTheirTypes is TestTSValuesHaveTheirTypes for parsers that record source
// information, whose values hold the captures of their nodes: each capture must be nil or hold a
// value of the type that the node's type records for it.
func TestTSCapturesHaveTheirTypes(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.TSValueTypesMismatches(t, node, codegentest.ValueTypeCases(t), common.GenOptions{SourceInfo: true}, nil) {
			t.Error(m)
		}
	})
}
