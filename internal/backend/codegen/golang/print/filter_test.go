package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestFilterGeneratedGoParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testFilterGeneratedGoParity)
}

func testFilterGeneratedGoParity(t *testing.T) {
	goBin := "go"
	codegentest.GeneratedParsersCorpus(t, goBin, codegentest.FilterCases(), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.FilterCases(), common.GenOptions{})
}
