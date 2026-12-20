//go:build !sxir_reference_document_copies

package lib

// documentCopies is the region of lib.ts that places a reused Document value under a view (record
// 082). The reference build (sxir_reference_document_copies) replaces it with a copy of the value.
var documentCopies = region{name: "document-copies"}
