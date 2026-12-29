//go:build !sxir_budget_controls_reference

package state

import (
	"context"
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestInputLimitObservesContext checks that the demand of a unit past the Input limit observes the
// context before it ends the parse, also when the input is loaded already, so that a cancellation
// that comes after the read wins over the Input limit.
func TestInputLimitObservesContext(t *testing.T) {
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		for _, canceled := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := &Parser{}
			p.SetReaderInput(strings.NewReader("ab"), unit, NewBudgetControl(ctx, runtime.Limits{}), 1)
			if !p.Fill(1) || p.Loaded() != 2 {
				t.Fatalf("the first demand loaded %d units, want 2", p.Loaded())
			}
			if canceled {
				cancel()
			}
			var err error
			func() {
				defer func() { err = recover().(Fatal).Err }()
				p.Fill(2)
			}()
			var le *runtime.LimitError
			if limit := errors.As(err, &le) && le.Kind == runtime.LimitInput; limit == canceled || errors.Is(err, context.Canceled) != canceled {
				t.Errorf("unit %v, canceled %v: %v", unit, canceled, err)
			}
		}
	}
}
