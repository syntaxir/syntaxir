package complexitytest

import (
	"testing"

	"syntaxir.dev/sxir/internal/bench/allocs"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/linearity"
	"syntaxir.dev/sxir/pkg/runtime"
)

// skipRunControls returns the E8 controls whose walks a parse without skip-run records repeats.
func skipRunControls(t *testing.T) []Control {
	t.Helper()
	var cs []Control
	for _, c := range Controls() {
		if c.Family == "E8" {
			cs = append(cs, c)
		}
	}
	if len(cs) != 4 {
		t.Fatalf("%d E8 controls, want 4", len(cs))
	}
	return cs
}

// TestSkipRunsNeverRecordControl checks that the E8 controls measure linear only through the
// recording of walks: with walks that never record, every one is quadratic on every backend.
func TestSkipRunsNeverRecordControl(t *testing.T) {
	controls := skipRunControls(t)
	progs := make([]*engine.Parser, len(controls))
	for i, c := range controls {
		p, err := Compile(c.Source)
		if err != nil {
			t.Fatal(err)
		}
		progs[i] = p.WithTuning(state.Tuning{SkipMut: state.SkipNeverRecord})
	}
	skipWithoutBudget(t)
	for i, c := range controls {
		p := progs[i]
		for _, b := range Backends {
			s, err := Measure(p, c.Input, c.ShortSizes, b, Cap)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.Name, BackendName(b), err)
			}
			if got := Classify(s); got != Poly(2) {
				t.Errorf("%s, %s: %v (slopes %.2f) classified %v, want %v", c.Name, BackendName(b), s.Costs, s.Slopes(), got, Poly(2))
			}
		}
	}
}

// strideControls returns the controls whose walks of a scan site start at each position of one run:
// the class forms of E1 and E9, and E-desc.
func strideControls(t *testing.T) []Control {
	t.Helper()
	var cs []Control
	for _, c := range Controls() {
		switch c.Name {
		case "E1 repetition of a class after backtracking", "E9 lookahead over scans of a class",
			"E-desc scans of a class from descending starts", "E-desc scans of a class from descending starts, with values":
			cs = append(cs, c)
		}
	}
	if len(cs) != 4 {
		t.Fatalf("%d controls of stride records, want 4", len(cs))
	}
	return cs
}

// TestScanSitesStartRecordsControl checks that the controls of stride records measure linear only
// through the records of the crossings: with walks that keep one record, at their start, which no
// walk from another position of the run takes, every one is quadratic on every backend.
func TestScanSitesStartRecordsControl(t *testing.T) {
	controls := strideControls(t)
	progs := make([]*engine.Parser, len(controls))
	for i, c := range controls {
		p, err := Compile(c.Source)
		if err != nil {
			t.Fatal(err)
		}
		progs[i] = p.WithTuning(state.Tuning{SkipMut: state.ScanStartRecords})
	}
	skipWithoutBudget(t)
	for i, c := range controls {
		p := progs[i]
		for _, b := range Backends {
			s, err := Measure(p, c.Input, c.ShortSizes, b, Cap)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.Name, BackendName(b), err)
			}
			if got := Classify(s); got != Poly(2) {
				t.Errorf("%s, %s: %v (slopes %.2f) classified %v, want %v", c.Name, BackendName(b), s.Costs, s.Slopes(), got, Poly(2))
			}
		}
	}
}

