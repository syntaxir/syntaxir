package state_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

type diagnosticBoundaryReader struct {
	sent bool
	late error
}

func (r *diagnosticBoundaryReader) Read(dst []byte) (int, error) {
	if r.sent {
		return 0, r.late
	}
	r.sent = true
	return copy(dst, "abX!ab"), nil
}

func TestStreamDiagnosticCallbackSkipsSpeculativeRecovery(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = (("ab" #recover(skip="X!") "z") / "X!a")`)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			t.Run(backend.String()+"/"+unit.String(), func(t *testing.T) {
				calls, elements := 0, 0
				err := p.ParseStreamWith("main", strings.NewReader("X!a"), func(value.Node) error {
					elements++
					return nil
				}, engine.ParseOptions{Backend: backend, Unit: unit, DiagnosticCallback: func(*value.SyntaxError) error {
					calls++
					return nil
				}})
				if err != nil || elements != 1 || calls != 0 {
					t.Fatalf("speculative recovery escaped: elements=%d diagnostics=%d err=%v", elements, calls, err)
				}
			})
		}
	}
}

func TestStreamDiagnosticCallbackReportsAllElementRecoveriesBeforeEmit(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = ("a" #recover(skip="x")) ("b" #recover(skip="y"))`)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			var events []string
			err := p.ParseStreamWith("main", strings.NewReader("xy"), func(value.Node) error {
				events = append(events, "element")
				return nil
			}, engine.ParseOptions{Backend: backend, DiagnosticCallback: func(*value.SyntaxError) error {
				events = append(events, "diagnostic")
				return nil
			}})
			var recovered value.SyntaxErrors
			if !errors.As(err, &recovered) || len(recovered) != 2 || strings.Join(events, ",") != "diagnostic,diagnostic,element" {
				t.Fatalf("multiple recoveries: events=%v err=%v", events, err)
			}
		})
	}
}

func TestStreamDiagnosticCallbackCopiesErrorSlices(t *testing.T) {
	t.Parallel()
	original := &value.SyntaxError{Pos: 3, Expected: []string{"before"}, Messages: []string{"message"}}
	p := &state.Parser{Recovered: []state.RecEntry{state.ErrEntry(original)}, Diagnostic: func(e *value.SyntaxError) error {
		e.Pos = 10
		e.Expected[0] = "after"
		e.Messages[0] = "after"
		return nil
	}}
	if err := p.ReportRecovered(); err != nil {
		t.Fatal(err)
	}
	if original.Pos != 3 || original.Expected[0] != "before" || original.Messages[0] != "message" {
		t.Fatalf("callback changed parser-owned error: %+v", original)
	}
}

func TestStreamDiagnosticCallbackAfterFinalElement(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = "a"* #stream ("b" #recover(skip="x")) $$`)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			var events []string
			err := p.ParseStreamWith("main", strings.NewReader("ax"), func(value.Node) error {
				events = append(events, "element")
				return nil
			}, engine.ParseOptions{Backend: backend, DiagnosticCallback: func(*value.SyntaxError) error {
				events = append(events, "diagnostic")
				return nil
			}})
			var recovered value.SyntaxErrors
			if !errors.As(err, &recovered) || len(recovered) != 1 || strings.Join(events, ",") != "element,diagnostic" {
				t.Fatalf("suffix recovery: events=%v err=%v", events, err)
			}
		})
	}
}

func TestStreamDiagnosticCallbackWithoutElementReceiverStopsBeforeLaterRead(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = "ab" #recover(skip=[^a]+)`)
	stop := errors.New("diagnostic stop")
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			r := &diagnosticBoundaryReader{late: errors.New("reader continued")}
			err := p.ParseStreamWith("main", r, nil, engine.ParseOptions{Backend: backend, DiagnosticCallback: func(*value.SyntaxError) error { return stop }})
			if err != stop {
				t.Fatalf("diagnostic was delayed until after another read: %v", err)
			}
		})
	}
}

func TestStreamDiagnosticCallbackPanicPropagates(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = "ab" #recover(skip=[^a]+)`)
	sentinel := errors.New("caller panic")
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			defer func() {
				if got := recover(); got != sentinel {
					t.Fatalf("callback panic changed: %v", got)
				}
			}()
			_ = p.ParseStreamWith("main", strings.NewReader("abX!ab"), func(value.Node) error { return nil }, engine.ParseOptions{
				Backend:            backend,
				DiagnosticCallback: func(*value.SyntaxError) error { panic(sentinel) },
			})
		})
	}
}

