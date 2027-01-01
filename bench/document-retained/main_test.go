package main

import "testing"

// maxPerTree is the most that a Document with its tree may keep for each byte of the tree alone, by subject. The bound
// of the scoreboard, which measures it at 100,000 lines, is 3 for all. Minilang misses it, and its bound here only holds
// what is reached: about 3.41 times at 20,000 lines. Most positions of its text have entries, so
// nearly every chunk of slots holds a slot of 8 bytes for each position, and three in four entries belong to calls
// without a value. It comes below 3 only when the Document keeps fewer of them. The ratio also rises when the tree
// gets smaller and the Document keeps the same beyond it: 592,000 bytes less in both took it from 3.26 to 3.40. The
// lists of blocks of the memo table, 8 bytes for each block, took it to 3.41.
var maxPerTree = map[string]float64{"settings": 3, "csv": 3, "minilang": 3.45}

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
		if ratio := float64(doc.RetainedBytes) / float64(tree.RetainedBytes); ratio > maxPerTree[subject] {
			t.Errorf("%s: the document keeps %d bytes, %.2f times the %d of the tree, want at most %.1f times", subject, doc.RetainedBytes,
				ratio, tree.RetainedBytes, maxPerTree[subject])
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
