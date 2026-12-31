package main

import "testing"

// maxPerTree is the most that a Document with its tree may keep for each byte of the tree alone: the bound of the
// scoreboard, which measures it at 100,000 lines.
const maxPerTree = 3

// Every subject parses its text, and a Document with its tree keeps more than the tree alone, and at most
// maxPerTree times as much.
func TestMeasure(t *testing.T) {
	for _, subject := range []string{"settings", "csv", "minilang"} {
		tree, err := measure(subject, "tree", 20000)
		if err != nil {
			t.Fatalf("%s tree: %v", subject, err)
		}
		doc, err := measure(subject, "document", 20000)
		if err != nil {
			t.Fatalf("%s document: %v", subject, err)
		}
		if tree.RetainedBytes <= 0 || doc.RetainedBytes <= tree.RetainedBytes {
			t.Errorf("%s: tree %d bytes, document %d bytes; want 0 < tree < document", subject, tree.RetainedBytes, doc.RetainedBytes)
		}
		if doc.RetainedBytes > maxPerTree*tree.RetainedBytes {
			t.Errorf("%s: the document keeps %d bytes, %.2f times the %d of the tree, want at most %d times", subject, doc.RetainedBytes,
				float64(doc.RetainedBytes)/float64(tree.RetainedBytes), tree.RetainedBytes, maxPerTree)
		}
		if tree.InputBytes != doc.InputBytes {
			t.Errorf("%s: the tree and the document read different texts (%d and %d bytes)", subject, tree.InputBytes, doc.InputBytes)
		}
	}
	if _, err := measure("nosuch", "tree", 10); err == nil {
		t.Error("an unknown subject: no error")
	}
	if _, err := measure("csv", "nosuch", 10); err == nil {
		t.Error("an unknown -what: no error")
	}
}
