package bench

import (
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// boundedEngines are the engine backends whose allocations TestEngineAllocations bounds, each with
// the largest ratio, in thousandths, of the objects that a parse on it allocates for more input to
// those that the generated Go parser allocates for the same input (engineAllocIncrement). The VMs
// share the values and the parser state of the generated parser's runtime and keep their registers
// in banks that a parse reuses, so they allocate about what it allocates for each piece of input:
// their ratio was 950 to 1252 on the workloads, and a VM that boxed a value per instruction
// allocated hundreds of times more.
var boundedEngines = []struct {
	name string
	b    engine.Backend
	max  int64
}{
	{"bytecode", engine.Bytecode, 1500},
	{"iterative", engine.BytecodeIterative, 1500},
}

// engineAllocIncrement returns the ratio, in thousandths, of the objects that a parse on an engine
// allocates from a small input to a large one, to those that the generated parser allocates for
// them: a fixed cost of either, such as building its machine, cancels out.
func engineAllocIncrement(engLarge, engSmall, genLarge, genSmall uint64) int64 {
	d := max(int64(genLarge)-int64(genSmall), 1)
	return (int64(engLarge) - int64(engSmall)) * 1000 / d
}

// TestEngineAllocations checks that a parse on each engine backend of boundedEngines allocates for
// more input at most its ceiling of the objects that the generated Go parser allocates, on every
// workload, so that an engine that allocates per instruction or per character fails the landing
// that makes it. The metric engine-alloc-increment of TestMetrics records the ratios on the full
// inputs.
func TestEngineAllocations(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for i := range workloads {
		w := &workloads[i]
		t.Run(w.name, func(t *testing.T) {
			p := load(t, w.grammar)
			large, small := w.input(4), w.input(8)
			gen := func(in string) uint64 {
				o, _ := allocs(t, w, "generated-go/parse", func() (bool, error) { return true, w.gen(in, true) })
				return o
			}
			gl, gs := gen(large), gen(small)
			for _, e := range boundedEngines {
				eng := func(in string) uint64 {
					o, _ := allocs(t, w, e.name, func() (bool, error) {
						return true, parseOK(p, w, in, engine.WithBackend(e.b), engine.WithUnit(sxirinput.Bytes))
					})
					return o
				}
				el, es := eng(large), eng(small)
				r := engineAllocIncrement(el, es, gl, gs)
				if r > e.max {
					t.Errorf("%s: %d objects at %d bytes and %d at %d, against %d and %d of the generated parser: %d thousandths, more than %d",
						e.name, el, len(large), es, len(small), gl, gs, r, e.max)
				}
				t.Logf("%s: %d thousandths", e.name, r)
			}
		})
	}
}
