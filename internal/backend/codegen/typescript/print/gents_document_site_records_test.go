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

// TestTSDocumentFirstParseUnitsAgreeWithEngine holds the first parse of TypeScript Documents to the
// engine's on the cases where a Document stores results that a parse from scratch does not
// (codegentest.FirstParseUnitsCases and codegentest.WalkKeyUnitsCases), which the engine holds to the units of the parse from scratch.
func TestTSDocumentFirstParseUnitsAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range append(append([]codegentest.FirstParseUnitsCase(nil), codegentest.FirstParseUnitsCases...), codegentest.WalkKeyUnitsCases...) {
		t.Run(c.Name, func(t *testing.T) {
			tsDocumentParsesAgree(t, node, c.Grammar, c.Text, nil)
		})
	}
}

// TestTSDocumentBelowMinimumAgreesWithEngine holds TypeScript Documents whose walks reach records before
// they have their minimum to the engine's Documents, which take them there
// (codegentest.BelowMinimumCases). The engine holds the cases to the results and the units of the parse
// from scratch.
func TestTSDocumentBelowMinimumAgreesWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range append(codegentest.BelowMinimumCases(), codegentest.BelowMinimumEvery(5)) {
		t.Run(c.Name, func(t *testing.T) {
			var edits []contextEdit
			for _, e := range c.Edits() {
				edits = append(edits, contextEdit(e))
			}
			tsDocumentParsesAgree(t, node, c.Grammar, c.Text, edits)
		})
	}
}

// TestTSDocumentLookaheadEntriesAgreeWithEngine holds TypeScript Documents whose memoized rules are
// called inside lookaheads to the engine's Documents, which store for such a call an entry that answers
// the calls outside the lookahead too: over the edits after which an entry that lagged is dropped and
// the rule is evaluated again inside a lookahead (codegentest.LookaheadEntryCases), and on the first
// parse (codegentest.LookaheadFirstParseCases and the grammars of codegentest.LookaheadReplayCases). The
// engine holds them to the units of the parse from scratch.
func TestTSDocumentLookaheadEntriesAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.LookaheadEntryCases {
		t.Run(c.Name, func(t *testing.T) {
			edits := make([]contextEdit, len(c.Edits))
			for i, e := range c.Edits {
				edits[i] = contextEdit(e)
			}
			tsDocumentParsesAgree(t, node, c.Grammar, c.Text, edits)
		})
	}
	first := append([]codegentest.FirstParseUnitsCase(nil), codegentest.LookaheadFirstParseCases...)
	for _, c := range codegentest.LookaheadReplayCases {
		for _, text := range c.Texts {
			first = append(first, codegentest.FirstParseUnitsCase{Name: c.Name + " " + text, Grammar: c.Grammar, Text: text})
		}
	}
	for _, c := range first {
		t.Run(c.Name, func(t *testing.T) {
			tsDocumentParsesAgree(t, node, c.Grammar, c.Text, nil)
		})
	}
}
