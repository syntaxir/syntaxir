//go:build !sxir_budget_controls_reference

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"weak"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func batchRetentionParser(t *testing.T, e TraceEvent) *state.Parser {
	t.Helper()
	if state.TraceParser(e) == nil {
		t.Fatal("trace callback did not retain parser")
	}
	return state.TraceParser(e)
}

func batchRetentionJSON(t *testing.T, n value.Node) []byte {
	t.Helper()
	b, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBudgetBatchTraceEventDetachesParserOnSuccessAndSyntaxFailure(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `type Entry = {
    Key   string
    Value node[string]
    Count int
}

rule main = "!" entry "?" $$

rule entry = key:[a-z]+ #atomic ":" value:[0-9]+ #atomic => Entry{Key: text($key), Value: $value, Count: len(text($value))}`)

	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			for _, recognize := range []bool{false, true} {
				for _, active := range []bool{false, true} {
					name := backend.String() + "/" + unit.String() + "/recognize=" + map[bool]string{false: "false", true: "true"}[recognize] + "/controls=" + map[bool]string{false: "inactive", true: "active"}[active]
					t.Run(name, func(t *testing.T) {
						if active && !state.BudgetControlsEnabled {
							t.Skip("active budget controls are unavailable in the reference build")
						}
						parseFn := func(input string, wantFailure bool) (value.Node, error, TraceEvent) {
							var retained TraceEvent
							opts := ParseOptions{Backend: backend, Unit: unit, Recognize: recognize, Trace: func(e TraceEvent) {
								if e.Kind == TraceEnter && e.Rule == "main" {
									retained = e
								}
								if e.Kind != TraceExit || e.Rule != "main" {
									return
								}
								if line, col := e.LineCol(0); line != 1 || col != 1 {
									t.Fatalf("LineCol(0) in callback = %d,%d", line, col)
								}
								if wantFailure {
									if e.Matched || e.Failure() == nil || e.Text() != "" {
										t.Fatalf("failure exit matched=%t failure=%v text=%q", e.Matched, e.Failure(), e.Text())
									}
								} else if !e.Matched || e.Text() != input {
									t.Fatalf("success exit matched=%t text=%q, want %q", e.Matched, e.Text(), input)
								}
							}}
							if active {
								opts.Limits = sxirruntime.Limits{Compute: 1 << 30}
							}
							n, err := prog.ParseWith("main", input, opts)
							return n, err, retained
						}

						good := "!alpha:123?"
						node, err, event := parseFn(good, false)
						if err != nil || recognize && node.IsValid() || !recognize && !node.IsValid() {
							t.Fatalf("successful parse node=%v err=%v", node, err)
						}
						var before []byte
						if node.IsValid() {
							if node.Type() != "tuple" || nodes.D(nodes.Stored(node)).Len() != 3 || valuetest.At(nodes.D(nodes.Stored(node)).Elem(1)).Type() != "Entry" {
								t.Fatalf("unexpected result: %s", batchRetentionJSON(t, node))
							}
							entry := node.Elem(1)
							key, val, count := entry.Field("Key"), entry.Field("Value"), entry.Field("Count")
							if node.Elem(0).Text() != "!" || node.Elem(2).Text() != "?" || !key.IsValid() || key.Value() != "alpha" || !val.IsValid() || val.Text() != "123" || !count.IsValid() || count.Value() != 3 {
								t.Fatalf("unexpected fields/terminals: %s", batchRetentionJSON(t, node))
							}
							before = batchRetentionJSON(t, node)
						}
						if event.Kind != TraceEnter || event.Rule != "main" || event.Depth != 1 || event.Pos != 0 {
							t.Fatalf("retained event metadata changed: %+v", event)
						}
						statetest.AssertTraceParserDetached(t, batchRetentionParser(t, event), false)

						// A later parse reuses scratch; the caller-owned prior Node stays intact.
						retry, retryErr, retryEvent := parseFn("!beta:45?", false)
						if retryErr != nil || recognize && retry.IsValid() || !recognize && (!retry.IsValid() || valuetest.Field(valuetest.At(nodes.D(nodes.Stored(retry)).Elem(1)), "Key") != "beta" || valuetest.Field(valuetest.At(nodes.D(nodes.Stored(retry)).Elem(1)), "Count") != 2) {
							t.Fatalf("retry node=%v err=%v", retry, retryErr)
						}
						statetest.AssertTraceParserDetached(t, batchRetentionParser(t, retryEvent), false)
						if node.IsValid() && !reflect.DeepEqual(batchRetentionJSON(t, node), before) {
							t.Fatal("retry changed the earlier successful Node")
						}

						failed, failedErr, failedEvent := parseFn("!alpha:?", true)
						var syntaxErr *value.SyntaxError
						if failed.IsValid() || !errors.As(failedErr, &syntaxErr) {
							t.Fatalf("syntax failure node=%v err=%v", failed, failedErr)
						}
						statetest.AssertTraceParserDetached(t, batchRetentionParser(t, failedEvent), false)
						if node.IsValid() && !reflect.DeepEqual(batchRetentionJSON(t, node), before) {
							t.Fatal("syntax failure changed the earlier successful Node")
						}
					})
				}
			}
		}
	}
}

