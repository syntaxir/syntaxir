package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestDirectListsTS compares TypeScript parsers that take the list of a concat as it is with the engine:
// results, errors and units, on the grammars that have such lists (codegentest.SameListCases). With
// Documents every list is copied, so the parser is the one without the setting.
func TestDirectListsTS(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	on := map[string]int{"direct-lists": 1}
	for _, m := range codegentest.TSParsersUnitsMismatches(t, node, codegentest.SameListCases(), common.GenOptions{Opt: on}, nil) {
		t.Error(m)
	}
	for _, c := range codegentest.SameListCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		bundle := func(document bool, opt map[string]int) string {
			b, err := codegentest.GenerateTSBundle(g, common.GenOptions{Package: "lists", Start: "main", Document: document, Opt: opt})
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		if bundle(false, on) == bundle(false, nil) {
			t.Errorf("%s: the setting changes nothing", c.Name)
		}
		if bundle(true, on) != bundle(true, nil) {
			t.Errorf("%s: the setting changes a parser with Documents", c.Name)
		}
	}
}