func TestStreamDiagnosticTailSkipsSpeculativeRecovery(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = (("ab" #recover(skip="X!") "z") / "X!a")`)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		calls := 0
		err := p.ParseStreamWith("main", strings.NewReader("X!a"), nil, engine.ParseOptions{
			Backend: backend, DiagnosticLimit: 1, DiagnosticCallback: func(*value.SyntaxError) error {
				calls++
				return nil
			},
		})
		if err != nil || calls != 0 {
			t.Fatalf("%v speculative recovery escaped: callbacks=%d err=%v", backend, calls, err)
		}
	}
}

func TestStreamDiagnosticTailLongInput(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = "ab" #recover(skip=[^a]+)`)
	const count = 1000
	input := strings.Repeat("abX!", count)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			o := engine.ParseOptions{Backend: backend, Unit: unit, DiagnosticLimit: 3}
			callbacks, elements := 0, 0
			maxWorking := 0
			var rootRecovered []*value.SyntaxError
			var firstItemRecovered []*value.SyntaxError
			o.DiagnosticCallback = func(*value.SyntaxError) error { callbacks++; return nil }
			o.Trace = func(e engine.TraceEvent) {
				if e.Kind == engine.TraceExit && e.Rule == "item" && len(state.TraceParser(e).Recovered) > maxWorking {
					maxWorking = len(state.TraceParser(e).Recovered)
				}
				if e.Kind == engine.TraceExit && e.Rule == "item" && firstItemRecovered == nil && len(e.Recovered()) > 0 {
					firstItemRecovered = e.Recovered()
				}
				if e.Kind == engine.TraceExit && e.Rule == "main" {
					rootRecovered = e.Recovered()
				}
			}
			err := p.ParseStreamWith("main", strings.NewReader(input), func(value.Node) error { elements++; return nil }, o)
			var truncated *value.TruncatedSyntaxErrors
			if !errors.As(err, &truncated) || truncated.Total != count || truncated.Dropped != count-3 ||
				len(truncated.Errors) != 3 || callbacks != count || elements != 2*count || maxWorking > 1 {
				t.Fatalf("%v/%v tail: callbacks=%d elements=%d working=%d err=%v", backend, unit, callbacks, elements, maxWorking, err)
			}
			for i, e := range truncated.Errors {
				want := (count-3+i)*4 + 2
				if i == 0 {
					want = 2 // the strict pass's error, which the tail never drops
				}
				if e.Pos != want {
					t.Fatalf("%v/%v tail[%d] position=%d", backend, unit, i, e.Pos)
				}
			}
			if !reflect.DeepEqual(rootRecovered, []*value.SyntaxError(truncated.Errors)) {
				t.Fatalf("%v/%v root trace tail=%v, terminal tail=%v", backend, unit, rootRecovered, truncated.Errors)
			}
			if len(firstItemRecovered) != 1 || firstItemRecovered[0].Pos != 2 {
				t.Fatalf("%v/%v retained item trace changed: %v", backend, unit, firstItemRecovered)
			}
		}
	}
}

func TestStreamDiagnosticTailSaturatesCounts(t *testing.T) {
	t.Parallel()
	tail := state.StreamDiagnosticTail{Limit: 1, Total: ^uint64(0) - 1, Dropped: ^uint64(0) - 1}
	tail.Add(&value.SyntaxError{Pos: 1})
	tail.Add(&value.SyntaxError{Pos: 2})
	tail.Add(&value.SyntaxError{Pos: 3})
	tail.Add(&value.SyntaxError{Pos: 4})
	result, ok := tail.Result(&state.Parser{}).(*value.TruncatedSyntaxErrors)
	if !ok || result.Total != ^uint64(0) || result.Dropped != ^uint64(0) ||
		!result.CountsSaturated || len(result.Errors) != 1 || result.Errors[0].Pos != 4 {
		t.Fatalf("saturated counts: %+v", result)
	}
}

