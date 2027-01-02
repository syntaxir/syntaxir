package main

import "testing"

// maxPerTree is the most that a Document with its tree may keep for each byte of the tree alone, after its
// first parse and after edits: the bound of the scoreboard, which measures it at 100,000 lines.
const maxPerTree = 3

// Every subject parses its text, and a Document with its tree keeps more than the tree alone, and at most
// maxPerTree times as much, also after edits.
func TestMeasure(t *testing.T) {
	for _, subject := range []string{"settings", "csv", "minilang"} {
		tree, err := measure(subject, "tree", 20000, 0)
		if err != nil {
			t.Fatalf("%s tree: %v", subject, err)
		}
		for _, edits := range []int{0, 200} {
			doc, err := measure(subject, "document", 20000, edits)
			if err != nil {
				t.Fatalf("%s document after %d edits: %v", subject, edits, err)
			}
			if tree.RetainedBytes <= 0 || doc.RetainedBytes <= tree.RetainedBytes {
				t.Errorf("%s after %d edits: tree %d bytes, document %d bytes; want 0 < tree < document", subject, edits, tree.RetainedBytes, doc.RetainedBytes)
			}
			if ratio := float64(doc.RetainedBytes) / float64(tree.RetainedBytes); ratio > maxPerTree {
				t.Errorf("%s after %d edits: the document keeps %d bytes, %.2f times the %d of the tree, want at most %d times", subject, edits,
					doc.RetainedBytes, ratio, tree.RetainedBytes, maxPerTree)
			}
			if tree.InputBytes != doc.InputBytes {
				t.Errorf("%s: the tree and the document read different texts (%d and %d bytes)", subject, tree.InputBytes, doc.InputBytes)
			}
		}
	}
	if _, err := measure("nosuch", "tree", 10, 0); err == nil {
		t.Error("an unknown subject: no error")
	}
	if _, err := measure("csv", "nosuch", 10, 0); err == nil {
		t.Error("an unknown -what: no error")
	}
	if _, err := measure("csv", "tree", 10, 1); err == nil {
		t.Error("edits of a tree: no error")
	}
}
