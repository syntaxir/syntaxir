//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
)

// A reader parse prunes its record of first calls with its memo below its commit points, so that the
// record holds the calls of its window, not of the input before it: the record of a long input held
// at the end of a reader parse on a VM is bounded, while a string parse of the input keeps a call for
// each element. The rule y, which calls itself, is called once at the start of each element, so its
// memoization stays deferred and the record takes a call for each element: rules that call none take
// no first-call record, and a rule called again at most positions turns eager and records no more.
func TestReaderFirstCallsPruned(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:item* $$\nrule item = y \"?\"\nrule y = [a-z] / \"(\" y \")\"", 1)
	const n = 20000
	in := strings.Repeat("x?", n)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, reader := range []bool{false, true} {
			o := ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited}}
			src := source{text: in}
			if reader {
				src = chunkSource()
			}
			active, _, control, err := prog.admitParse(prog.ResolveStart("main"), o, optionsFamily(o), false, src)
			if err != nil {
				t.Fatal(err)
			}
			p := state.AcquirePooledParser(&active.sharedProgram)
			if reader {
				p.SetReaderInput(strings.NewReader(in), o.Unit, control, 0)
			} else {
				p.Input = state.NewControlledTextInput(in, o.Unit, true, p.Scratch, control)
			}
			p.MaxDepth, _ = state.DepthLimit(o, o.Backend)
			p.DeferMemo = true
			if _, err := active.Run(p, o.Backend, prog.ResolveStart("main")); err != nil {
				t.Fatal(err)
			}
			pairs, _, _ := p.Memo.FirstCallRecord()
			bytes := p.Memo.ChargedBytes()
			p.ReleaseBatchScratch()
			t.Logf("%s reader=%t: %d first calls, memo %d bytes", b, reader, pairs, bytes)
			if !reader && pairs < n {
				t.Fatalf("%s: the string parse holds %d first calls, want at least %d", b, pairs, n)
			}
			if reader && pairs > 4096 {
				t.Fatalf("%s: the reader parse holds %d first calls of an input of %d elements", b, pairs, n)
			}
		}
	}
}
