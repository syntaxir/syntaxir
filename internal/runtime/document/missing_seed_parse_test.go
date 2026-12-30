package document_test

import (
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestMissingSeedsEndWithTheirParse requires that a Document keeps none of the insertions that the
// seeds of left recursion recorded in a parse once the parse ends. The memo outlives the parse and keeps
// results of rules that can insert, for which a later parse must replay nothing that it never made: it
// starts without a record of a seed, and it makes and reports the insertions of its own text, as a parse
// of that text from scratch does.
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
	// Every rule of the grammar can insert.
	entries := 0
	d.Memo().Each(func(state.MemoStored) { entries++ })
	if entries == 0 {
		t.Fatal("the memo keeps no result of a rule that can insert")
	}
	// A later parse with the document's table, as Parse makes it.
	p := &state.Parser{Memo: d.Memo()}
	p.StartMissing(8)
	if n := len(p.Missing.Seeds); n != 0 {
		t.Fatalf("a later parse starts with the insertions of %d seeds", n)
	}
	if err := d.Edit(1, 1, "1+"); err != nil { // "+1+1+1"
		t.Fatal(err)
	}
	got, gotErr := d.ParseWith(ParseOptions{MissingTokens: 8})
	want, wantErr := prog.ParseWith("main", "+1+1+1", ParseOptions{MissingTokens: 8})
	if !got.IsValid() || gotErr == nil || wantErr == nil || gotErr.Error() != wantErr.Error() || got.String() != want.String() {
		t.Fatalf("the later parse: %v, %v, want %v, %v", got, gotErr, want, wantErr)
	}
}
