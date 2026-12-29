//go:build sxir_long && !sxir_budget_controls_reference

package engine_test

import "testing"

// TestDocumentTopCallMutant checks that TestDocumentTopCallUnits fails for an engine whose start call
// walks the #stream repetition of a Document as any other call does.
func TestDocumentTopCallMutant(t *testing.T) {
	t.Parallel()
	runPrintedMutants(t, "internal/runtime/state/stream_checkpoint.go", []printedMutant{{"a Document walks the run site",
		[]printedEdit{{"\tdefault:\n\t\tp.ckMode = checkpointTop\n", "\tcase p.Runs != nil:\n\t\treturn p.Call(r, 0)\n\tdefault:\n\t\tp.ckMode = checkpointTop\n"}},
		"^TestDocumentTopCallUnits$", []string{"."}}})
}
