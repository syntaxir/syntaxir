package document_test

import (
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The end of a parse clears only the part of the stack of repetition values that the parse used, so
// its work does not grow with the capacity that earlier parses left
// (spec/runtime/documents.md#work-of-a-document-parse). The stack the Document keeps has room far
// beyond what the parse after a one-character edit pushes, and a node in its last slot: the parse
// must leave that node where it is and every other slot empty.
func TestDocumentClearsOnlyTheStackItUsed(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = line* $$
rule line = item+ "\n"
rule item = [a-z] " "`)
	text := strings.Repeat("a \n", 100) + strings.Repeat("b ", 1000) + "\n" + strings.Repeat("a \n", 10)
	edit := 100*3 + 500*2 // inside the long line
	const room = 1 << 16
	budgetDocumentVariants(t, func(t *testing.T, base ParseOptions) {
		d, err := prog.NewDocumentWith("main", text, base)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(edit, edit+1, "c"); err != nil {
			t.Fatal(err)
		}
		sentinel := &valueimpl.Node{}
		kids := make([]*valueimpl.Node, room)
		kids[room-1] = sentinel
		d.SetKids(kids[:0])
		if _, err := d.Parse(); err != nil {
			t.Fatal(err)
		}
		got := d.Kids()
		if len(got) != 0 || cap(got) != room {
			t.Fatalf("the parse left a stack of length %d and capacity %d, want 0 and %d", len(got), cap(got), room)
		}
		if &got[:room][0] != &kids[0] {
			t.Fatal("the parse replaced the stack it was given")
		}
		for i, n := range kids[:room-1] {
			if n != nil {
				t.Fatalf("the parse left a node in slot %d of its stack", i)
			}
		}
		if kids[room-1] != sentinel {
			t.Fatal("the parse cleared a slot of its stack beyond what it used")
		}
	})
}
