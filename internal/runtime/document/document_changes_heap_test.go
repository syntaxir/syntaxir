package document_test

import (
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestDocumentChangesKeepOneSnapshot inserts a character into each word of a text from the first to the last,
// taking a snapshot and draining the changes after each edit, and checks that the Document then holds little
// more than after the first snapshot. Each snapshot shares the records before the edit with the one before
// it, so a record that kept the other records of its snapshot would keep one snapshot for each edit. The
// control keeps every snapshot and must pass the limit.
func TestDocumentChangesKeepOneSnapshot(t *testing.T) {
	const words = 1500
	prog := mustCompile(t, `rule main = word* $$
rule word = [a-z]+ " " #atomic`)
	live := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	run := func(keep bool) (first, last uint64) {
		base := live()
		d := newChangeTestDocument(t, prog, strings.Repeat("abc ", words), ParseOptions{}, 4)
		held := func() uint64 { h := live(); return h - min(base, h) }
		var kept []any
		for i := range words {
			s, err := d.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			d.DrainChanges()
			if keep {
				kept = append(kept, s)
			}
			s = nil
			if i == 0 {
				first = held()
			}
			// The words before this one have one character more each.
			if err := d.Edit(5*i, 5*i, "z"); err != nil {
				t.Fatal(err)
			}
		}
		last = held()
		runtime.KeepAlive(d)
		runtime.KeepAlive(kept)
		return first, last
	}
	const slack = 4
	first, last := run(false)
	t.Logf("after the first snapshot: %d KB, after %d: %d KB", first>>10, words, last>>10)
	if last > slack*first {
		t.Errorf("the Document holds %d KB after %d snapshots, %d KB after the first", last>>10, words, first>>10)
	}
	if first, last = run(true); last <= slack*first {
		t.Errorf("a caller that keeps every snapshot holds %d KB, %d KB after the first: the measure sees no growth", last>>10, first>>10)
	}
}

// TestDocumentSnapshotAfterABatchLetsGoOfTheOldText takes a snapshot of a long text, deletes all but a
// prefix of it in a batch and takes another. Change notifications keep the first snapshot alive until the
// second is taken. The nodes of the prefix are equal in both, so a second snapshot that shared their records
// would keep the records and the text of the first. The heap with the first snapshot is the control: it must
// pass the limit.
func TestDocumentSnapshotAfterABatchLetsGoOfTheOldText(t *testing.T) {
	const words, kept, limit = 50000, 300, 1 << 20
	prog := mustCompile(t, `rule main = word* $$
rule word = [a-z]+ " " #atomic`)
	live := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	base := live()
	d := newChangeTestDocument(t, prog, strings.Repeat("abc ", words), ParseOptions{}, 4)
	held := func() uint64 { h := live(); return h - min(base, h) }
	if _, err := d.Snapshot(); err != nil {
		t.Fatal(err)
	}
	long := held()
	if err := d.EditBatch(d.Version(), input.TextEdit{Start: 4 * kept, End: 4 * words}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Snapshot(); err != nil {
		t.Fatal(err)
	}
	d.DrainChanges()
	short := held()
	runtime.KeepAlive(d)
	t.Logf("%d KB with the long text, %d KB after the batch", long>>10, short>>10)
	if long <= limit {
		t.Errorf("the first snapshot holds %d KB, within the limit of %d KB: the measure would not see it", long>>10, limit>>10)
	}
	if short > limit {
		t.Errorf("the Document holds %d KB after the batch, over the limit of %d KB", short>>10, limit>>10)
	}
}
