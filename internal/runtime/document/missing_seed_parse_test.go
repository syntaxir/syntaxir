package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestMissingSeedsEndWithTheirParse requires that a Document keeps none of the insertions that the
// seeds of left recursion recorded in a parse once the parse ends. The memo table outlives the parse,
// and a lookup in a later parse replays the insertions recorded for the entry it finds
// (MissingSeedEvents), so an entry that the later parse finds or recycles would replay insertions
// that its own evaluation never made; the bytes they hold are not among those the document retains.
func TestMissingSeedsEndWithTheirParse(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = e $$\nrule e = e \"+\" n / n\nrule n = \"1\" #missing\n")
	d, err := prog.NewDocumentWith("main", "+1+1", ParseOptions{MissingTokens: 8})
	if err != nil {
		t.Fatal(err)
	}
	// The parse inserts the missing "1" at 0, inside the seed of e, and reports it.
	if n, err := d.ParseWith(ParseOptions{MissingTokens: 8}); !n.IsValid() || err == nil {
		t.Fatalf("the parse inserted nothing: %v, %v", n, err)
	}
	// A later parse with the document's table, as Parse makes it.
	p := &state.Parser{Memo: d.Memo()}
	p.StartMissing(8)
	entries, replayed := 0, 0
	d.Memo().Each(func(e *state.MemoEntry) {
		entries++
		replayed += len(p.MissingSeedEvents(e))
	})
	t.Logf("%d entries", entries)
	if replayed != 0 {
		t.Fatalf("the document keeps %d insertions of the seeds of an earlier parse", replayed)
	}
}
