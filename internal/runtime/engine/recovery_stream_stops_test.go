//go:build !sxir_budget_controls_reference

package engine_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamRecoveryConsumerStops checks that a consumer that stops the stream at an element, one that
// the strict pass delivers or one that the recovery pass does, receives the elements up to it once
// each and gets its own error back, also when that is a syntax error: the recovery pass neither
// starts after the stop nor replaces the error with the strict pass's.
func TestStreamRecoveryConsumerStops(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	const input = "axaxcz;b"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		all := streamed(q, input, recovering...).elems
		if len(all) != 4 {
			t.Fatalf("%v: elements %q, want 4", b, all)
		}
		for n := 1; n <= len(all); n++ {
			for _, stop := range []error{errors.New("stop"), &value.SyntaxError{Pos: 99, Line: 1, Col: 100, Messages: []string{"stop"}}} {
				var got []string
				err := q.ParseStream(&smallReads{s: input}, func(v value.Node) error {
					got = append(got, nodeJSON(v))
					if len(got) == n {
						return stop
					}
					return nil
				}, recovering...)
				if err != stop || !slices.Equal(got, all[:n]) {
					t.Errorf("%v: stopped at element %d: elements %q, error %v, want %q, %v", b, n, got, err, all[:n], stop)
				}
			}
		}
	}
}

// failingReader yields s and then err: with its last bytes when joined, by a read of its own
// otherwise.
type failingReader struct {
	s      string
	err    error
	joined bool
}

func (r *failingReader) Read(b []byte) (int, error) {
	n := copy(b, r.s)
	r.s = r.s[n:]
	if r.s == "" && (r.joined || n == 0) {
		return n, r.err
	}
	return n, nil
}

// TestStreamRecoveryReaderFails checks that an error of the reader that the strict pass does not reach,
// since it fails before the end of the input read so far, ends the recovery pass that reads on with
// that error, after the elements of the strict pass, and not with the strict pass's error, with
// and without a control over the reads.
func TestStreamRecoveryReaderFails(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failed := errors.New("reader failed")
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		want := streamed(q, "ax", recovering...).elems
		for _, joined := range []bool{false, true} {
			for _, opts := range [][]engine.ParseOption{recovering, append(recovering[:len(recovering):len(recovering)], engine.WithContext(ctx))} {
				var got []string
				emit := func(v value.Node) error { got = append(got, nodeJSON(v)); return nil }
				var r io.Reader = &failingReader{s: "axcz", err: failed, joined: joined}
				if err := q.ParseStream(r, emit, opts...); err != failed || !slices.Equal(got, want) {
					t.Errorf("%v, joined %v: elements %q, error %v, want %q, %v", b, joined, got, err, want, failed)
				}
			}
		}
	}
}
