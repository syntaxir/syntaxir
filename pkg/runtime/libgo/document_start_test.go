package libgo

import (
	"context"
	"errors"
	"fmt"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// startDocument returns a Document of repeated items that has parsed once and has been edited since, and
// a count of the calls of its start rule.
func startDocument(t *testing.T) (*documentState, *int) {
	t.Helper()
	main, _ := documentTestRules()
	calls := new(int)
	body := main.Body
	main.Body = func(p *Parser, min int) (*valueimpl.Node, bool) {
		*calls++
		return body(p, min)
	}
	d := testDocumentState(main, "aaaaaaaa", sxirinput.CodePoints)
	if _, err := d.parse(parseOptions{maxDepth: defaultMaxDepth, controls: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.edit(4, 4, "a"); err != nil {
		t.Fatal(err)
	}
	if len(d.memo.slots) == 0 || len(d.edits) != 1 || d.passStats == [2]documentStats{} {
		t.Fatalf("the first parse left %d slots, %d edits and the statistics %+v", len(d.memo.slots), len(d.edits), d.passStats)
	}
	*calls = 0
	return d, calls
}

// cancelAt is a context whose Err reports a cancellation from its at-th call on.
type cancelAt struct {
	context.Context
	at, calls int
	done      chan struct{}
}

func (c *cancelAt) Done() <-chan struct{} { return c.done }

func (c *cancelAt) Err() error {
	if c.calls++; c.calls >= c.at {
		return context.Canceled
	}
	return nil
}

// TestDocumentCancellationAtStart checks that a cancellation before a parse executes, by the check at
// its start among others, keeps the caches of a Document and the statistics of the parse before: only a
// memory stop at that check clears the caches (spec/runtime/parsing.md#memory-limit).
func TestDocumentCancellationAtStart(t *testing.T) {
	early := 0
	for at := 1; ; at++ {
		d, calls := startDocument(t)
		slots, stats, retained := &d.memo.slots[0], d.passStats, d.retainedBytes()
		o := parseOptions{maxDepth: defaultMaxDepth, controls: true, limits: sxirruntime.Limits{Memory: 1 << 30}}
		o.context = &cancelAt{Context: context.Background(), at: at, done: make(chan struct{})}
		_, err := d.parse(o)
		if *calls > 0 {
			break // the pass executed
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled at poll %d the parse returned %v", at, err)
		}
		early++
		if len(d.memo.slots) == 0 || &d.memo.slots[0] != slots || d.retainedBytes() != retained || d.passStats != stats {
			t.Errorf("poll %d: the cancellation left %d slots, %d bytes and the statistics %+v; want the memo of before, %d and %+v", at, len(d.memo.slots), d.retainedBytes(), d.passStats, retained, stats)
		}
		if _, err := d.parse(parseOptions{maxDepth: defaultMaxDepth}); err != nil || d.passStats[0].Reused == 0 {
			t.Errorf("poll %d: the parse after the cancellation returned %v with %+v; want reused results", at, err, d.passStats)
		}
	}
	if early < 2 {
		t.Errorf("%d cancellations before the parse executed; want one at the start check besides the first", early)
	}
}

// TestDocumentMemoryAtStart checks a parse whose memory limit holds the caches of the Document but not
// the text with them: it stops at the check at its start, before it executes, with the statistics of
// the parse before, and clears the caches, so that a parse under the same limit can go on
// (spec/runtime/parsing.md#memory-limit).
func TestDocumentMemoryAtStart(t *testing.T) {
	d, calls := startDocument(t)
	stats, retained := d.passStats, d.retainedBytes()
	_, err := d.parse(parseOptions{maxDepth: defaultMaxDepth, controls: true, limits: sxirruntime.Limits{Memory: retained}})
	var stop *sxirruntime.LimitError
	if !errors.As(err, &stop) || stop.Kind != sxirruntime.LimitMemory || stop.Used <= retained {
		t.Fatalf("with caches of %d bytes the parse returned %v; want a memory stop", retained, err)
	}
	if *calls != 0 || d.passStats != stats {
		t.Errorf("the start rule ran %d times and the statistics are %+v; want no run and %+v", *calls, d.passStats, stats)
	}
	if got := fmt.Sprint(len(d.memo.slots), len(d.runs), len(d.edits), d.retainedBytes()); got != "0 0 0 0" {
		t.Errorf("the stop left slots, runs, edits and bytes of %s; want none", got)
	}
}
