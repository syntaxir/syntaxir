//go:build !sxir_budget_controls_reference

package state

import (
	"context"
	"errors"
	"testing"

	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

var errHeld = errors.New("the reader fails")

// heldReader yields "ab" and an error in one read.
type heldReader struct{}

func (heldReader) Read(b []byte) (int, error) { return copy(b, "ab"), errHeld }

// TestHeldErrorObservesContext checks that the demand that meets an error which the buffer holds since the
// last read observes the context first, so that a cancellation that comes after that read wins.
func TestHeldErrorObservesContext(t *testing.T) {
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		for _, canceled := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := &Parser{}
			p.SetReaderInput(heldReader{}, unit, NewBudgetControl(ctx, runtime.Limits{}), 0)
			if !p.Fill(2) {
				t.Fatal("the stream has not loaded its input")
			}
			want := errHeld
			if canceled {
				cancel()
				want = context.Canceled
			}
			var err error
			func() {
				defer func() {
					if f, ok := recover().(Fatal); ok {
						err = f.Err
					}
				}()
				p.Fill(3)
			}()
			if !errors.Is(err, want) {
				t.Errorf("unit %v, canceled %v: %v, want %v", unit, canceled, err, want)
			}
		}
	}
}
