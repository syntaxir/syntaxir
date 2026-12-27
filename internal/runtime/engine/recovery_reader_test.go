//go:build !sxir_budget_controls_reference

package engine

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// TestRecoveryPassesReaderMemory checks the memory of a reader parse with recovery enabled, whose
// strict pass keeps the input that its watermark drops for the recovery pass, counted against the
// memory limit:
//   - under the least limit at which the parse of a valid input with recovery off ends, the parse
//     with recovery enabled ends too, as keeping the input would pass the limit and the parse drops
//     it; the mutant that holds the whole input in the window stops at the limit;
//   - under the least limit at which the parse of an input that fails late with recovery off
//     returns its syntax error, the parse with recovery enabled drops the kept input, which lowers
//     its memory count, so its strict pass runs to that error, and the recovery pass, which would
//     read the dropped input again, stops for memory before it starts: the parse returns a memory
//     stop of a count past the limit after one pass, a stop of the recovery pass, whose compute
//     report counts the strict pass alone and whose Requested is the increase in the count since
//     the previous check, which found it within the limit; the mutant that keeps the input outside
//     the count runs the recovery pass, and the mutant that swaps the labels of the passes labels
//     the stop strict;
//   - without a limit, the recovery pass reads the kept input and the parse gives what the string
//     parse gives.
//
// The parses recognize, so that their memory is that of the input and not that of a tree that grows
// with it, and the input is long enough for the window to be well below its length. The invalid
// input misses a ";" late and recovers by its insertion.
func TestRecoveryPassesReaderMemory(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]", 1)
	valid := strings.Repeat("a1;\n", 40000)
	invalid := valid + "a1\nb2" + strings.Repeat("a1;\n", 4)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(b.String()+"/"+u.String(), func(t *testing.T) {
				o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true, Recognize: true}
				passes := 0
				parse := func(o ParseOptions, limit uint64, in string) (string, error) {
					o.Limits.Memory = limit
					passes = 0
					o.Tune.PassEnd = func(*state.Parser, error) { passes++ }
					n, err := prog.parseShape(readerShapes[2], in, o)
					return codegentest.ResultJSON(n, err), err
				}
				off := o
				off.NoRecovery = true
				// least returns the least limit at which the parse of in with recovery off does not
				// stop at the memory limit.
				least := func(in string) uint64 {
					lo, hi := uint64(1), uint64(1<<30)
					for lo < hi {
						var le *runtime.LimitError
						if mid := lo + (hi-lo)/2; func() bool { _, err := parse(off, mid, in); return !errors.As(err, &le) }() {
							hi = mid
						} else {
							lo = mid + 1
						}
					}
					return hi
				}
				memoryStop := func(err error) bool {
					var le *runtime.LimitError
					return errors.As(err, &le) && le.Kind == runtime.LimitMemory
				}

				limit := least(valid)
				if limit >= uint64(len(valid)) {
					t.Fatalf("the parse with recovery off needs %d bytes: it holds the whole input", limit)
				}
				if _, err := parse(o, limit, valid); err != nil {
					t.Errorf("valid input, recovery enabled, limit %d: %v", limit, err)
				}
				mut := o
				mut.Tune.PassMut = state.PassRereadCounted
				if _, err := parse(mut, limit, valid); !memoryStop(err) {
					t.Errorf("mutant holding the input: %v, want a memory stop", err)
				}

				limit = least(invalid)
				want, werr := parse(off, limit, invalid)
				if isSyntaxErrors(werr) || werr == nil {
					t.Fatalf("invalid input with recovery off: %s", want)
				}
				var le *runtime.LimitError
				var report runtime.ComputeReport
				reported := o
				reported.ComputeReport = &report
				if got, err := parse(reported, limit, invalid); !errors.As(err, &le) || le.Kind != runtime.LimitMemory || le.Limit != limit || le.Used <= limit || le.Pass != instrument.PassRecovery || passes != 1 {
					t.Errorf("invalid input, recovery enabled, limit %d: %s in %d passes, want a memory stop of the recovery pass after one", limit, got, passes)
				} else if !strings.Contains(err.Error(), "in the recovery pass") {
					t.Errorf("the memory stop of the recovery pass reads %q", err)
				} else if le.Requested == 0 || le.Requested > le.Used || le.Used-le.Requested > limit {
					// The previous check found the count within the limit, or it would have dropped
					// the kept input then.
					t.Errorf("the memory stop of the recovery pass: used %d, requested %d, limit %d", le.Used, le.Requested, limit)
				}
				if report.Units == 0 || report.StrictUnits != report.Units || report.RecoveryUnits != 0 {
					t.Errorf("the report of a parse stopped before its recovery pass: %+v", report)
				}
				swapped := o
				swapped.Tune.PassMut = state.PassSwapped
				if _, err := parse(swapped, limit, invalid); !errors.As(err, &le) || le.Pass != instrument.PassStrict {
					t.Errorf("mutant swapping the passes not caught: %v", err)
				}
				mut.Tune.PassMut = state.PassRereadUncounted
				if got, err := parse(mut, limit, invalid); memoryStop(err) && passes == 1 {
					t.Errorf("mutant keeping the input uncounted: %s in one pass", got)
				}

				if got, err := parse(o, 0, invalid); !isSyntaxErrors(err) || passes != 2 {
					t.Errorf("invalid input without a limit: %s in %d passes, want the recovered parse", got, passes)
				}
				checkReaderMatchesString(t, prog, invalid, o)
			})
		}
	}
}

