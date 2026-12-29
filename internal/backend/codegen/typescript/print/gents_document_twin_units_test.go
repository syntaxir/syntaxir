package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// twinLink matches the line of the generated parser that links a value-free twin to its rule.
var twinLink = regexp.MustCompile(`(?m)^\S+\.valued = \S+;\n`)

// TestTSDocumentTwinCallsAnsweredByRuleEntries checks that the first parse of a Document of the
// TypeScript library answers the calls of a value-free twin that no entry of the twin answers by the
// entries of its rule, as the engine's Document does (TestDocumentMergedRules), and
// so counts the engine's compute units. No rule of the grammar is merged, so that only these entries
// answer the calls. As a negative
// control, the parser whose twins are not linked to their rules must count other units.
func TestTSDocumentTwinCallsAnsweredByRuleEntries(t *testing.T) {
	node := tooltest.RequireNode(t)
	src := strings.ReplaceAll(codegentest.UnmergedTwinGrammar, "LIT", "abcdefghij")
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	prog := mustCompile(t, src)
	inputs := []string{strings.Repeat("abcdefghij?;", 2), strings.Repeat("abcdefghij?;", 10)}
	var want []string
	for _, in := range inputs {
		d, err := prog.NewDocumentWith("main", in, engine.ParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		var units uint64
		o := d.ParseDefaults()
		o.ComputeReport = &units
		_, err = d.ParseWith(o)
		want = append(want, fmt.Sprintf("%d/%v", units, err == nil))
	}
	quoted, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(documentUnitsScript, "INPUTS", string(quoted), 1)
	run := func(mutate func(string) string) string {
		code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
		if err != nil {
			t.Fatal(err)
		}
		src := string(code)
		if mutate != nil {
			src = mutate(src)
		}
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + script, "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, _ := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		return strings.TrimSpace(string(out))
	}
	w := strings.Join(want, " ")
	if got := run(nil); got != w {
		t.Fatalf("Document units: %s, want the engine's %s", codegentest.Clip(got, 0), w)
	}
	t.Logf("units: %s", w)
	if got := run(func(src string) string {
		if !twinLink.MatchString(src) || strings.Contains(src, ".merged = true;") {
			t.Fatal("the parser links no twin to its rule, or marks one as that of a merged rule")
		}
		return twinLink.ReplaceAllString(src, "")
	}); got == w {
		t.Errorf("the parser whose twins are not linked to their rules counts the engine's units %s", w)
	}
}

// TestTSDocumentTwinCallsAgreeWithEngine holds a TypeScript Document of the same grammar to the engine's
// Document over codegentest.DocumentTwinEntriesEdits.
func TestTSDocumentTwinCallsAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	edits := make([]contextEdit, len(codegentest.DocumentTwinEntriesEdits))
	for i, e := range codegentest.DocumentTwinEntriesEdits {
		edits[i] = contextEdit(e)
	}
	tsDocumentParsesAgree(t, node, codegentest.DocumentTwinEntriesGrammar, codegentest.DocumentTwinEntriesText(20), edits)
}

// TestTSDocumentMergedRulesAgreeWithEngine holds TypeScript Documents that evaluate rules with and without
// their values to the engine's Documents, first and after each round of edits
// (codegentest.MergedRuleCases). The engine holds the cases to the results and the units of the parse
// from scratch.
func TestTSDocumentMergedRulesAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.MergedRuleCases() {
		t.Run(c.Name, func(t *testing.T) {
			rounds := make([][]contextEdit, len(c.Rounds))
			for i, r := range c.Rounds {
				for _, e := range r {
					rounds[i] = append(rounds[i], contextEdit(e))
				}
			}
			tsDocumentRoundsAgree(t, node, c.Grammar, c.Text, rounds)
		})
	}
}
