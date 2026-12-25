package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestNodeTypesGeneratedGoParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testNodeTypesGeneratedGoParity)
}

func testNodeTypesGeneratedGoParity(t *testing.T) {
	goBin := "go"
	codegentest.GeneratedParsersCorpus(t, goBin, codegentest.NodeTypeCases(), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.NodeTypeCases(), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.NodeTypeCases(), codegentest.ConvertRoute())
}
