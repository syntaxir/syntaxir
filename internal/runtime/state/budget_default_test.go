//go:build !sxir_budget_controls_reference

package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/limits"
	"syntaxir.dev/sxir/pkg/runtime"
)

func TestResolveLimits(t *testing.T) {
	l, def := ResolveLimits(runtime.Limits{}, 10, false)
	if l.Compute != limits.DefaultBudgetFloor || l.Memory != limits.DefaultMemoryFloor || def != (Defaulted{true, true}) {
		t.Fatalf("short input: %+v defaults %+v", l, def)
	}
	if l, _ := ResolveLimits(runtime.Limits{}, 1<<20, false); l.Compute != 1<<30 || l.Memory != 1<<30 {
		t.Fatalf("large input: %+v", l)
	}
	if l, def := ResolveLimits(runtime.Limits{Memory: 5}, 1<<20, false); l.Memory != 5 || def != (Defaulted{Compute: true}) {
		t.Fatalf("explicit memory: %+v defaults %+v", l, def)
	}
	if l, def := ResolveLimits(runtime.Limits{Memory: runtime.Unlimited}, 1<<20, false); l.Memory != 0 || def.Memory {
		t.Fatalf("unlimited memory: %+v defaults %+v", l, def)
	}
	if l, _ := ResolveLimits(runtime.Limits{Compute: 7}, 1<<20, false); l.Compute != 7 {
		t.Fatalf("explicit: %+v", l)
	}
	if l, _ := ResolveLimits(runtime.Limits{Compute: runtime.Unlimited}, 1<<20, false); l.Compute != 0 {
		t.Fatalf("unlimited: %+v", l)
	}
	l, def = ResolveLimits(runtime.Limits{}, 0, true)
	if l.Compute != limits.DefaultBudgetFloor || l.Memory != limits.DefaultMemoryFloor || def != (Defaulted{true, true}) {
		t.Fatalf("stream: %+v defaults %+v", l, def)
	}
}

// A stream's default limits follow the furthest position demanded, and never shrink.
func TestDemand(t *testing.T) {
	l, def := ResolveLimits(runtime.Limits{}, 0, true)
	c := NewBudgetControl(nil, l)
	c.Defaults, c.Adaptive = def, true
	c.Demand(100)
	if c.Limits.Compute != limits.DefaultBudgetFloor {
		t.Fatalf("below the floor: %d", c.Limits.Compute)
	}
	c.Demand(3 << 20)
	if c.Limits.Compute != 3<<30 || c.Limits.Memory != 3<<30 {
		t.Fatalf("grown: %+v", c.Limits)
	}
	c.Demand(5)
	if c.Limits.Compute != 3<<30 {
		t.Fatalf("shrunk: %d", c.Limits.Compute)
	}
	c.Demand(3<<20 + 1)
	if c.Limits.Compute != (3<<20+1)*1024 {
		t.Fatalf("grown again: %d", c.Limits.Compute)
	}
	var none *BudgetControl
	none.Demand(5)
	fixed := NewBudgetControl(nil, runtime.Limits{Compute: 9})
	fixed.Demand(1 << 30)
	if fixed.Limits.Compute != 9 {
		t.Fatalf("explicit budget grew: %d", fixed.Limits.Compute)
	}
	// An explicit memory limit stays while the default budget grows.
	l, def = ResolveLimits(runtime.Limits{Memory: 7}, 0, true)
	mixed := NewBudgetControl(nil, l)
	mixed.Defaults, mixed.Adaptive = def, true
	mixed.Demand(1 << 21)
	if mixed.Limits.Memory != 7 || mixed.Limits.Compute != 1<<31 {
		t.Fatalf("explicit memory with the default budget: %+v", mixed.Limits)
	}
}
