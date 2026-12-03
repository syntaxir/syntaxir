//go:build !sxir_reference_flat_document_runs

package libgo

// flatDocumentRuns is true in the reference build (sxir_reference_flat_document_runs, optimization R190):
// the old run of a repetition is a flat array, searched and copied in linear work, and a replayed span
// takes one step for each reused element.
const flatDocumentRuns = false
