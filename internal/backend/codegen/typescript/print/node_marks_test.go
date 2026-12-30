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
// engine, which finds a node that misses its mark. Its control is a library whose nodes have no mark. A mark that
// stays is no fault here: it counts only during the parse that made it (isFresh in the library), so there is nothing
// for a walk of the results or of a Document to find.
func TestMarkedNodesMatchEngine(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases, opts := codegentest.MarkCorpus(), common.GenOptions{SourceInfo: true}
	codegentest.TSParsersCorpus(t, node, cases, opts)
	var dropped atomic.Bool
	drop := func(src string) string {
		out := strings.Replace(src, "this.fresh = fresh ? era : null;", "this.fresh = null;", 1)
		if out != src {
			dropped.Store(true)
		}
		return out
	}
	if got := codegentest.TSParsersMismatches(t, node, cases, opts, drop); !dropped.Load() || len(got) == 0 {
		t.Errorf("the comparison finds no missing mark (the mark was dropped: %t)", dropped.Load())
	}
}
