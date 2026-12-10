package vm

import (
	"context"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// catchFatal runs f and returns the error of the Fatal panic it raises, or nil.
func catchFatal(t *testing.T, f func()) error {
	t.Helper()
	var got error
	func() {
		defer func() {
			if v := recover(); v != nil {
				fatal, ok := v.(state.Fatal)
				if !ok {
					t.Fatalf("panic = %T(%v), want fatal", v, v)
				}
				got = fatal.Err
			}
		}()
		f()
	}()
	return got
}

func catchStreamPanic(f func()) (val any) { defer func() { val = recover() }(); f(); return }

func stateBudgetParser(lim runtime.Limits) *state.Parser {
	prog := &state.SharedProgram{}
	state.InitSharedProgram(prog, &program.Program{})
	return &state.Parser{Prog: prog, Input: state.Input{Control: state.NewBudgetControl(nil, lim)}}
}

func undoFixture(p *state.Parser) (*state.Frame, []*valueimpl.Node) {
	old0 := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "old-zero", 0).WithFields(valueimpl.Fields{{Name: "keep", Value: "zero"}}))
	first0 := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "first-zero", 0))
	latest0 := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "latest-zero", 0))
	old1 := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "old-one", 0))
	last1 := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "last-one", 0))
	f := &state.Frame{Vals: []*valueimpl.Node{latest0, old1}}
	p.Trail = []state.Undo{{F: f, Slot: 0, Old: old0}, {F: f, Slot: 0, Old: first0}, {F: f, Slot: 1, Old: old1}, {F: f, Slot: 1, Old: last1}}
	return f, []*valueimpl.Node{old0, first0, old1, last1, latest0}
}

func diagnosticParser(lim runtime.Limits) *state.Parser {
	return &state.Parser{Input: state.Input{Control: state.NewBudgetControl(nil, lim)}}
}

type pollingContext struct {
	context.Context
	done   chan struct{}
	checks int
	at     int
}

func newPollingContext(at int) *pollingContext {
	return &pollingContext{Context: context.Background(), done: make(chan struct{}), at: at}
}

func (c *pollingContext) Done() <-chan struct{} { return c.done }
func (c *pollingContext) Err() error {
	c.checks++
	if c.at > 0 && c.checks >= c.at {
		return context.Canceled
	}
	return nil
}
