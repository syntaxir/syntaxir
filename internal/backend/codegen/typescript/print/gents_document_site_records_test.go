package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTSDocumentSiteRecordsAgreeWithEngine holds TypeScript Documents that take site records to the
// engine's Documents over edits that change the length of the text across recorded segments
// (codegentest.SiteRecordCases): each parse counts the same compute units, succeeds or fails alike,
// and evaluates and reuses as many results. Which runs a parse records, and which input their elements
// examined, decide what the parses after it reuse.
func TestTSDocumentSiteRecordsAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.SiteRecordCases {
		if err := c.CheckEdits(); err != nil {
			t.Fatalf("case data: %v", err)
		}
		t.Run(c.Name, func(t *testing.T) {
			edits := make([]contextEdit, len(c.Edits))
			for i, e := range c.Edits {
				edits[i] = contextEdit(e)
			}
			tsDocumentParsesAgree(t, node, c.Grammar, c.Text, edits)
		})
	}
}
