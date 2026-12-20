//go:build !sxir_reference_document_copies

package print_test

// documentViews reports that the TypeScript library of this build places reused Document values under
// views; the reference build sxir_reference_document_copies copies them.
const documentViews = true

// documentStartShift is the line of the library that gives a placed node its start, documentStartKept the
// line of a mutant that keeps the start of the stored node, and documentRecordsReset the line that makes a
// placed node make its own records of its fields.
const (
	documentStartShift   = "  v.start = x.start + d;\n"
	documentStartKept    = "  v.start = x.start;\n"
	documentRecordsReset = "  v.cache = null;\n"
)