// TestRecoveryPassesReaderAtRereads checks that a parse of an io.ReaderAt with recovery enabled
// reads its source again for the recovery pass instead of keeping the input: its peak memory does
// not hold the input, so the least memory limit at which it recovers an input that fails late is
// below the length of the input, and the mutant whose strict pass keeps the input stops at that
// limit for memory. It gives what the string parse gives, in value, errors and units. The parses
// recognize and the input is long, as in TestRecoveryPassesReaderMemory.
func TestRecoveryPassesReaderAtRereads(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]", 1)
	invalid := strings.Repeat("a1;\n", 40000) + "a1\nb2" + strings.Repeat("a1;\n", 4)
	at := readerShapes[len(readerShapes)-1]
	if at.chunks != nil {
		t.Fatal("the last reader shape is not the io.ReaderAt one")
	}
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(b.String()+"/"+u.String(), func(t *testing.T) {
				o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true, Recognize: true}
				passes := 0
				parse := func(o ParseOptions, limit uint64) error {
					o.Limits.Memory = limit
					passes = 0
					o.Tune.PassEnd = func(*state.Parser, error) { passes++ }
					_, err := prog.parseShape(at, invalid, o)
					return err
				}
				lo, hi := uint64(1), uint64(1<<30)
				for lo < hi {
					if mid := lo + (hi-lo)/2; isSyntaxErrors(parse(o, mid)) {
						hi = mid
					} else {
						lo = mid + 1
					}
				}
				if err := parse(o, hi); !isSyntaxErrors(err) || passes != 2 || hi >= uint64(len(invalid)) {
					t.Errorf("limit %d for %d bytes of input: %v in %d passes, want the recovered parse below the length", hi, len(invalid), err, passes)
				}
				mut := o
				mut.Tune.PassMut = state.PassReaderAtKept
				var le *runtime.LimitError
				if err := parse(mut, hi); !errors.As(err, &le) || le.Kind != runtime.LimitMemory {
					t.Errorf("mutant keeping the input, limit %d: %v, want a memory stop", hi, err)
				}
				checkReaderMatchesString(t, prog, invalid, o)
			})
		}
	}
}

// changingSource is an io.ReaderAt whose content changes when changed is set: it becomes short,
// or, when fail is not nil, fails every read with fail.
type changingSource struct {
	full, short string
	fail        error
	changed     bool
}

func (s *changingSource) ReadAt(b []byte, off int64) (int, error) {
	if !s.changed {
		return strings.NewReader(s.full).ReadAt(b, off)
	}
	if s.fail != nil {
		return 0, s.fail
	}
	return strings.NewReader(s.short).ReadAt(b, off)
}

