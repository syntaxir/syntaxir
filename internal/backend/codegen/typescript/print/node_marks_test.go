package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestMarkedNodesMatchEngine compares the nodes of TypeScript parsers on codegentest.MarkCorpus with those of the
// engine, which finds a node that misses its mark, and one whose mark outlasts the rule that made it: a later rule of
// the parse then names the node. Its controls are a library whose nodes have no mark and one that ends no mark. The
// comparison reads JSON, which has no rule name of an error value, so it does not see a recovered error without its
// mark. There is no walk for marks that stay in the results: a mark counts only during the parse that made it (isFresh
// in the library), so one that is left after it is no fault.
func TestMarkedNodesMatchEngine(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases, opts := codegentest.MarkCorpus(), common.GenOptions{SourceInfo: true}
	codegentest.TSParsersCorpus(t, node, cases, opts)
	for _, c := range []struct{ name, from, to string }{
		{"no mark", "this.fresh = fresh ? era : null;", "this.fresh = null;"},
		{"no end of a mark", "if (n.fresh === era) n.fresh = null;", ""},
	} {
		var changed atomic.Bool
		change := func(src string) string {
			out := strings.Replace(src, c.from, c.to, 1)
			if out != src {
				changed.Store(true)
			}
			return out
		}
		if got := codegentest.TSParsersMismatches(t, node, cases, opts, change); !changed.Load() || len(got) == 0 {
			t.Errorf("%s: the comparison finds no difference (the library was changed: %t)", c.name, changed.Load())
		}
	}
}
