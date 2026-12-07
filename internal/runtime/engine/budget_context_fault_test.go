//go:build !sxir_budget_controls_reference

package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

func TestBudgetContextAttributionPreservesVMFaults(t *testing.T) {
	t.Parallel()
	for _, backend := range []Backend{Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			prog := mustCompile(t, `rule main = "z" $$`)
			if _, err := prog.rule(backend, "main", state.Inlined, nil); err != nil {
				t.Fatal(err)
			}
			// Corrupt the prepared VM, bypassing the saved-module validator, to
			// exercise its execution recovery rather than a caller's panic.
			restore := corruptVMLiteral(t, prog)
			var observed *state.Parser
			n, err := prog.ParseWith("main", "z", ParseOptions{
				Backend: backend, Limits: runtime.Limits{Compute: 1 << 20},
				Trace: func(e TraceEvent) { observed = state.TraceParser(e) },
			})
			if n.IsValid() || err == nil || !strings.HasPrefix(err.Error(), "invalid bytecode: ") {
				t.Fatalf("VM fault node=%v error=%v", n, err)
			}
			if observed == nil || !observed.Aborted || observed.Scratch != nil || observed.Control != nil {
				t.Fatalf("VM fault cleanup parser=%v", observed)
			}
			restore()
			if n, err := prog.ParseWith("main", "z", ParseOptions{Backend: backend}); !n.IsValid() || err != nil {
				t.Fatalf("restored VM retry node=%v error=%v", n, err)
			}
		})
	}
}

type budgetContextAccessorContext struct {
	context.Context
	done chan struct{}
	fn   func() error
}

func (c *budgetContextAccessorContext) Done() <-chan struct{} { return c.done }
func (c *budgetContextAccessorContext) Err() error {
	if c.fn != nil {
		return c.fn()
	}
	return nil
}

func TestBudgetContextAccessorInterruptionRemainsFatal(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 1024)
	prog := mustCompile(t, `rule main = "`+text+`" $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(backend.String()+"/"+unit.String(), func(t *testing.T) {
				ctx := &budgetContextAccessorContext{Context: context.Background(), done: make(chan struct{})}
				var observed *state.Parser
				accessorEntered := false
				n, err := prog.ParseWith("main", text, ParseOptions{
					Backend: backend, Unit: unit, Context: ctx,
					Trace: func(e TraceEvent) {
						if e.Kind != TraceEnter || e.Rule != "main" {
							return
						}
						observed = state.TraceParser(e)
						state.TraceParser(e).Control.Limits.Compute = state.TraceParser(e).Control.Used + 1
						ctx.fn = func() error {
							// The accessor's own reservation may poll the context.
							ctx.fn = nil
							accessorEntered = true
							_, _ = e.LineCol(len(text))
							return nil
						}
						// Keep the accessor within the trace callback's lifetime.
						state.TraceParser(e).Control.Check()
					},
				})
				var limit *runtime.LimitError
				if n.IsValid() || !accessorEntered || !errors.As(err, &limit) || limit.Kind != runtime.LimitCompute {
					t.Fatalf("context accessor node=%v entered=%v error=%v", n, accessorEntered, err)
				}
				if observed == nil || observed.Scratch != nil || observed.Control != nil {
					t.Fatalf("context accessor cleanup parser=%v", observed)
				}
				if n, err := prog.ParseWith("main", text, ParseOptions{Backend: backend, Unit: unit}); !n.IsValid() || err != nil {
					t.Fatalf("context accessor retry node=%v error=%v", n, err)
				}
			})
		}
	}
}

func TestBudgetContextNestedAccessorPanicIdentity(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("a", 1024)
	prog := mustCompile(t, `rule main = "`+text+`" $$`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(backend.String()+"/"+unit.String(), func(t *testing.T) {
				token := &struct{ label string }{"nested context panic"}
				ctx := &budgetContextAccessorContext{Context: context.Background(), done: make(chan struct{})}
				var observed *state.Parser
				var got any
				accessorEntered, nestedPoll := false, false
				func() {
					defer func() { got = recover() }()
					_, _ = prog.ParseWith("main", text, ParseOptions{
						Backend: backend, Unit: unit, Context: ctx,
						Trace: func(e TraceEvent) {
							if e.Kind != TraceEnter || e.Rule != "main" {
								return
							}
							observed = state.TraceParser(e)
							ctx.fn = func() error {
								if accessorEntered {
									nestedPoll = true
									panic(token)
								}
								accessorEntered = true
								_, _ = e.LineCol(len(text))
								return nil
							}
							// The accessor remains inside the trace callback.
							state.TraceParser(e).Control.Check()
						},
					})
				}()
				if got != token || !accessorEntered || !nestedPoll {
					t.Fatalf("nested context panic=%v accessor=%v poll=%v", got, accessorEntered, nestedPoll)
				}
				if observed == nil || observed.Scratch != nil || observed.Control != nil {
					t.Fatalf("nested context panic cleanup parser=%v", observed)
				}
				if n, err := prog.ParseWith("main", text, ParseOptions{Backend: backend, Unit: unit}); !n.IsValid() || err != nil {
					t.Fatalf("nested context panic retry node=%v error=%v", n, err)
				}
			})
		}
	}
}
