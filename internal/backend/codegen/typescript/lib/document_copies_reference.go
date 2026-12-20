//go:build sxir_reference_document_copies

package lib

import _ "embed"

//go:embed reference/document-copies.region
var documentCopiesBody string

// The reference build copies a reused Document value with its ranges resolved.
var documentCopies = region{name: "document-copies", body: documentCopiesBody}
