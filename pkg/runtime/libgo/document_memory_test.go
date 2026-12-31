package libgo

import (
	"errors"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// A Document parse under a memory limit counts the history the Document keeps beside its memo table,
// the run records and the edit log, as the engine does (spec/runtime/documents.md): the bytes of an
// edit log, three ints for each edit it has room for, add to the count of a parse that reuses the
// memo; and a Document whose memo, runs and edit log alone pass the limit drops all of them, as
// ResetHistory does, and parses from scratch.
func TestDocumentMemoryLimitCountsEditLog(t *testing.T) {
	main, _ := documentTestRules()
	text := strings.Repeat("a", 2000)
	opts := func(mem uint64) parseOptions {
		return parseOptions{maxDepth: defaultMaxDepth, limits: sxirruntime.Limits{Memory: mem}}
	}
	least := func(what string, ok func(mem uint64) bool) uint64 {
		t.Helper()
		lo, hi := uint64(0), uint64(1<<40)
		if !ok(hi) {
			t.Fatalf("%s: fails under 2^40", what)
		}
		for hi-lo > 1 {
			if mid := lo + (hi-lo)/2; ok(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		return hi
	}
	// parsed returns a Document of text after a parse, whose edit log has room for room edits.
	parsed := func(room int) *documentState {
		d := testDocumentState(main, text, sxirinput.CodePoints)
		if _, err := d.parse(opts(0)); err != nil {
			t.Fatal(err)
		}
		d.edits = make([]documentEdit, 0, room)
		return d
	}
	// An edit holds four int32 fields.
	const editBytes = 4 * 4
	if d := parsed(100); d.historyBytes() != runBytes(d.runs)+100*editBytes {
		t.Fatalf("history of a log with room for 100 edits: %d bytes, want %d and the runs' %d", d.historyBytes(), 100*editBytes, runBytes(d.runs))
	}

	// The count of a parse that reuses the memo grows by the bytes of the log.
	reuse := func(room int) uint64 {
		return least("a parse that reuses the memo", func(mem uint64) bool {
			d := parsed(room)
			_, err := d.parse(opts(mem))
			return err == nil && d.stats.Reused > 0
		})
	}
	if short, long := reuse(0), reuse(1000); long-short != 1000*editBytes {
		t.Fatalf("a parse that reuses the memo counts %d bytes with an empty log, %d with room for 1000 edits; want %d more", short, long, 1000*editBytes)
	}

	// A log that alone passes the limit is dropped with the memo and the runs.
	fresh := least("a first parse", func(mem uint64) bool {
		_, err := testDocumentState(main, text, sxirinput.CodePoints).parse(opts(mem))
		return err == nil
	})
	d := parsed(int(fresh/editBytes) + 1)
	if _, err := d.parse(opts(fresh)); err != nil {
		t.Fatalf("a Document whose log alone passes the limit of a first parse: %v", err)
	}
	if d.stats.Reused != 0 || cap(d.edits) != 0 {
		t.Fatalf("the parse kept its history: stats %+v, room for %d edits", d.stats, cap(d.edits))
	}
}

// A Document parse under a memory limit counts all the Document keeps once: the memo table, the runs
// and the edit log. Each part that grows by some bytes grows the count of a parse that reuses the memo
// by those bytes, and a larger kept child stack grows it by none: the stack is empty between parses, and
// the parse counts it at the most it holds at once, whatever room it has. The parse resets the whole
// history when it alone passes the limit.
func TestDocumentMemoryLimitCountsWhatItRetains(t *testing.T) {
	main, _ := documentTestRules()
	text := strings.Repeat("a", 2000)
	opts := func(mem uint64) parseOptions {
		return parseOptions{maxDepth: defaultMaxDepth, limits: sxirruntime.Limits{Memory: mem}}
	}
	least := func(what string, ok func(mem uint64) bool) uint64 {
		t.Helper()
		lo, hi := uint64(0), uint64(1<<40)
		if !ok(hi) {
			t.Fatalf("%s: fails under 2^40", what)
		}
		for hi-lo > 1 {
			if mid := lo + (hi-lo)/2; ok(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		return hi
	}
	parse := func(d *Document, mem uint64) error {
		_, err := d.State.parse(opts(mem))
		return err
	}
	newDoc := func() *Document { return &Document{State: testDocumentState(main, text, sxirinput.CodePoints)} }
	// parsed returns a Document after a parse, with what grow adds to it.
	parsed := func(grow func(d *Document)) *Document {
		d := newDoc()
		if err := parse(d, 0); err != nil {
			t.Fatal(err)
		}
		grow(d)
		return d
	}
	growths := []struct {
		name  string
		bytes uint64
		grow  func(d *Document)
	}{
		{"nothing", 0, func(*Document) {}},
		{"the memo table", 10_000, func(d *Document) { d.State.memo.slotBytes += 10_000 }},
		{"the edit log", 1000 * 4 * 4, func(d *Document) { d.State.edits = make([]documentEdit, 0, 1000) }},
		{"a larger kept child stack", 0, func(d *Document) { d.State.kids = make([]*valueimpl.Node, 0, 1000) }},
	}
	d := parsed(func(*Document) {})
	want := d.State.memo.chargedBytes() + runBytes(d.State.runs)
	if got := d.State.retainedBytes(); got != want {
		t.Fatalf("a Document retains %d bytes, want the memo's and the runs' %d", got, want)
	}
	reuse := func(grow func(d *Document)) uint64 {
		return least("a parse that reuses the memo", func(mem uint64) bool {
			d := parsed(grow)
			return parse(d, mem) == nil && d.State.stats.Reused > 0
		})
	}
	base := reuse(growths[0].grow)
	// The count is what the Document retains and what the parse takes into use besides; one below
	// it, the parse keeps the history and fails reporting the count.
	var le *sxirruntime.LimitError
	if kept := parsed(func(*Document) {}).State.retainedBytes(); base <= kept {
		t.Errorf("a parse that reuses the memo counts %d bytes, no more than the %d the Document retains", base, kept)
	} else if err := parse(parsed(func(*Document) {}), base-1); !errors.As(err, &le) || le.Kind != sxirruntime.LimitMemory || le.Used != base {
		t.Errorf("a parse under one less than its count %d: %v", base, err)
	}
	for _, g := range growths[1:] {
		if got := reuse(g.grow) - base; got != g.bytes {
			t.Errorf("%d more bytes in %s count %d more, want %d", g.bytes, g.name, got, g.bytes)
		}
	}

	// What the Document keeps alone passes the limit of a first parse: the parse resets it all.
	fresh := least("a first parse", func(mem uint64) bool { return parse(newDoc(), mem) == nil })
	d = parsed(func(d *Document) { d.State.memo.slotBytes += fresh })
	if err := parse(d, fresh); err != nil {
		t.Fatalf("a parse of a Document whose memo alone passes the limit of a first parse: %v", err)
	}
	if d.State.stats.Reused != 0 {
		t.Fatalf("the parse kept the history: stats %+v", d.State.stats)
	}
}