func TestStreamDiagnosticTailPreviewSuffix(t *testing.T) {
	t.Parallel()
	tail := state.StreamDiagnosticTail{Limit: 2}
	for pos := range 3 {
		tail.Add(&value.SyntaxError{Pos: pos})
	}
	suffix := []*value.SyntaxError{{Pos: 3}, {Pos: 4}}
	preview := tail.Preview(&state.Parser{}, suffix)
	if len(preview) != 2 || preview[0].Pos != 3 || preview[1].Pos != 4 {
		t.Fatalf("suffix preview: %v", preview)
	}
	if got := tail.Result(&state.Parser{}).(*value.TruncatedSyntaxErrors); got.Errors[0].Pos != 1 || got.Errors[1].Pos != 2 {
		t.Fatalf("preview changed collector: %v", got.Errors)
	}
}

func TestStreamDiagnosticTailPrefixRecovery(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = ("h" #recover(skip="!")) item+ #stream $$
rule item = "a" #recover(skip="!")`)
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		calls, elements := 0, 0
		err := p.ParseStreamWith("main", strings.NewReader("!!"), func(value.Node) error {
			elements++
			return nil
		}, engine.ParseOptions{Backend: backend, DiagnosticLimit: 1, DiagnosticCallback: func(*value.SyntaxError) error {
			calls++
			return nil
		}})
		var truncated *value.TruncatedSyntaxErrors
		if !errors.As(err, &truncated) || truncated.Total != 2 || truncated.Dropped != 1 ||
			calls != 2 || elements != 1 {
			t.Fatalf("%v prefix recovery: calls=%d elements=%d err=%v", backend, calls, elements, err)
		}
	}
}

func TestStreamDiagnosticTailCommitScratchOwnership(t *testing.T) {
	t.Parallel()
	prog := enginetest.MustCompile(t, `rule main = "a"`)
	for _, traced := range []bool{false, true} {
		p := state.NewParser(prog.Shared(), "a", sxirinput.CodePoints, false)
		p.DiagnosticTail.Limit = 1
		if traced {
			p.Tr = &state.Tracer{}
		}
		current := &value.SyntaxError{Pos: 7}
		stale := &value.SyntaxError{Pos: 8}
		p.Recovered = make([]state.RecEntry, 8)
		p.Recovered[0] = state.ErrEntry(current)
		for i := 1; i < 8; i++ {
			p.Recovered[i] = state.ErrEntry(stale)
		}
		p.Recovered = p.Recovered[:1]
		p.DiagnosticTail.Add(current)
		backing := &p.Recovered[0]
		held := p.Recovered[:1:1]
		p.Commit(1)
		if p.DiagnosticTail.Errors[0] != current || p.Diagnosed() != 0 {
			t.Fatalf("traced=%v lost retained diagnostic", traced)
		}
		if traced {
			if p.Recovered != nil || held[0] != state.ErrEntry(current) {
				t.Fatalf("trace snapshot changed: recovered=%v held=%v", p.Recovered, held)
			}
			continue
		}
		if len(p.Recovered) != 0 || cap(p.Recovered) != 8 {
			t.Fatalf("scratch not reused: len=%d cap=%d", len(p.Recovered), cap(p.Recovered))
		}
		for i, e := range p.Recovered[:cap(p.Recovered)] {
			if !e.None() {
				t.Fatalf("scratch retained stale diagnostic at %d", i)
			}
		}
		p.Recovered = append(p.Recovered, state.ErrEntry(&value.SyntaxError{Pos: 9}))
		if &p.Recovered[0] != backing || p.DiagnosticTail.Errors[0] != current {
			t.Fatal("scratch reuse changed collector ownership")
		}
	}
}

