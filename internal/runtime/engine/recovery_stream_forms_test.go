//go:build !sxir_budget_controls_reference

package engine_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamRecoveryForms checks the passes of every form of a parse of a start rule with a #stream
// repetition, in both position units, on valid and invalid inputs: the reader parses return the
// value, the errors and the units of the string parse, recognition its errors, the prefix parse its
// value and errors, the stream its units, and each form the same on every backend.
func TestStreamRecoveryForms(t *testing.T) {
	t.Parallel()
	cases := append(streamCases[:len(streamCases):len(streamCases)], recoveryCase{"wide", `@start
rule main = h:"é\n" xs:item* #stream $$
rule item = "é" ";" #missing "\n"`, "main", []string{"é\n", "é\né;\né;\n", "é\né;\né\né;\n", "é\né\né\n", "é\né;\né"}})
	for _, c := range cases {
		p, err := compileTestSource(c.grammar, c.start, enginetest.WithSourceInfo())
		if err != nil {
			t.Fatal(err)
		}
		for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			opts := append(recovering[:len(recovering):len(recovering)], engine.WithUnit(unit))
			for _, in := range c.inputs {
				first := map[string]passOutcome{}
				for _, b := range streamBackends {
					q := p.OnBackend(b)
					got := map[string]passOutcome{}
					for _, e := range streamEntries {
						o := e.run(q, in, opts...)
						got[e.name] = o
						if f, ok := first[e.name]; !ok {
							first[e.name] = o
						} else if o != f {
							t.Errorf("%s, %v, %q, %s on %v: %v, closure %v", c.name, unit, in, e.name, b, o, f)
						}
					}
					want := got["parse"]
					for _, name := range []string{"reader", "reader at"} {
						if got[name] != want {
							t.Errorf("%s, %v, %q on %v: %s %v, string parse %v", c.name, unit, in, b, name, got[name], want)
						}
					}
					for _, name := range []string{"recognize", "prefix", "stream"} {
						if got[name].err != want.err {
							t.Errorf("%s, %v, %q on %v: %s error %q, string parse %q", c.name, unit, in, b, name, got[name].err, want.err)
						}
					}
					if got["stream"].units != want.units {
						t.Errorf("%s, %v, %q on %v: the stream counts %d units, the string parse %d", c.name, unit, in, b, got["stream"].units, want.units)
					}
				}
			}
		}
	}
}

// TestStreamRecoveryTrace checks that a traced parse whose recovery pass resumes reports the call of
// the start rule in both passes, each entered at the beginning of the input and ended, with the calls
// of the pass inside it.
func TestStreamRecoveryTrace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		streamCase int
		input      string
	}{{0, "axb"}, {1, "h(axb)"}} {
		p, err := compileTestSource(streamCases[c.streamCase].grammar, "main")
		if err != nil {
			t.Fatal(err)
		}
		// The strict pass matches the first item and fails in the second; the recovery pass
		// resumes at the second, and fails to match a third.
		want := []string{
			"enter main 1 0", "enter item 2", "exit item true", "enter item 2", "exit item false", "exit main false",
			"enter main 1 0", "enter item 2", "exit item true", "enter item 2", "exit item false", "exit main true",
		}
		for _, b := range streamBackends {
			for _, e := range streamEntries {
				var got []string
				e.run(p.OnBackend(b), c.input, append(recovering[:len(recovering):len(recovering)], engine.WithTrace(func(ev engine.TraceEvent) {
					s := "exit " + ev.Rule
					if ev.Kind == engine.TraceEnter {
						s = fmt.Sprintf("enter %s %d", ev.Rule, ev.Depth)
						if ev.Depth == 1 {
							s += fmt.Sprintf(" %d", ev.Pos)
						}
					} else {
						s += fmt.Sprintf(" %v", ev.Matched)
						if ev.Depth == 1 && ev.Memo {
							s += " from the memo"
						}
					}
					got = append(got, s)
				}))...)
				if !slices.Equal(got, want) {
					t.Errorf("%v, %s, %q: events %q, want %q", b, e.name, c.input, got, want)
				}
			}
		}
	}
}

// TestStreamRecoveryIterator checks an iterator over a stream whose recovery pass resumes: it returns
// the elements and the error of ParseStream, and closing it after any element, one of the strict pass
// or one of the recovery pass, ends the parse without another element.
func TestStreamRecoveryIterator(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	const in = "axaxcz;b"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		all := streamed(q, in, recovering...)
		for n := 0; n <= len(all.elems); n++ {
			it, err := q.Iterate(&smallReads{s: in}, recovering...)
			if err != nil {
				t.Fatal(err)
			}
			for i := range n {
				v, ok, err := it.Next()
				if !ok || err != nil || nodeJSON(v) != all.elems[i] {
					t.Fatalf("%v: element %d: %v, %v, want %s", b, i, ok, err, all.elems[i])
				}
			}
			if n == len(all.elems) {
				if _, ok, err := it.Next(); ok || err == nil || err.Error() != all.err {
					t.Errorf("%v: the end of the stream: %v, %v, want %q", b, ok, err, all.err)
				}
			}
			it.Close()
			if _, ok, _ := it.Next(); ok {
				t.Errorf("%v: closed after %d elements, the iterator returns another", b, n)
			}
		}
	}
}

// TestStreamRecoveryCanceled checks that a context canceled while the stream delivers an element, of
// the strict pass or of the recovery pass, ends the parse with the context's error and not with a
// syntax error.
func TestStreamRecoveryCanceled(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	const in = "axaxcz;b"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		all := streamed(q, in, recovering...).elems
		for n := 1; n < len(all); n++ {
			ctx, cancel := context.WithCancel(context.Background())
			var got []string
			err := q.ParseStream(&smallReads{s: in}, func(v value.Node) error {
				if got = append(got, nodeJSON(v)); len(got) == n {
					cancel()
				}
				return nil
			}, append(recovering[:len(recovering):len(recovering)], engine.WithContext(ctx))...)
			cancel()
			if !errors.Is(err, context.Canceled) || !slices.Equal(got, all[:len(got)]) {
				t.Errorf("%v: canceled at element %d of %q: elements %q, error %v", b, n, all, got, err)
			}
		}
	}
}

// TestStreamRecoveryInsertionLimit checks that a stream whose recovery pass needs more insertions than
// the missing-token limit returns the strict error, as the batch parse does, after the elements that
// both passes delivered, and that it recovers at the limit that it needs.
func TestStreamRecoveryInsertionLimit(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	const in = "axbb"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		strict := streamed(q, in, engine.WithoutRecovery())
		if len(strict.elems) != 1 || strict.err == "" {
			t.Fatalf("%v: the strict stream is %v, want one element before its error", b, strict)
		}
		s, bt := streamed(q, in, engine.WithMissingTokens(1)), batched(q, in, engine.WithMissingTokens(1))
		if s.err != strict.err || bt.err != strict.err || !bt.none || len(s.elems) < 1 || s.elems[0] != strict.elems[0] {
			t.Errorf("%v: limit 1: the stream is %v, the batch parse %v, want the strict error %q", b, s, bt, strict.err)
		}
		if s, bt := streamed(q, in, engine.WithMissingTokens(2)), batched(q, in, engine.WithMissingTokens(2)); len(s.elems) != 3 || !s.equal(bt) {
			t.Errorf("%v: limit 2: the stream is %v, the batch parse %v, want 3 elements", b, s, bt)
		}
	}
}
