package print_test

import (
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedTSRecognizerLeavesOutMergedRules generates parsers with Documents and a recognizer for
// grammars whose rule r is merged (core.Policy.Merged) and which the recognizer calls only without its
// value: the start rule other, which uses the value, is no entry of the recognizer. The recognizer then
// has the twin of r and leaves r out, and no twin of it is marked as that of a merged rule, while those of
// the tables that a Document parses with are.
func TestGeneratedTSRecognizerLeavesOutMergedRules(t *testing.T) {
	t.Parallel()
	const rules = `
@start
rule other = (x:r {len($x) > 0} "?")* $$
rule r = e*
rule e = "ab" c
rule c = "q"?`
	documents, recognizers := regexp.MustCompile(`(?m)^R\d+\.merged = true;$`), regexp.MustCompile(`(?m)^[QJ]\d+\.merged = true;$`)
	insertions := regexp.MustCompile(`(?m)^I\d+\.merged = true;$`)
	for _, c := range []struct {
		name, src string
		missing   bool
	}{
		{"recognizer", "@start\nrule main = (-r \"!\")* $$" + rules, false},
		{"recognizer of the insertion program", "@start\nrule main = (-r \"!\" #missing)* $$" + rules, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := parseTest(c.src)
			if err != nil {
				t.Fatal(err)
			}
			code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Recognize: true, Document: true})
			if err != nil {
				t.Fatal(err)
			}
			if !documents.Match(code) {
				t.Error("the Node table marks no twin of a merged rule")
			}
			if got := insertions.Match(code); got != c.missing {
				t.Errorf("the insertion table marks a twin of a merged rule: %v, want %v", got, c.missing)
			}
			if m := recognizers.Find(code); m != nil {
				t.Errorf("a recognizer marks the twin of a merged rule: %s", m)
			}
		})
	}
}
