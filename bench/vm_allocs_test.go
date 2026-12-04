package bench

import (
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// vmAllocIncrementMax is the largest ratio, in thousandths, of the objects that a VM parse allocates
// for more input to those that the generated Go parser allocates for the same input
// (vmAllocIncrement). The VMs share the values and the parser state of the generated parser's
// runtime and keep their registers in banks that a parse reuses, so they allocate about what it
// allocates for each piece of input: the ratio was 1090 to 1280 on the workloads, and a VM that
// boxed a value per instruction allocated hundreds of times more.
const vmAllocIncrementMax = 1500

// vmAllocIncrement returns the ratio, in thousandths, of the objects that a parse on the route vm
// allocates from the input small to the input large, to those that the parse on the route gen
// allocates for them: a fixed cost of either, such as building its machine, cancels out.
func vmAllocIncrement(vmLarge, vmSmall, genLarge, genSmall uint64) int64 {
	d := max(int64(genLarge)-int64(genSmall), 1)
	return (int64(vmLarge) - int64(vmSmall)) * 1000 / d
}

// TestVMAllocations checks that a parse on each VM allocates for more input at most
// vmAllocIncrementMax thousandths of the objects that the generated Go parser allocates, on every
// workload, so that a VM that allocates per instruction or per character fails the landing that
// makes it. The metric vm-alloc-increment of TestMetrics records the ratios on the full inputs.
func TestVMAllocations(t *testing.T) {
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
			for _, be := range backends {
				if be.b == engine.Closure {
					continue
				}
				vm := func(in string) uint64 {
					o, _ := allocs(t, w, be.name, func() (bool, error) {
						return true, parseOK(p, w, in, engine.WithBackend(be.b), engine.WithUnit(sxirinput.Bytes))
					})
					return o
				}
				vl, vs := vm(large), vm(small)
				r := vmAllocIncrement(vl, vs, gl, gs)
				if r > vmAllocIncrementMax {
					t.Errorf("%s: %d objects at %d bytes and %d at %d, against %d and %d of the generated parser: %d thousandths, more than %d",
						be.name, vl, len(large), vs, len(small), gl, gs, r, vmAllocIncrementMax)
				}
				t.Logf("%s: %d thousandths", be.name, r)
			}
		})
	}
}
