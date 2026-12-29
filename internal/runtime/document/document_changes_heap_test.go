package document_test

import (
	"runtime"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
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
