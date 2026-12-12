package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGenerateTypedDocumentViews(t *testing.T) {
	t.Parallel()
	codegentest.TypedDocumentViews(t, common.GenOptions{})
}