func TestBudgetBatchTraceCallbackPanicDetachesParserAndPreservesRetry(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 512)
	prog := mustCompile(t, `rule main = "a"* $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			t.Run(backend.String()+"/"+unit.String(), func(t *testing.T) {
				token := &struct{ marker string }{"trace panic"}
				var observed *state.Parser
				var node value.Node
				var err error
				got := statetest.CatchPanic(func() {
					node, err = prog.ParseWith("main", text, ParseOptions{Backend: backend, Unit: unit, Trace: func(e TraceEvent) {
						if e.Kind == TraceEnter && e.Rule == "main" {
							observed = state.TraceParser(e)
							panic(token)
						}
					}})
				})
				if got != token || node.IsValid() || err != nil {
					t.Fatalf("panic=%#v node=%v err=%v, want callback panic identity", got, node, err)
				}
				statetest.AssertTraceParserDetached(t, observed, true)
				if n, err := prog.ParseWith("main", text, ParseOptions{Backend: backend, Unit: unit}); !n.IsValid() || err != nil {
					t.Fatalf("retry node=%v err=%v", n, err)
				}
			})
		}
	}
}

func TestBudgetBatchTraceInterruptionDetachesParser(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = "a"* $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			for _, recognize := range []bool{false, true} {
				for _, cause := range []string{"cancel", "steps", "context-panic", "publication-panic"} {
					t.Run(fmt.Sprintf("%s/%s/recognize=%t/%s", backend, unit, recognize, cause), func(t *testing.T) {
						held, err := prog.ParseWith("main", "aaa", ParseOptions{Backend: backend, Unit: unit})
						if !held.IsValid() || err != nil {
							t.Fatalf("prior Node=%v err=%v", held, err)
						}
						before := batchRetentionJSON(t, held)
						token := &statetest.ContextPanicToken{Phase: cause}
						var observed *state.Parser
						var panicCtx *statetest.ContextErrPanic
						var cancel context.CancelFunc
						opts := ParseOptions{Backend: backend, Unit: unit, Recognize: recognize}
						switch cause {
						case "cancel":
							opts.Context, cancel = context.WithCancel(context.Background())
							defer cancel()
						case "steps":
							opts.Limits = sxirruntime.Limits{Compute: 1 << 30}
						default:
							at := 1
							if cause == "publication-panic" {
								at = 2
							}
							panicCtx = statetest.NewContextErrPanic(token, at)
							opts.Context = panicCtx
						}
						opts.Trace = func(e TraceEvent) {
							if e.Rule != "main" {
								return
							}
							if e.Kind == TraceEnter {
								observed = state.TraceParser(e)
								switch cause {
								case "cancel":
									cancel()
								case "steps":
									// The call of main counts its unit after the event of its entry.
									state.TraceParser(e).Control.Limits.Compute = state.TraceParser(e).Control.Used + 1
								case "context-panic":
									panicCtx.Armed = true
								}
							} else if cause == "publication-panic" {
								panicCtx.Armed = true
							}
						}
						var node value.Node
						var returnedErr error
						got := statetest.CatchPanic(func() { node, returnedErr = prog.ParseWith("main", strings.Repeat("a", 512), opts) })
						if node.IsValid() {
							t.Fatal("interrupted parse published a Node")
						}
						switch cause {
						case "cancel":
							if got != nil || !errors.Is(returnedErr, context.Canceled) {
								t.Fatalf("panic=%v err=%v", got, returnedErr)
							}
						case "steps":
							var limit *sxirruntime.LimitError
							if got != nil || !errors.As(returnedErr, &limit) || limit.Kind != sxirruntime.LimitCompute {
								t.Fatalf("panic=%v err=%v", got, returnedErr)
							}
						default:
							if got != token || returnedErr != nil || panicCtx.Calls != panicCtx.PanicAt {
								t.Fatalf("panic=%v err=%v context calls=%d", got, returnedErr, panicCtx.Calls)
							}
						}
						// Publication checks follow a completed run; they do not mark that run aborted.
						statetest.AssertTraceParserDetached(t, observed, cause != "publication-panic")
						if !reflect.DeepEqual(batchRetentionJSON(t, held), before) {
							t.Fatal("interruption changed prior Node")
						}
						retry, retryErr := prog.ParseWith("main", "aaaa", ParseOptions{Backend: backend, Unit: unit, Recognize: recognize})
						if retryErr != nil || recognize && retry.IsValid() || !recognize && !retry.IsValid() {
							t.Fatalf("retry Node=%v err=%v", retry, retryErr)
						}
						if !reflect.DeepEqual(batchRetentionJSON(t, held), before) {
							t.Fatal("retry changed prior Node")
						}
					})
				}
			}
		}
	}
}

type batchRetentionContext struct {
	context.Context
	done    chan struct{}
	payload [128]byte
}

func (c *batchRetentionContext) Done() <-chan struct{} { return c.done }
func (c *batchRetentionContext) Err() error            { return nil }

//go:noinline
func batchRetentionCaptureEvent(prog *Program, text string, backend Backend, unit sxirinput.PositionUnit, active bool) (TraceEvent, weak.Pointer[batchRetentionContext], error) {
	ctx := &batchRetentionContext{Context: context.Background(), done: make(chan struct{})}
	for i := range ctx.payload {
		ctx.payload[i] = byte(i)
	}
	weakCtx := weak.Make(ctx)
	runtime.GC()
	if weakCtx.Value() != ctx {
		runtime.KeepAlive(ctx)
		return TraceEvent{}, weakCtx, errors.New("weak context positive control was not live with a strong local root")
	}
	runtime.KeepAlive(ctx)

	var retained TraceEvent
	opts := ParseOptions{Backend: backend, Unit: unit, Recognize: true, Trace: func(e TraceEvent) {
		if e.Kind == TraceEnter && e.Rule == "main" {
			retained = e
			if !batchRetentionContextLive(ctx) {
				panic("trace context state missing")
			}
		}
	}}
	if active {
		opts.Context = ctx
	}
	n, err := prog.ParseWith("main", text, opts)
	if n.IsValid() {
		return retained, weakCtx, errors.New("recognition returned a Node")
	}
	runtime.KeepAlive(ctx)
	return retained, weakCtx, err
}

//go:noinline
func batchRetentionContextLive(ctx *batchRetentionContext) bool {
	return ctx.done != nil && ctx.payload[1] == 1
}

func TestBudgetBatchTraceEventReleasesCapturedContextAfterReturn(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 32*1024)
	prog := mustCompile(t, `rule main = "a"* $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			for _, active := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/active=%t", backend, unit, active), func(t *testing.T) {
					event, ref, err := batchRetentionCaptureEvent(prog, text, backend, unit, active)
					if err != nil || state.TraceParser(event) == nil {
						t.Fatalf("event parser=%p err=%v", state.TraceParser(event), err)
					}
					released := false
					for range 5 {
						runtime.GC()
						if ref.Value() == nil {
							released = true
							break
						}
					}
					runtime.KeepAlive(event)
					runtime.KeepAlive(prog)
					if !released {
						t.Fatal("stored event still retains its trace-captured context after bounded GC")
					}
					statetest.AssertTraceParserDetached(t, state.TraceParser(event), false)
				})
			}
		}
	}
}
