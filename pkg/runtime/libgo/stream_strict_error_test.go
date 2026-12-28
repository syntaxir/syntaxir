package libgo

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamTailKeepsStrictError checks that a stream with a diagnostic limit retains the strict pass's
// error first, with the latest of the other errors in the rest of the limit, counts it in Total, and
// reports every error to the callback, wherever its commits divide the errors
// (spec/runtime/streaming.md#recovered-errors). The errors reach the tail as the recovery pass delivers
// them (reportRecovered), the strict pass's error first.
func TestStreamTailKeepsStrictError(t *testing.T) {
	for limit := 1; limit <= 4; limit++ {
		for others := 0; others <= 6; others++ {
			for each := 1; each <= 3; each++ {
				name := fmt.Sprintf("limit %d, %d others, %d in each element", limit, others, each)
				calls := 0
				p := &Parser{Stream: &streamInput{diagnostic: func(*sxirvalue.SyntaxError) error { calls++; return nil }}}
				p.Stream.tail.limit = limit
				p.StrictError = &sxirvalue.SyntaxError{Pos: 0}
				p.Recovered = append(p.Recovered, recEntry{err: p.StrictError})
				commit := func() {
					if err := p.reportRecovered(); err != nil {
						t.Fatal(err)
					}
					p.streamSettleErrors()
				}
				want := []int{0}
				for pos := 1; pos <= others; pos++ {
					if pos > others-(limit-1) {
						want = append(want, pos)
					}
					p.Recovered = append(p.Recovered, recEntry{err: &sxirvalue.SyntaxError{Pos: pos}})
					if pos%each == 0 {
						commit()
					}
				}
				commit()
				err := p.Stream.tail.result(p)
				var kept sxirvalue.SyntaxErrors
				var got []int
				if !errors.As(err, &kept) {
					t.Fatalf("%s: %v", name, err)
				}
				var bytes uint64
				for _, e := range kept {
					got = append(got, e.Pos)
					bytes += syntaxErrorSize(e)
				}
				if !reflect.DeepEqual(got, want) || calls != 1+others || p.Stream.tail.bytes != bytes {
					t.Errorf("%s: kept %v after %d callbacks, counting %d bytes; want %v, %d and %d", name, got, calls, p.Stream.tail.bytes, want, 1+others, bytes)
				}
				var truncated *sxirvalue.TruncatedSyntaxErrors
				dropped := uint64(1 + others - len(want))
				if errors.As(err, &truncated) != (dropped > 0) || dropped > 0 && (truncated.Total != uint64(1+others) || truncated.Dropped != dropped) {
					t.Errorf("%s: %+v, want %d dropped", name, err, dropped)
				}
			}
		}
	}
}

// TestStreamSettlesStrictDuplicate checks that a commit which forgets the recovered error that the
// reports left out as equal to the strict pass's error ends the search for it: the later errors, which
// a stream without a diagnostic limit lists at its end, leave out none, while a commit before that error
// was met keeps the search on.
func TestStreamSettlesStrictDuplicate(t *testing.T) {
	strict := &sxirvalue.SyntaxError{Pos: 3}
	other := func(pos int) recEntry { return recEntry{err: &sxirvalue.SyntaxError{Pos: pos}} }
	p := &Parser{Stream: &streamInput{diagnostic: func(*sxirvalue.SyntaxError) error { return nil }}}
	p.Stream.tail.limit = 1
	p.StrictError = strict
	commit := func(errs ...recEntry) {
		p.Recovered = append(p.Recovered, errs...)
		if err := p.reportRecovered(); err != nil {
			t.Fatal(err)
		}
		p.streamSettleErrors()
	}
	commit(recEntry{err: strict})
	if p.StrictError != strict {
		t.Fatal("a commit before the duplicate forgets the strict pass's error")
	}
	commit(other(3), other(5))
	if p.StrictError != nil {
		t.Error("the commit after the duplicate keeps the strict pass's error")
	}
	p.Recovered = append(p.Recovered, other(3))
	if errs := p.recoveredErrors(); len(errs) != 1 {
		t.Errorf("the list after the duplicate holds %d errors, want 1", len(errs))
	}
	if total := p.Stream.tail.total; total != 2 {
		t.Errorf("the tail counts %d errors, want the strict pass's and the one after its duplicate", total)
	}
}
