package bench

import (
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// allocKinds are the kinds of run whose allocations TestEngineAllocations bounds: a parse into Nodes
// and a recognition, each in byte and in code-point positions, compared with the same kind of run of
// the generated Go parser.
var allocKinds = []struct {
	name      string
	unit      sxirinput.PositionUnit
	recognize bool
}{
	{"parse/bytes", sxirinput.Bytes, false},
	{"parse/codepoints", sxirinput.CodePoints, false},
	{"recognize/bytes", sxirinput.Bytes, true},
	{"recognize/codepoints", sxirinput.CodePoints, true},
}

// boundedEngines are the engine backends whose allocations are bounded: TestEngineAllocations bounds
// their growth with the input (engineAllocExcess), and the metric engine-alloc-increment of TestMetrics
// records the largest ratio, in thousandths, of their growth to that of the generated Go parser
// (engineAllocIncrement), with the ceiling max. The engines share the values and the parser state of
// the generated parser's runtime, and the VMs keep their registers in banks that a run reuses, so each
// allocates about what it allocates for each piece of input.
var boundedEngines = []struct {
	name string
	b    engine.Backend
	max  int64
}{
	{"closure", engine.Closure, 1500},
	{"bytecode", engine.Bytecode, 1500},
	{"iterative", engine.BytecodeIterative, 1500},
}

// engineAllocSlack is the number of objects that a run on an engine may allocate for more input
// beyond its budget. The work stacks of an engine grow a few times as the input grows, up to 7
// objects on the workloads, and a recognition allocates a single object or none on some workloads.
const engineAllocSlack = 16

// engineAllocBytesPerObject is the input, in bytes, that an engine may add per object it allocates
// for it, beyond its fixed cost. The work stacks and values of an engine grow with the input at about
// one object per 13 bytes on the workloads (the largest measured growth: JSON parse, 2429 objects over
// 32623 bytes), so the budget leaves about a threefold margin over it. An engine that allocates per
// instruction, per character or per evaluation of an expression allocates an object every few bytes or
// more and exceeds it.
const engineAllocBytesPerObject = 4

// engineAllocExcess returns the objects that a run on an engine allocates beyond its budget: the
// objects it allocates for the large input over those for the small one, less engineAllocSlack,
// against the extra input in bytes divided by engineAllocBytesPerObject. A fixed cost of either input
// cancels out. It is positive when the engine allocates more than its budget allows.
func engineAllocExcess(objLarge, objSmall uint64, bytesLarge, bytesSmall int) int64 {
	grown := int64(objLarge) - int64(objSmall) - engineAllocSlack
	budget := int64(bytesLarge-bytesSmall) / engineAllocBytesPerObject
	return grown - budget
}

// engineAllocIncrement returns the ratio, in thousandths, of the objects that a parse on an engine
// allocates from a small input to a large one, to those that the generated parser allocates for
// them: a fixed cost of either, such as building its machine, cancels out. The metric of TestMetrics
// records it; TestEngineAllocations bounds the engine's own growth instead (engineAllocExcess).
func engineAllocIncrement(engLarge, engSmall, genLarge, genSmall uint64) int64 {
	d := max(int64(genLarge)-int64(genSmall), 1)
	return (int64(engLarge) - int64(engSmall)) * 1000 / d
}

// TestEngineAllocations checks that a run on each engine backend of boundedEngines allocates, for the
// large input over the small one, no more objects than engineAllocBytesPerObject allows per byte of
// the extra input, plus engineAllocSlack, on every workload and kind of run. An engine that allocates
// per instruction, per character or per evaluation of an expression exceeds that budget. The budget
// is absolute, not a ratio over the generated parser: the generated parser allocates so little for
// more input that a ratio over its growth says nothing about the engine.
func TestEngineAllocations(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for i := range workloads {
		w := &workloads[i]
		t.Run(w.name, func(t *testing.T) {
			p := load(t, w.grammar)
			large, small := w.input(4), w.input(8)
			for _, kind := range allocKinds {
				// A recognition of a recovering parse reports the recovered errors and still runs
				// to the end.
				done := func(ok bool, err error) (bool, error) { return ok || kind.recognize && w.partial, err }
				gen := func(in string) uint64 {
					o, _ := allocs(t, w, "generated-go/"+kind.name, func() (bool, error) {
						if kind.recognize {
							return done(false, w.rec(in, sxirruntime.WithUnit(kind.unit)))
						}
						return true, w.gen(in, kind.unit == sxirinput.Bytes)
					})
					return o
				}
				gl, gs := gen(large), gen(small)
				for _, e := range boundedEngines {
					eng := func(in string) uint64 {
						o, _ := allocs(t, w, e.name+"/"+kind.name, func() (bool, error) {
							opts := []engine.ParseOption{engine.WithBackend(e.b), engine.WithUnit(kind.unit)}
							if kind.recognize {
								_, err := p.Parse(in, append(opts, engine.WithRecognize())...)
								return done(false, err)
							}
							return true, parseOK(p, w, in, opts...)
						})
						return o
					}
					el, es := eng(large), eng(small)
					if x := engineAllocExcess(el, es, len(large), len(small)); x > 0 {
						t.Errorf("%s %s: %d objects at %d bytes and %d at %d: %d objects over the budget of %d bytes per object plus %d",
							e.name, kind.name, el, len(large), es, len(small), x, engineAllocBytesPerObject, engineAllocSlack)
					}
					t.Logf("%s %s: %d objects over %d bytes (%d-%d), generated %d-%d", e.name, kind.name, int64(el)-int64(es), len(large)-len(small), el, es, gl, gs)
				}
			}
		})
	}
}

// TestEngineAllocationBudgetCatchesGrowth is the negative control of TestEngineAllocations: the budget
// passes an engine that grows at the measured rate of the workloads and fails one that allocates an
// object for every byte of the extra input, the way an engine that allocates per character does.
func TestEngineAllocationBudgetCatchesGrowth(t *testing.T) {
	const bytes = 32768
	const base = 1000
	measured := base + bytes/13
	if x := engineAllocExcess(uint64(measured), base, bytes, 0); x > 0 {
		t.Errorf("an engine growing at the measured rate fails its budget by %d objects", x)
	}
	perCharacter := base + bytes
	if x := engineAllocExcess(uint64(perCharacter), base, bytes, 0); x <= 0 {
		t.Errorf("an engine allocating per character passes its budget (excess %d)", x)
	}
}