// TestSkipRunsLinearMemory checks that the memory of a parse of the E8 controls grows linearly:
// in the nested family every walk starts before the slots of the site, which grow at the front. So
// does that of the controls of stride records, whose walks from the positions of one run share its
// elements: in E-desc every walk starts before the elements that the run holds. The
// memory is the objects and bytes that a parse allocates with the collector off, for inputs
// linearity.Factor times apart, so the verdict does not depend on the load of the machine. It does
// not run in parallel: the counters are those of the process.
func TestSkipRunsLinearMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("measures large inputs")
	}
	const small = 2000
	for _, c := range append(skipRunControls(t), strideControls(t)...) {
		p, err := Compile(c.Source)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range Backends {
			measure := func(n int) (objects, bytes uint64) {
				in := c.Input(n)
				return allocs.Count(func() {
					if _, err := p.Parse(in, engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: runtime.Unlimited})); err != nil {
						t.Fatalf("%s, %s: %v", c.Name, BackendName(b), err)
					}
				})
			}
			so, sb := measure(small)
			lo, lb := measure(small * linearity.Factor)
			for _, m := range []struct {
				name         string
				small, large uint64
			}{{"objects", so, lo}, {"bytes", sb, lb}} {
				ratio, ok := linearity.Linear(m.small, m.large)
				t.Logf("%s, %s: %s %d at %d, %d at %d, ratio %.1f", c.Name, BackendName(b), m.name, m.small, small, m.large, small*linearity.Factor, ratio)
				if !ok {
					t.Errorf("%s, %s: allocated %s %d at %d and %d at %d, a ratio of %.1f (at most %d allowed for %d times the size)",
						c.Name, BackendName(b), m.name, m.small, small, m.large, small*linearity.Factor, ratio, linearity.Limit, linearity.Factor)
				}
			}
		}
	}
}

// alternatingWalks are grammars whose repetition w is walked, at each position, from two or three
// positions whose walks do not overlap the walk before them (the binding of m decides where each
// walk ends). A site that compared a walk only with the one before it would stay cold; the site
// must turn hot. The binding of m is a new environment at each position, but one with the values of
// the environment before, and records are keyed by the values of the variables, so a walk finds the
// walk of the position before and the cost is linear. Keyed by the environment as an object, the
// records would leave it quadratic (state.SkipKeyEnvObject).
var alternatingWalks = []struct {
	Name, Source string
	Input        func(n int) string
}{
	{
		"two walks",
		"var m int\nrule main = (a / \"x\")* [xyz]* $$\nrule a = { m := 0 } w \"!\" / r { m := 1 } w \"!\"\nrule r = \"x\" r / \"\"\nrule w = (\"x\" / \"y\" { m == 1 })*\n",
		func(n int) string { return rep("x", n) + rep("y", n) },
	},
	{
		"three walks",
		"var m int\nrule main = (a / \"x\")* [xyz]* $$\nrule a = { m := 0 } w \"!\" / r { m := 1 } w \"!\" / r s { m := 2 } w \"!\"\nrule r = \"x\" r / \"\"\nrule s = \"y\" s / \"\"\nrule w = (\"x\" / \"y\" { m >= 1 } / \"z\" { m == 2 })*\n",
		func(n int) string { return rep("x", n) + rep("y", n) + rep("z", n) },
	},
}

// TestAlternatingWalksTurnHot checks that the site of alternating walks turns hot on every backend
// and that the cost is linear, and quadratic when records are keyed by the environment as an object
// (a negative control of (R2) of the linear-cost proof for sites that are not free of the
// environment).
func TestAlternatingWalksTurnHot(t *testing.T) {
	t.Parallel()
	skipWithoutBudget(t)
	for _, c := range alternatingWalks {
		p, err := Compile(c.Source)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range Backends {
			stats := new(state.HotStats)
			s, err := Measure(p.WithTuning(state.Tuning{Stats: stats}), c.Input, double(100), b, Cap)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.Name, BackendName(b), err)
			}
			if stats.RunHotTurns.Load() == 0 {
				t.Errorf("%s, %s: no run site turned hot", c.Name, BackendName(b))
			}
			if got := Classify(s); got != Linear {
				t.Errorf("%s, %s: %v (slopes %.2f) classified %v, want %v", c.Name, BackendName(b), s.Costs, s.Slopes(), got, Linear)
			}
			s, err = Measure(p.WithTuning(state.Tuning{SkipMut: state.SkipKeyEnvObject}), c.Input, double(100), b, Cap)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.Name, BackendName(b), err)
			}
			if got := Classify(s); got != Poly(2) {
				t.Errorf("%s, %s, keys by object: %v (slopes %.2f) classified %v, want %v", c.Name, BackendName(b), s.Costs, s.Slopes(), got, Poly(2))
			}
		}
	}
}