// TestStreamDiagnosticsOfSharedLists delivers each recovered error once, in order, when the errors
// of a stream come as lists: an element that calls pair a second time at its position, after the
// first alternative failed, stores the result, whose two errors are then one list.
func TestStreamDiagnosticsOfSharedLists(t *testing.T) {
	t.Parallel()
	p := enginetest.MustCompile(t, `rule main = item+ #stream $$
rule item = pair ";" / pair "!"
rule pair = part "," part
rule part = "ab" #recover(skip=[^a;,!]+)`)
	const count = 50
	input := strings.Repeat("ab,X;Y,Z!", count)
	want, err := p.ParseWith("main", input, engine.ParseOptions{})
	var all value.SyntaxErrors
	if !want.IsValid() || !errors.As(err, &all) || len(all) != 3*count {
		t.Fatalf("parse: %v", err)
	}
	for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		for _, limit := range []int{0, 3} {
			var got []int
			o := engine.ParseOptions{Backend: backend, DiagnosticLimit: limit, DiagnosticCallback: func(e *value.SyntaxError) error {
				got = append(got, e.Pos)
				return nil
			}}
			err := p.ParseStreamWith("main", strings.NewReader(input), func(value.Node) error { return nil }, o)
			if len(got) != len(all) {
				t.Fatalf("%v/limit %d: %d diagnostics, want %d (err=%v)", backend, limit, len(got), len(all), err)
			}
			for i, e := range all {
				if got[i] != e.Pos {
					t.Fatalf("%v/limit %d: diagnostic %d at %d, want %d", backend, limit, i, got[i], e.Pos)
				}
			}
			var errs value.SyntaxErrors
			var truncated *value.TruncatedSyntaxErrors
			switch {
			case limit == 0 && (!errors.As(err, &errs) || len(errs) != len(all)):
				t.Fatalf("%v: terminal errors %v", backend, err)
			case limit > 0 && (!errors.As(err, &truncated) || truncated.Total != uint64(len(all))):
				t.Fatalf("%v/limit %d: terminal errors %v", backend, limit, err)
			}
		}
	}
}

// TestStreamDiagnosticCallbackSyntaxErrorAtEnd checks that a syntax error that the diagnostic callback
// returns for a recovery after the last element ends the stream as it is, as one that it returns
// before an element does: it is no failure of the recovery pass, which would leave the strict error.
func TestStreamDiagnosticCallbackSyntaxErrorAtEnd(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ grammar, input string }{
		{`rule main = "a"* #stream ("b" #recover(skip="x")) $$`, "ax"},
		{`rule main = ("a" #recover(skip="x"))* #stream $$`, "ax"},
	} {
		p := enginetest.MustCompile(t, tc.grammar)
		stop := &value.SyntaxError{Pos: 99, Messages: []string{"stop"}}
		for _, backend := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			calls := 0
			err := p.ParseStreamWith("main", strings.NewReader(tc.input), nil, engine.ParseOptions{Backend: backend, DiagnosticCallback: func(*value.SyntaxError) error {
				calls++
				return stop
			}})
			if err != error(stop) || calls != 1 {
				t.Errorf("%v %q: %d callbacks, error %v, want the callback's", backend, tc.grammar, calls, err)
			}
		}
	}
}

// TestStreamDiagnosticTailKeepsStrictError checks that the tail retains the strict pass's error first,
// with the latest of the other errors in the rest of its limit, in the result and in the preview of a
// trace, and counts it in Total.
func TestStreamDiagnosticTailKeepsStrictError(t *testing.T) {
	t.Parallel()
	for limit := 1; limit <= 4; limit++ {
		for others := 0; others <= 6; others++ {
			for suffix := 0; suffix <= others; suffix++ {
				tail := state.StreamDiagnosticTail{Limit: limit}
				tail.AddStrict(&value.SyntaxError{Pos: 0})
				var rest []*value.SyntaxError
				want := []int{0}
				for pos := 1; pos <= others; pos++ {
					if pos > others-(limit-1) {
						want = append(want, pos)
					}
					if e := (&value.SyntaxError{Pos: pos}); pos <= others-suffix {
						tail.Add(e)
					} else {
						rest = append(rest, e)
					}
				}
				positions := func(errs []*value.SyntaxError) (out []int) {
					for _, e := range errs {
						out = append(out, e.Pos)
					}
					return out
				}
				if got := positions(tail.Preview(&state.Parser{}, rest)); !reflect.DeepEqual(got, want) {
					t.Fatalf("limit %d, %d others, %d of them in the suffix: preview %v, want %v", limit, others, suffix, got, want)
				}
				for _, e := range rest {
					tail.Add(e)
				}
				var got value.SyntaxErrors
				err := tail.Result(&state.Parser{})
				if !errors.As(err, &got) || !reflect.DeepEqual(positions(got), want) {
					t.Fatalf("limit %d, %d others: %v, want %v", limit, others, err, want)
				}
				var truncated *value.TruncatedSyntaxErrors
				dropped := uint64(1 + others - len(want))
				if errors.As(err, &truncated) != (dropped > 0) || dropped > 0 && (truncated.Total != uint64(1+others) || truncated.Dropped != dropped) {
					t.Fatalf("limit %d, %d others: %+v, want %d dropped", limit, others, err, dropped)
				}
			}
		}
	}
}
