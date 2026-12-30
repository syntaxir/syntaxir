//go:build sxir_long && !sxir_budget_controls_reference

package engine_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDocumentTopCallMutant checks that TestDocumentTopCallUnits fails for an engine whose start call
// walks the #stream repetition of a Document as any other call does.
func TestDocumentTopCallMutant(t *testing.T) {
	t.Parallel()
	edit := mutanttest.Edit{File: "internal/runtime/state/stream_checkpoint.go",
		Old: "\tdefault:\n\t\tp.ckMode = checkpointTop\n",
		New: "\tcase p.Runs != nil:\n\t\treturn p.Call(r, 0)\n\tdefault:\n\t\tp.ckMode = checkpointTop\n"}
	runPrintedMutants(t, edit.File, []printedMutant{{"a Document walks the run site",
		[]printedEdit{{edit.Old, edit.New}}, "^TestDocumentTopCallUnits$", []string{"."}}})
}
