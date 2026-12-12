package print_test

import (
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// unitsSuffix matches the units at the end of a line of TSNestingRuns.
var unitsSuffix = regexp.MustCompile(`(?m) units=[0-9-]+$`)

// TestSkipStoresAtTheNestingLimitTS is TestSkipStoresAtTheNestingLimitGenerated for the generated
// TypeScript parsers: the skip of a guard leaves the memo as the evaluation of the alternative does,
// with or without limit controls and in the batch parse of a parser with Documents.
func TestSkipStoresAtTheNestingLimitTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	noGuards := []string{corepass.PassGuards}
	variants := []common.GenOptions{
		{NoOpt: noGuards},
		{},
		{NoLimitControls: true},
		{NoLimitControls: true, NoOpt: noGuards},
		{NoLimitControls: true, Document: true},
		{Document: true},
	}
	runs := codegentest.TSNestingRuns(t, node, codegentest.SkipStoreSrc, variants, codegentest.SkipStoreLimits, codegentest.SkipStoreInputs)
	want := unitsSuffix.ReplaceAllString(runs[0], "")
	for k := 1; k < len(runs); k++ {
		if k == 1 && runs[k] != runs[0] {
			t.Errorf("the parser with guards differs from the parser without them, units included\n with    %s\n without %s", runs[k], runs[0])
		}
		if got := unitsSuffix.ReplaceAllString(runs[k], ""); got != want {
			t.Errorf("variant %+v differs from the parser without guards\n got  %s\n want %s", variants[k], got, want)
		}
	}
	for _, line := range strings.Split(want, "\n") {
		if strings.HasPrefix(line, `5 "x((((y" `) && strings.Contains(line, `"err":"`) {
			t.Errorf("the stored failure does not decide the parse under the limit 5: %s", line)
		}
	}
	if !strings.Contains(want, "nesting too deep") {
		t.Errorf("no input reaches the nesting limit:\n%s", want)
	}
}
