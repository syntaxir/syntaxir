//go:build !sxir_snapshot_sharing_reference

package document_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
)

func TestSnapshotSharedChildRunsAfterMiddleEdit(t *testing.T) {
	if !document.SnapshotChildChunksEnabled {
		t.Skip("child run reference")
	}
	if !state.DocumentShifts {
		t.Skip("the reference build copies reused values, so no record of the earlier snapshot is shared")
	}
	prog := mustCompile(t, `rule main = item* $$
rule item = [a-z]`)
	d, err := prog.NewDocument("main", strings.Repeat("a", 4096))
	if err != nil {
		t.Fatal(err)
	}
	first, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// wide returns the index and the record of the list of n elements in the graph of s.
	wide := func(s *document.Snapshot, n int) (int, document.SnapshotRecord) {
		for i := 0; i < s.Graph().Count(); i++ {
			if r := s.Graph().At(i); s.Graph().ChildCount(r) == n {
				return i, r
			}
		}
		t.Fatalf("no record of %d children", n)
		return 0, nil
	}
	// An edit that keeps the length and the number of elements changes no field of the wide record,
	// whose children are numbered in order, so the record is shared whole.
	if err := d.Edit(2048, 2049, "b"); err != nil {
		t.Fatal(err)
	}
	second, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	i, old := wide(first, 4096)
	if second.Graph().At(i) != old {
		t.Fatal("an edit inside the wide list did not share its record")
	}
	if got, want := resultJSON(second.Materialize(), second.Error()), resultJSON(prog.ParseWith("main", d.Text(), ParseOptions{})); got != want {
		t.Fatal("shared children differ from fresh parse")
	}
	// Deleting an element changes the wide record, which shares the runs of children before it.
	if err := d.Edit(3000, 3001, ""); err != nil {
		t.Fatal(err)
	}
	third, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, changed := wide(third, 4095)
	chunks := third.Graph().ChildChunks(changed)
	if chunks == nil || third.Graph().HasChildSlice(changed) {
		t.Fatal("wide changed record has no shared child runs")
	}
	if document.ChunkChildID(chunks, 0, 0) != second.Graph().ChildID(old, 0) || document.ChunkChildID(chunks, 7, 255) != second.Graph().ChildID(old, 2047) {
		t.Fatal("child IDs changed before the edit")
	}
	if got, want := resultJSON(third.Materialize(), third.Error()), resultJSON(prog.ParseWith("main", d.Text(), ParseOptions{})); got != want {
		t.Fatal("second shared generation differs from fresh parse")
	}
	if first.Text()[2048] != 'a' || second.Text()[2048] != 'b' || len(second.Text()) != 4096 || len(third.Text()) != 4095 {
		t.Fatal("a retained version changed")
	}
	fourth, err := d.SnapshotWith(ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sharedChunked := false
	for i := 0; i < third.Graph().Count(); i++ {
		if r := third.Graph().At(i); third.Graph().Chunked(r) && fourth.Graph().At(i) == r && fourth.Graph().ChildChunks(r) == third.Graph().ChildChunks(r) {
			sharedChunked = true
			break
		}
	}
	if !sharedChunked || resultJSON(fourth.Materialize(), fourth.Error()) != resultJSON(third.Materialize(), third.Error()) {
		t.Fatal("unchanged capture did not preserve shared child runs")
	}
	runtime.KeepAlive(first)
	runtime.KeepAlive(second)
	runtime.KeepAlive(third)
}

func TestSnapshotSharedRecordsAndInterruption(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls reference")
	}
	prog := mustCompile(t, `rule main = item* $$
rule item = [a-z]`)
	snapshotVariants(t, func(t *testing.T, o ParseOptions) {
		d, err := prog.NewDocumentWith("main", strings.Repeat("a", 4096), o)
		if err != nil {
			t.Fatal(err)
		}
		first, err := d.SnapshotWith(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Edit(0, 1, "b"); err != nil {
			t.Fatal(err)
		}
		second, err := d.SnapshotWith(o)
		if err != nil || !second.Graph().Shared() {
			t.Fatal("shared capture", err)
		}
		shared := 0
		for i := range first.Graph().NodeCount() {
			if second.Graph().At(i) == first.Graph().At(i) {
				shared++
			}
		}
		if shared < 4000 || first.Text()[0] != 'a' || second.Text()[0] != 'b' {
			t.Fatal("insufficient exact reuse or changed prior text", shared)
		}
		if resultJSON(second.Materialize(), second.Error()) != resultJSON(prog.ParseWith("main", d.Text(), o)) {
			t.Fatal("shared graph differs from fresh parse")
		}
		ctx := &snapshotPhaseContext{Context: context.Background(), done: make(chan struct{}), phase: "shareSnapshotGraph"}
		o.Context = ctx
		interrupted, err := d.SnapshotWith(o)
		if interrupted != nil || !errors.Is(err, context.Canceled) || !ctx.seen || d.Memo().Len() != 0 {
			t.Fatal("share interruption", interrupted, err)
		}
		o.Context = nil
		retry, err := d.SnapshotWith(o)
		if retry == nil || err != nil || resultJSON(retry.Materialize(), retry.Error()) != resultJSON(prog.ParseWith("main", d.Text(), o)) {
			t.Fatal("retry", err)
		}
		runtime.KeepAlive(first)
		runtime.KeepAlive(second)
	})
}

func TestSnapshotSharingAcrossEditsPreservesOldVersions(t *testing.T) {
	prog := mustCompile(t, `rule main = item* $$
rule item = [a-z]`)
	snapshotVariants(t, func(t *testing.T, o ParseOptions) {
		d, err := prog.NewDocumentWith("main", strings.Repeat("a", 4096), o)
		if err != nil {
			t.Fatal(err)
		}
		var versions []*Snapshot
		var expected []string
		capture := func() {
			s, err := d.SnapshotWith(o)
			if err != nil || s == nil {
				t.Fatal("capture", err)
			}
			fresh := resultJSON(prog.ParseWith("main", s.Text(), o))
			if got := resultJSON(s.Materialize(), s.Error()); got != fresh {
				t.Fatal("fresh parse mismatch")
			}
			versions = append(versions, s)
			expected = append(expected, fresh)
		}
		capture()
		for _, edit := range []struct {
			start, end int
			text       string
		}{
			{0, 1, "b"}, {2048, 2049, "c"}, {0, 0, "z"},
			{0, 1, ""}, {4095, 4096, "d"}, {4096, 4096, "e"},
		} {
			if err := d.Edit(edit.start, edit.end, edit.text); err != nil {
				t.Fatal(err)
			}
			capture()
		}
		for i, s := range versions {
			if resultJSON(s.Materialize(), s.Error()) != expected[i] {
				t.Fatalf("old version %d changed", i)
			}
		}
	})
}
