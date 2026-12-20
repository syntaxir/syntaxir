//go:build sxir_reference_document_copies

package print_test

// documentViews reports that the TypeScript library of this build places reused Document values under
// views; this reference build copies them.
const documentViews = false

// documentStartShift, documentStartKept and documentRecordsReset are the lines of the copies that the
// mutants of the default build's views change (document_views_default_test.go).
const (
	documentStartShift   = "      c.start += d;\n"
	documentStartKept    = ""
	documentRecordsReset = "      c.cache = null;\n"
)
