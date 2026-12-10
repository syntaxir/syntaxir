//go:build !sxir_budget_controls_reference

package state_test

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/statetest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestBudgetValueTakeOffChargesNothing checks that taking gathered values off the stack charges nothing
// (spec/runtime/parsing.md#cost: values the parse builds are not an item of the cost), even past a limit
// smaller than the number of values, and that it keeps each value's identity and leaves the values unchanged.
func TestBudgetValueTakeOffChargesNothing(t *testing.T) {
	t.Parallel()
	retained := nodes.Ptr(valueimpl.NewString(nil, 7, 9, "retained", 0).WithFields(valueimpl.Fields{{Name: "value", Value: "unchanged"}}))
	p := &state.Parser{KidStack: make([]*valueimpl.Node, 257)}
	for i := range p.KidStack {
		p.KidStack[i] = retained
	}
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 128})
	var kids []*valueimpl.Node
	if err := statetest.CatchFatal(t, func() { kids = p.Kids(0) }); err != nil {
		t.Fatalf("take-off of 257 values under a limit of 128 = %v, want no error", err)
	}
	if p.Control.Used != 0 {
		t.Fatalf("take-off charged %d units, want 0", p.Control.Used)
	}
	if len(kids) != 257 || len(p.KidStack) != 0 {
		t.Fatalf("lengths = %d, %d", len(kids), len(p.KidStack))
	}
	for i, n := range kids {
		if n != retained {
			t.Fatalf("child %d lost its identity", i)
		}
	}
	if nodes.D(retained).Text() != "retained" || nodes.D(retained).Start != 7 || nodes.D(retained).End != 9 || nodes.D(retained).Fields()[0].Value != "unchanged" {
		t.Fatal("clearing tracking references modified the retained node")
	}
}

func TestBudgetValueFieldAndEnvironmentWalks(t *testing.T) {
	t.Parallel()
	fields := make(valueimpl.Fields, 300)
	st := &program.Type{}
	values := make([]any, len(fields))
	for i := range fields {
		name := fmt.Sprintf("v%d", i)
		fields[i] = valueimpl.NodeField{Name: name, Value: i}
		st.Fields = append(st.Fields, name)
		values[i] = i
	}
	for _, run := range []struct {
		name string
		fn   func(*state.Parser)
	}{
		{"get", func(p *state.Parser) { p.ValueField(fields, "absent") }},
		{"set", func(p *state.Parser) {
			n := nodes.Ptr(valueimpl.NewData(nil, 0, 0, 0).WithFields(slices.Clone(fields)))
			p.SetValueField(n, "absent", 42)
		}},
		{"type fields", func(p *state.Parser) { p.HasValueField(st, "absent") }},
		{"environment", func(p *state.Parser) {
			for range 300 {
				p.VarValue(299)
			}
		}},
	} {
		t.Run(run.name, func(t *testing.T) {
			p := &state.Parser{}
			p.SetVars(values)
			p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 128})
			// A field or environment walk is no event: it counts nothing however long it is.
			if err := statetest.CatchFatal(t, func() { run.fn(p) }); err != nil || p.Control.Used != 0 {
				t.Fatalf("walk = %v, counted %d units", err, p.Control.Used)
			}
			if len(fields) != 300 || fields[299].Value != 299 {
				t.Fatal("field walk modified existing values")
			}
		})
	}
}

func TestBudgetValueTrackingCleanupAfterInterruption(t *testing.T) {
	t.Parallel()
	retained := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "retained", 0))
	p := &state.Parser{Created: make([]*valueimpl.Node, 258)}
	for i := range p.Created {
		p.Created[i] = retained
	}
	p.Control = state.NewBudgetControl(nil, runtime.Limits{Compute: 128})
	// Dropping tracked values is no event: it counts nothing under a limit below its length.
	if err := statetest.CatchFatal(t, func() { p.DropCreated(1) }); err != nil || p.Control.Used != 0 || len(p.Created) != 1 {
		t.Fatalf("tracking cleanup = %v, counted %d units, kept %d values", err, p.Control.Used, len(p.Created))
	}
	p.Created = p.Created[:cap(p.Created)]
	for i := range p.Created {
		p.Created[i] = retained
	}
	// The interruption boundary must disable controls before mandatory cleanup.
	p.ReleaseScratch()
	p.DropCreated(1)
	if p.Control != nil || len(p.Created) != 1 || p.Created[0] != retained || nodes.D(retained).Text() != "retained" {
		t.Fatal("cleanup changed the tracking prefix or retained value")
	}
	for _, n := range p.Created[1:cap(p.Created)] {
		if n != nil {
			t.Fatal("mandatory cleanup left a tracking reference")
		}
	}
}
