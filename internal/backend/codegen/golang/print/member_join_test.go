package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestMemberAccessOnJoinGeneratedGoParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testMemberAccessOnJoinGeneratedGoParity)
}

func testMemberAccessOnJoinGeneratedGoParity(t *testing.T) {
	goBin := "go"
	codegentest.GeneratedParsersCorpus(t, goBin, append(codegentest.JoinMemberCases(), codegentest.TypedJoinMemberCases()...), common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.JoinMemberCases(), codegentest.ConvertRoute(), 0)
	codegentest.GeneratedTypesCorpus(t, goBin, codegentest.TypedJoinMemberCases(), codegentest.ConvertRoute(), 0)
}
