package state_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestSkipListUnplacedContents checks the values of a walk that placed no list, on every backend: each item's
// length is the rest of the run, so the parse of a^n has the values n, n-1, ..., 1. The sizes are below and above the
// hot span. Above it, the first walk of the hot site passes positions that no walk marked, so it places nothing, and
// the walks after it place their lists.
func TestSkipListUnplacedContents(t *testing.T) {
	prog := enginetest.MustCompile(t, codegentest.ListContentsGrammar)
	for _, n := range []int{10, 100} {
		node, err := prog.ParseWith("main", strings.Repeat("a", n), engine.ParseOptions{})
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		got, err := json.Marshal(node)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]string, n)
		for i := range want {
			want[i] = fmt.Sprint(n - i)
		}
		// The node of main holds the list node of the repetition.
		w := fmt.Sprintf(`{"start":0,"end":%[1]d,"value":[{"start":0,"end":%[1]d,"value":[%[2]s]}],"rule":"main"}`, n, strings.Join(want, ","))
		if string(got) != w {
			t.Fatalf("n=%d: got %s, want %s", n, got, w)
		}
	}
}
