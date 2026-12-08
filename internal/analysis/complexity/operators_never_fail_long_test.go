//go:build sxir_long

package complexity_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/analysis/complexity"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// neverFailUnits and neverFailTails are the probe families of the grammars: a unit repeated n
// times, then a tail.
var (
	neverFailUnits = []string{"a", "b", "-", "+", "(", ")", "ab", "a-", "(a", "-b"}
	neverFailTails = []string{"", "a", "b", ";", "!", "?", ")", "-", "+"}
)

// growth returns the growth of the cost of the input of 1024 repeats of unit and then tail over
// that of 256, on the backend b. A parse that ends in a syntax error costs what it examined, so
// it counts.
func growth(t *testing.T, p *engine.Parser, b engine.Backend, unit, tail string) (ratio float64, base uint64) {
	t.Helper()
	var cost [2]uint64
	for i, n := range []int{256, 1024} {
		c, err := complexitytest.StepsLenient(p, strings.Repeat(unit, n)+tail, b, complexitytest.Cap)
		if err != nil {
			t.Fatalf("%s: unit %q tail %q n %d: %v", complexitytest.BackendName(b), unit, tail, n, err)
		}
		cost[i] = c.Steps
	}
	return float64(cost[1]) / float64(cost[0]), cost[0]
}

// worstFamily returns the probe family of src with the largest growth on the closure backend.
func worstFamily(t *testing.T, p *engine.Parser) (ratio float64, unit, tail string) {
	t.Helper()
	for _, u := range neverFailUnits {
		for _, tl := range neverFailTails {
			if r, base := growth(t, p, engine.Closure, u, tl); base > 100 && r > ratio {
				ratio, unit, tail = r, u, tl
			}
		}
	}
	return
}

// TestOperatorsNeverFailScale checks that the grammars that the classifier answers Linear because
// an Operators Rule cannot fail grow linearly on every backend: over the 90 probe families, the cost
// of 1024 repeats of the unit is at most 4.6 times that of 256, where 4 is linear growth and the
// quadratic controls below reach 15 and more.
func TestOperatorsNeverFailScale(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, g := range neverFailGrammars {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			if c := classOf(t, g.src); c != complexity.ClassLinear {
				t.Fatalf("classified %v, want linear", c)
			}
			p, err := complexitytest.Compile(g.src)
			if err != nil {
				t.Fatal(err)
			}
			_, u, tl := worstFamily(t, p)
			for _, b := range complexitytest.Backends {
				if r, _ := growth(t, p, b, u, tl); r > 4.6 {
					t.Errorf("%s: cost grows %.2fx for 4x input, unit %q tail %q", complexitytest.BackendName(b), r, u, tl)
				}
			}
		})
	}
}

// TestOperatorsNeverFailSkipScale checks that skipFreeGrammars, which the classifier answers Linear
// only with the exemption of a scan in the skip, grow linearly on every backend: over the probe
// families of each, the cost of 1024 repeats is at most 4.6 times that of 256.
func TestOperatorsNeverFailSkipScale(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, g := range skipFreeGrammars {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			p, err := complexitytest.Compile(g.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, in := range g.inputs {
				for _, b := range complexitytest.Backends {
					var cost [2]uint64
					for i, n := range []int{256, 1024} {
						r, err := complexitytest.StepsLenient(p, strings.Repeat(in.unit, n)+in.middle+strings.Repeat(in.suffix, n), b, complexitytest.Cap)
						if err != nil {
							t.Fatal(err)
						}
						cost[i] = r.Steps
					}
					if r := float64(cost[1]) / float64(cost[0]); r > 4.6 {
						t.Errorf("%s: unit %q middle %q suffix %q: cost grows %.2fx for 4x input", complexitytest.BackendName(b), in.unit, in.middle, in.suffix, r)
					}
				}
			}
		})
	}
}

// TestOperatorsSiblingRestartsScale checks that siblingRestartGrammars grow linearly on every
// backend: the cost of "x" and 1024 repeats of the unit is at most 4.6 times that of 256.
func TestOperatorsSiblingRestartsScale(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, g := range siblingRestartGrammars {
		t.Run(g.name, func(t *testing.T) {
			t.Parallel()
			p, err := complexitytest.Compile(g.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				var cost [2]uint64
				for i, n := range []int{256, 1024} {
					in := "x" + strings.Repeat(g.unit, n)
					if g.prefix {
						in = strings.Repeat(g.unit, n) + "x"
					}
					r, err := complexitytest.StepsLenient(p, in, b, complexitytest.Cap)
					if err != nil {
						t.Fatal(err)
					}
					if r.ParseErr != nil {
						t.Fatalf("%s: n %d: %v", complexitytest.BackendName(b), n, r.ParseErr)
					}
					cost[i] = r.Steps
				}
				if r := float64(cost[1]) / float64(cost[0]); r > 4.6 {
					t.Errorf("%s: cost grows %.2fx for 4x input", complexitytest.BackendName(b), r)
				}
			}
		})
	}
}

// TestOperatorsNeverFailControlsGrow checks that the controls of TestOperatorsNeverFailMutants
// grow faster than linearly on every backend, so that their class is not a precision of the
// classifier: the cost of 256 repeats of the unit is at least 8 times that of 64.
func TestOperatorsNeverFailControlsGrow(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	for _, c := range neverFailControls {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, err := complexitytest.Compile(c.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range complexitytest.Backends {
				var cost [2]uint64
				for i, n := range []int{64, 256} {
					r, err := complexitytest.StepsLenient(p, strings.Repeat(c.unit, n)+c.middle+strings.Repeat(c.suffix, n), b, complexitytest.Cap)
					if err != nil {
						t.Fatal(err)
					}
					cost[i] = r.Steps
				}
				if float64(cost[1]) < 8*float64(cost[0]) {
					t.Errorf("%s: cost %d for 64 repeats and %d for 256, want at least 8 times", complexitytest.BackendName(b), cost[0], cost[1])
				}
			}
		})
	}
}
