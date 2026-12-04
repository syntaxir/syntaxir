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

// boundedEngines are the engine backends whose allocations TestEngineAllocations bounds, each with
// the largest ratio, in thousandths, of the objects that a run on it allocates for more input to
// those that the same kind of run of the generated Go parser allocates for the same input
// (engineAllocIncrement), on every kind of run (allocKinds). The bound is relative to the generated
// parser, not absolute: the generated parser's own metrics bound what it allocates. The engines
// share the values and the parser state of the generated parser's runtime, and the VMs keep their
// registers in banks that a run reuses, so each allocates about what it allocates for each piece of
// input: the ratio was 950 to 1252 on the parses of the workloads and at most 1150 on the
// recognitions that allocate more than engineAllocSlack, while a VM that boxed a value per
// instruction allocated hundreds of times more, and a closure engine that allocated the read of each
// guarded choice over a hundred times more.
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
// beyond its ceiling. A recognition of the generated parser allocates almost nothing for more
// input, a single object or none on some workloads, where a ratio says nothing; the work stacks
// of an engine grow a few times as the input grows, up to 7 objects on the workloads.
const engineAllocSlack = 16

// engineAllocIncrement returns the ratio, in thousandths, of the objects that a parse on an engine
// allocates from a small input to a large one, to those that the generated parser allocates for
// them: a fixed cost of either, such as building its machine, cancels out.
func engineAllocIncrement(engLarge, engSmall, genLarge, genSmall uint64) int64 {
	d := max(int64(genLarge)-int64(genSmall), 1)
	return (int64(engLarge) - int64(engSmall)) * 1000 / d
}

// TestEngineAllocations checks that a run on each engine backend of boundedEngines allocates for
// more input at most its ceiling of the objects that the same kind of run of the generated Go parser
// allocates, and engineAllocSlack more, on every workload and kind of run, so that an engine that allocates per instruction or
// per character fails the landing that makes it. The metric engine-alloc-increment of TestMetrics
// records the ratios of the parses on the full inputs.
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
					r := engineAllocIncrement(el, es, gl, gs)
					if int64(el)-int64(es) > (int64(gl)-int64(gs))*e.max/1000+engineAllocSlack {
						t.Errorf("%s %s: %d objects at %d bytes and %d at %d, against %d and %d of the generated parser: %d thousandths, more than %d and %d objects",
							e.name, kind.name, el, len(large), es, len(small), gl, gs, r, e.max, engineAllocSlack)
					}
					t.Logf("%s %s: %d thousandths (%d-%d against %d-%d)", e.name, kind.name, r, el, es, gl, gs)
				}
			}
		})
	}
}