// TestRecoveryPassesReaderAtChanges checks that a parse of an io.ReaderAt whose source changes
// after its strict pass returns the error of reading it again in the recovery pass: a source that
// became shorter than the size of the parse fails as a short source, wrapping io.ErrUnexpectedEOF,
// and a source that fails a read fails with the reader's own error.
func TestRecoveryPassesReaderAtChanges(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]", 1)
	invalid := strings.Repeat("a1;\n", 400) + "a1\nb2" + strings.Repeat("a1;\n", 4) + "!"
	errRead := errors.New("the source is gone")
	for _, c := range []struct {
		name string
		src  changingSource
		want error
	}{
		{"shorter", changingSource{full: invalid, short: invalid[:len(invalid)/2]}, io.ErrUnexpectedEOF},
		{"read error", changingSource{full: invalid, fail: errRead}, errRead},
	} {
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			t.Run(c.name+"/"+b.String(), func(t *testing.T) {
				src := c.src
				passes := 0
				o := ParseOptions{Backend: b, MissingTokens: 8, Expectations: true}
				o.Tune.PassEnd = func(*state.Parser, error) {
					passes++
					src.changed = true
				}
				n, err := prog.ParseReaderAtWith("main", &src, int64(len(invalid)), o)
				if !errors.Is(err, c.want) || passes != 2 || n.IsValid() {
					t.Errorf("%v in %d passes (node %v), want %v after the recovery pass", err, passes, n.IsValid(), c.want)
				}
			})
		}
	}
}

// lateErrorReader yields first and then rest with err, and arms ctx when it returns err, after
// checking that the strict pass has ended (strictEnded), so that the read is one of the recovery
// pass.
type lateErrorReader struct {
	first, rest string
	err         error
	reads       int
	strictEnded *bool
	ctx         *armedContext
	t           *testing.T
}

func (r *lateErrorReader) Read(b []byte) (int, error) {
	r.reads++
	switch r.reads {
	case 1:
		return copy(b, r.first), nil
	case 2:
		if !*r.strictEnded {
			r.t.Error("the strict pass read the input that fails")
		}
		r.ctx.armed = true
		return copy(b, r.rest), r.err
	}
	return 0, r.err
}

// armedContext ends at the second look at it after it is armed: the reader's own check after the
// read that armed it sees it live, and the next check sees it ended. Its Context must have a Done
// channel, or the parse never looks at it.
type armedContext struct {
	context.Context
	armed bool
	looks int
}

func (c *armedContext) Err() error {
	if c.armed {
		if c.looks++; c.looks >= 2 {
			return context.Canceled
		}
	}
	return nil
}

// TestRecoveryPassesReaderErrorBeforeCancellation checks that the recovery pass of a reader parse
// keeps the rule that a reader's own error wins over a context that ends after the read: the strict
// pass fails before the input ends, the recovery pass reads on, a read returns data with an error,
// and the context ends before the next unit is read. The parse returns the reader's error, as a
// single pass that reads that input does, and not the context's.
func TestRecoveryPassesReaderErrorBeforeCancellation(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = xs:stmt* $$\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]")
	errRead := errors.New("read failed")
	readerVariants(t, func(t *testing.T, o ParseOptions) {
		strictEnded := false
		// A context that can end is polled; one whose Done is nil never is.
		live, stop := context.WithCancel(context.Background())
		defer stop()
		ctx := &armedContext{Context: live}
		r := &lateErrorReader{first: "a1\n", rest: "b2;\n", err: errRead, strictEnded: &strictEnded, ctx: ctx, t: t}
		o.MissingTokens = 8
		o.Context = ctx
		o.Tune.PassEnd = func(*state.Parser, error) { strictEnded = true }
		if _, err := prog.ParseReaderWith("main", r, o); !errors.Is(err, errRead) || r.reads < 2 {
			t.Errorf("%v after %d reads, want the reader's error", err, r.reads)
		}
	})
}
