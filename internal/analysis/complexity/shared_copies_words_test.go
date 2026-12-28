package complexity

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/testing/starttest"
)

// TestWordOverRepeatedCopy checks that a word does not exclude a path that evaluates, before the
// end of the word, a copying operation that repeats (wordExcludes), and that it excludes the path
// when no operation repeats, or when the path fails before the operation.
func TestWordOverRepeatedCopy(t *testing.T) {
	g, err := parser.Parse("@start\nrule s = x:w \"d\" &{text($x) + \"y\" == \"q\"} \"f\"\nrule w = [b]+\n")
	if err != nil {
		t.Fatal(err)
	}
	k, _, err := prepareBaseClassifier(starttest.MarkAll(g), "s", nil)
	if err != nil {
		t.Fatal(err)
	}
	k.classify()
	seq := k.ruleBody("s").(*core.Seq)
	copies := k.copiesOf([]*cont{{items: seq.Items}})
	if len(copies) != 1 {
		t.Fatalf("%d copying operations, want 1", len(copies))
	}
	// The path after the call of w.
	path := []*cont{{items: seq.Items[1:]}}
	for _, c := range []struct {
		word   string
		copies map[core.Node]bool
		want   bool
	}{
		{"de", nil, true},
		{"de", copies, false},
		{"ce", copies, true},
	} {
		if got := k.wordExcludes(path, word{text: []rune(c.word)}, false, c.copies); got != c.want {
			t.Errorf("word %q with %d repeated copies: excluded %v, want %v", c.word, len(c.copies), got, c.want)
		}
	}
}
