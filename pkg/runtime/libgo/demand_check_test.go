package libgo

import (
	"context"
	"errors"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestDemandCheckOrder checks the order of the check before a demand that may end the parse
// (demandCheck), whatever the interval since the last observation: the context, the memory limit and
// the compute limit. A parse that none of them stops goes on.
func TestDemandCheckOrder(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		canceled, memory, passed bool
	}{
		{"nothing", false, false, false},
		{"compute", false, false, true},
		{"memory before compute", false, true, true},
		{"context before memory and compute", true, true, true},
		{"context before compute", true, false, true},
		{"memory", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o := prepareOptions(parseOptions{controls: true, context: ctx, limits: sxirruntime.Limits{Compute: 10, Memory: 1 << 20}}, 0, false)
			p := &Parser{}
			p.setControl(o.control)
			p.startUnits(o)
			o.control.attachMemory(p)
			p.Units = 10
			if tc.passed {
				p.Units++
			}
			if tc.memory {
				p.memUsed = 2 << 20
			}
			if tc.canceled {
				cancel()
			}
			var err error
			func() {
				defer func() {
					if x := recover(); x != nil {
						err = x.(fatal).err
					}
				}()
				p.demandCheck()
			}()
			var le *sxirruntime.LimitError
			switch errors.As(err, &le); {
			case tc.canceled:
				if !errors.Is(err, context.Canceled) {
					t.Errorf("got %v, want the context's error", err)
				}
			case tc.memory:
				if le == nil || le.Kind != sxirruntime.LimitMemory {
					t.Errorf("got %v, want the memory limit", err)
				}
			case tc.passed:
				if le == nil || le.Kind != sxirruntime.LimitCompute || le.Limit != 10 || le.Used != 11 {
					t.Errorf("got %v, want the compute limit", err)
				}
			case err != nil:
				t.Errorf("got %v, want no error", err)
			}
		})
	}
}
