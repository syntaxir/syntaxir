package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGeneratedUnsharedParsersMatchEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedUnsharedParsersMatchEngine)
}

func testGeneratedUnsharedParsersMatchEngine(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	opts := common.GenOptions{NoOpt: []string{"method-sharing", "literal-sharing"}}
	codegentest.GeneratedParsersCorpus(t, "go", codegentest.Representative(codegentest.GenCorpus(t)), opts)
	codegentest.GeneratedTypesCorpus(t, "go", codegentest.Representative(codegentest.GenCorpus(t)), opts)
}
