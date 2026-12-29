package libgo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

var errHeld = errors.New("the reader fails")

// heldReader yields its input and an error or a panic: the error with the input, in one read, so that
// the buffer of a stream holds it until the parse demands the unit after the input.
type heldReader struct {
	n      int
	panics bool
	reads  int
}

func (r *heldReader) Read(b []byte) (int, error) {
	r.reads++
	if r.reads > 1 {
		if r.panics {
			panic(errHeld)
		}
		return 0, errors.New("a read after the error")
	}
	for i := range r.n {
		b[i] = 'a'
	}
	if r.panics {
		return r.n, nil
	}
	return r.n, errHeld
}

// TestChecksAtTheEndOfAReader checks the demand of a stream at which its input ends, by an error that
// the buffer holds since the last read, by a panic of the reader or by the Input limit. A parse whose
// context is canceled, or whose count passes the memory limit or the compute limit, after that read ends with
// that, though nothing observed it since. A count under the default limit is compared with the default
// of the input demanded before, not with that of the failing demand.
func TestChecksAtTheEndOfAReader(t *testing.T) {
	const n = 1100 // the default limit of n units is above its floor
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		for _, end := range []string{"error", "panic", "Input"} {
			for _, tc := range []struct {
				name    string
				limits  sxirruntime.Limits
				context bool
				late    func(p *Parser, cancel func())
				want    string
			}{
				{"nothing", sxirruntime.Limits{Compute: 10, Memory: 1 << 20}, true, func(p *Parser, _ func()) { p.Units = 10 }, end},
				{"context", sxirruntime.Limits{Compute: 10, Memory: 1 << 20}, true, func(p *Parser, cancel func()) { cancel(); p.memUsed, p.Units = 2<<20, 11 }, "canceled"},
				{"memory", sxirruntime.Limits{Compute: 10, Memory: 1 << 20}, false, func(p *Parser, _ func()) { p.memUsed, p.Units = 2<<20, 11 }, "memory"},
				{"compute", sxirruntime.Limits{Compute: 10}, false, func(p *Parser, _ func()) { p.Units = 11 }, "compute 10"},
				{"default, at the limit", sxirruntime.Limits{}, false, func(p *Parser, _ func()) { p.Units = 1024 * n }, end},
				{"default, above the limit", sxirruntime.Limits{}, false, func(p *Parser, _ func()) { p.Units = 1024*n + 1 }, fmt.Sprintf("compute %d", 1024*n)},
				{"default, at the next limit", sxirruntime.Limits{}, false, func(p *Parser, _ func()) { p.Units = 1024 * (n + 1) }, fmt.Sprintf("compute %d", 1024*n)},
			} {
				t.Run(fmt.Sprintf("unit %v/%s/%s", unit, end, tc.name), func(t *testing.T) {
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					o := parseOptions{controls: true, unit: unit, limits: tc.limits}
					if tc.context {
						o.context = ctx
					}
					r := &heldReader{n: n, panics: end == "panic"}
					if end == "Input" {
						o.limits.Input = n
						r.n++
					}
					o = prepareOptions(o, 0, true)
					p := &Parser{unit: unit}
					p.setControl(o.control)
					p.startUnits(o)
					p.Stream = &streamInput{reader: bufio.NewReader(&unitsReader{reader: r, p: p}), maxInput: o.maxInput}
					o.control.attachMemory(p)
					if !p.streamFill(n) || r.reads != 1 {
						t.Fatalf("the stream has not loaded its input in one read (%d reads)", r.reads)
					}
					tc.late(p, cancel)
					got := "nothing"
					func() {
						defer func() {
							x := recover()
							f, ok := x.(fatal)
							var le *sxirruntime.LimitError
							switch {
							case x == errHeld:
								got = "panic"
							case !ok:
								got = fmt.Sprint(x)
							case f.err == errHeld:
								got = "error"
							case errors.Is(f.err, context.Canceled):
								got = "canceled"
							case errors.As(f.err, &le) && le.Kind == sxirruntime.LimitInput:
								got = "Input"
							case le != nil && le.Kind == sxirruntime.LimitMemory:
								got = "memory"
							case le != nil && le.Kind == sxirruntime.LimitCompute:
								got = fmt.Sprintf("compute %d", le.Limit)
							default:
								got = f.err.Error()
							}
						}()
						p.streamFill(n + 1)
					}()
					if got != tc.want {
						t.Errorf("the demand ends with %q, want %q", got, tc.want)
					}
				})
			}
		}
	}
}
