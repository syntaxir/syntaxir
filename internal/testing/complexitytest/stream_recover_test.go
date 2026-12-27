package complexitytest

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// streamSteps returns the smallest budget with which a stream parse of input finishes, found by
// bisection with a relative tolerance of 0.4%.
func streamSteps(t *testing.T, p *engine.Parser, input string, b engine.Backend) uint64 {
	t.Helper()
	finishes := func(budget uint64) bool {
		err := p.ParseStream(strings.NewReader(input), func(value.Node) error { return nil },
			engine.WithBackend(b), engine.WithLimits(runtime.Limits{Compute: budget}))
		var le *runtime.LimitError
		if errors.As(err, &le) && le.Kind == runtime.LimitCompute {
			return false
		}
		var one *value.SyntaxError
		var many value.SyntaxErrors
		if err != nil && !errors.As(err, &one) && !errors.As(err, &many) {
			t.Fatalf("%s: %v", BackendName(b), err)
		}
		return true
	}
	lo, hi := uint64(0), uint64(Cap)
	if !finishes(hi) {
		t.Fatalf("%s: stream parse exceeds the cap", BackendName(b))
	}
	for hi-lo > 1 && hi-lo > hi/256 {
		mid := lo + (hi-lo)/2
		if finishes(mid) {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

// TestStreamRecoverLinear checks that a stream parse of the grammars of the E8 controls, and of one
// with a skip of constant size, is linear on their valid inputs. #recover is inert in the strict
// pass that accepts them, so these cases measure the strict pass of a stream over grammars with
// #recover; TestStreamRecoverWalks measures the walks of a recovery pass of a stream.
func TestStreamRecoverLinear(t *testing.T) {
	t.Parallel()
	skipWithoutBudget(t)
	for _, c := range []struct {
		name, src string
		input     func(n int) string
		sizes     []int
	}{
		{"constant skip",
			"rule main = (x / \"a\")* #stream $$\nrule x = (y #recover(skip=\"a\")) \"c\"\nrule y = \"b\"\n",
			func(n int) string { return rep("a", n) }, double(1000)},
		{"E8 recovery skips",
			"rule main = (x / \"a\")* #stream $$\nrule x = (y #recover(skip=[a]+)) \"c\"\nrule y = \"b\"\n",
			func(n int) string { return rep("a", n) }, double(1000)},
		{"E8 recovery skips of two characters",
			"rule main = (x / \"a\")* #stream $$\nrule x = (y #recover(skip=(\"aa\" / \"a\")+)) \"c\"\nrule y = \"b\"\n",
			func(n int) string { return rep("a", n) }, double(1000)},
		{"E8 recovery skips in alternating regions",
			"rule main = (p / \"a\" / \"b\")* #stream $$\nrule p = x \"b\" x \"z\"\nrule x = \"c\" #recover(skip=[a]+)\n",
			func(n int) string { return rep("a", n) + "b" + rep("a", n) }, double(250)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p, err := Compile(c.src)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range Backends {
				var s Series
				s.Sizes = c.sizes
				for _, n := range c.sizes {
					s.Costs = append(s.Costs, Cost{Steps: streamSteps(t, p, c.input(n), b)})
				}
				if got := Classify(s); got != Linear {
					t.Errorf("%s: %v (slopes %.2f) classified %v, want %v", BackendName(b), s.Costs, s.Slopes(), got, Linear)
				}
				t.Logf("%s: steps %v slopes %.2f", BackendName(b), s.Costs, s.Slopes())
			}
		})
	}
}

// TestStreamRecoverWalks checks that the recovery pass of a stream shares the runs of the walks of
// its skips, as a batch parse does: linear with the records of the walks, and quadratic with walks
// that never record, on every backend. The recovery pass resumes at the last commit point, so the
// input fails inside one long element: line lacks its "\n", the strict pass fails in the first
// element, and the recovery pass walks the skips of x from every position of it. Each recovery
// finds the line and column of its error in the buffer of the stream, which costs the units that
// no earlier error scanned, and builds an error value of its range and message, whatever the size
// of the skip.
func TestStreamRecoverWalks(t *testing.T) {
	t.Parallel()
	skipWithoutBudget(t)
	const src = "rule main = line* #stream $$\nrule line = (x / \"a\")* \"\\n\"\nrule x = (y #recover(skip=[a]+)) \"c\"\nrule y = \"b\"\n"
	p, err := Compile(src)
	if err != nil {
		t.Fatal(err)
	}
	sizes := double(200)
	for _, c := range []struct {
		name string
		p    *engine.Parser
		want Order
	}{
		{"records", p, Linear},
		{"walks that never record", p.WithTuning(state.Tuning{SkipMut: state.SkipNeverRecord}), Poly(2)},
	} {
		for _, b := range Backends {
			s := Series{Sizes: sizes}
			for _, n := range sizes {
				s.Costs = append(s.Costs, Cost{Steps: streamSteps(t, c.p, rep("a", n), b)})
			}
			if got := Classify(s); got != c.want {
				t.Errorf("%s, %s: %v (slopes %.2f) classified %v, want %v", c.name, BackendName(b), s.Costs, s.Slopes(), got, c.want)
			}
			t.Logf("%s, %s: steps %v slopes %.2f", c.name, BackendName(b), s.Costs, s.Slopes())
		}
	}
}
