package libgo

import (
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// historyEdit replaces [start, end) with insert units; drops says whether the edit drops the history.
type historyEdit struct {
	start, end, insert int
	drops              bool
}

// TestDocumentHistoryDropsWithTheText checks which edits drop the history of a Document (spec/runtime/documents.md,
// Edits), on both sides of each boundary, and that every parse gives the tree of a parse from scratch.
func TestDocumentHistoryDropsWithTheText(t *testing.T) {
	for _, c := range []struct {
		name  string
		text  int
		edits []historyEdit
	}{
		{"a quarter of 4096 units", 4096, []historyEdit{{1024, 4096, 0, false}}},
		{"less than a quarter of 4096 units", 4096, []historyEdit{{1023, 4096, 0, true}}},
		{"less than a quarter, and an insertion", 4096, []historyEdit{{1023, 4096, 500, true}}},
		{"less than a quarter that is no integer", 4097, []historyEdit{{1024, 4097, 0, true}}},
		{"nothing of 4095 units", 4095, []historyEdit{{0, 4095, 0, false}}},
		{"nothing of 4096 units", 4096, []historyEdit{{0, 4096, 0, true}, {0, 0, 9, false}}},
		{"another text of the same length", 5000, []historyEdit{{0, 5000, 5000, true}, {9, 10, 1, false}}},
		{"a paste of less than three quarters", 1100, []historyEdit{{5, 5, 3300, false}}},
		{"a paste of more than three quarters", 1100, []historyEdit{{5, 5, 3301, true}, {5, 5, 4401, false}}},
		{"a paste up to 4095 units", 5, []historyEdit{{5, 5, 4090, false}}},
		{"a paste up to 4096 units", 5, []historyEdit{{5, 5, 4091, true}}},
		{"many deletions", 6000, []historyEdit{
			{0, 1500, 0, false}, {0, 1500, 0, false}, {0, 1500, 0, false}, {0, 1, 0, true}, {0, 1400, 0, false}, {0, 99, 0, false}}},
		{"the longest text after a drop", 40000, []historyEdit{{5000, 40000, 0, true}, {0, 3750, 0, false}, {0, 1, 0, true}}},
		{"the new text before the old one goes", 5000, []historyEdit{{0, 0, 5000, false}, {5000, 10000, 0, false}}},
		{"small edits", 50000, []historyEdit{{0, 1, 0, false}, {49000, 49000, 3, false}, {7, 9, 1, false}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			main, _ := documentTestRules()
			d := testDocumentState(main, strings.Repeat("a", c.text), sxirinput.CodePoints)
			o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
			if _, err := d.parse(o); err != nil {
				t.Fatal(err)
			}
			n := c.text
			for i, e := range c.edits {
				if err := d.edit(e.start, e.end, strings.Repeat("a", e.insert)); err != nil {
					t.Fatal(err)
				}
				n += e.insert - (e.end - e.start)
				if dropped := len(d.edits) == 0; dropped != e.drops {
					t.Fatalf("edit %d: dropped the history: %t, want %t", i, dropped, e.drops)
				}
				root, err := d.parse(o)
				if err != nil {
					t.Fatal(err)
				}
				if e.drops && d.stats.Reused != 0 {
					t.Fatalf("edit %d: the parse after the drop reused %d results", i, d.stats.Reused)
				}
				elems := resolvedElems(root)
				if len(elems) != n {
					t.Fatalf("edit %d: %d elements, want %d", i, len(elems), n)
				}
				for j, v := range elems {
					if v.Start() != j || v.End() != j+1 {
						t.Fatalf("edit %d: element %d at [%d,%d)", i, j, v.Start(), v.End())
					}
				}
			}
		})
	}
}

// TestDocumentHistoryLengthStartsAgain checks that every drop of the history starts the longest text again at the
// current one: the edit after it keeps a third of the current text, and less than a quarter of the longest one.
func TestDocumentHistoryLengthStartsAgain(t *testing.T) {
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	for _, c := range []struct {
		name  string
		drop  func(d *documentState)
		drops bool
	}{
		{"no drop", func(*documentState) {}, true},
		{"reset", func(d *documentState) { d.resetHistory() }, false},
		{"stopped parse", func(d *documentState) { d.dropMemo() }, false},
		{"full log", func(d *documentState) {
			defer func(n int) { maxDocumentEdits = n }(maxDocumentEdits)
			maxDocumentEdits = len(d.edits)
			if err := d.edit(0, 1, "a"); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			main, _ := documentTestRules()
			d := testDocumentState(main, strings.Repeat("a", 20000), sxirinput.CodePoints)
			if _, err := d.parse(o); err != nil {
				t.Fatal(err)
			}
			if err := d.edit(0, 14000, ""); err != nil {
				t.Fatal(err)
			}
			c.drop(d)
			if err := d.edit(0, 4000, ""); err != nil {
				t.Fatal(err)
			}
			if dropped := len(d.edits) == 0; dropped != c.drops {
				t.Fatalf("the edit dropped the history: %t, want %t", dropped, c.drops)
			}
		})
	}
}
