package vm

import (
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestHostOpStoresAfterNestedRun checks that a case of hostOp stores its value through the bank that
// the run has after the call that made the value. The action of a TEXTVALUE's rule starts a nested
// run that takes a new chunk of every bank, and then moves the outer run's node bank, which the
// banks of the machine never do themselves: a case that took its destination before the call would
// store into the bank the run has left. The body then returns that register from its own loop, which
// would read the bank the run has left if it kept the banks it had before the operation.
func TestHostOpStoresAfterNestedRun(t *testing.T) {
	p := stateBudgetParser(runtime.Limits{})
	vm := &Program{}
	nested := &xflow{code: []xins{{op: bytecode.FlowReturnFail}}}
	for b := range numBanks {
		// More slots than a chunk of MinRegChunkBytes holds, whatever the size of a slot.
		nested.uses = append(nested.uses, bankUse{uint8(b), 2 * MinRegChunkBytes})
		nested.mask |= 1 << b
	}
	xf := decodeFlow(vm, &bytecode.Flow{Regs: 2, Code: []bytecode.FlowInstr{
		flowConst(0, 0),
		{Op: bytecode.FlowTextValue, Dst: []int{1}, Args: []int{0}, Imm: 0},
		{Op: bytecode.FlowReturnOk, Args: []int{1}},
	}})
	regs := &machineOf(p).regs
	fr := &flowRun{xf: xf}
	var mark regMark
	regs.take(fr, xf, &mark)
	want := nodes.Ptr(valueimpl.NewString(nil, 0, 0, "value", 0))
	vm.rules = []*state.Rule{{Act: func(*state.EvalCtx) (any, error) {
		execFlow(vm, p, nested)
		fr.n = slices.Clone(fr.n)
		return want, nil
	}}}
	if vm.runFlow(p, fr) {
		t.Fatal("the body stopped at a CALL")
	}
	if n := len(regs.words.chunks); n < 2 {
		t.Fatalf("the nested run took no new chunk: %d chunks", n)
	}
	if got := fr.n[xf.slots[1][bankNode]]; got != want {
		t.Errorf("TEXTVALUE's register holds %p after a nested run, want the action's value %p", got, want)
	}
	if !fr.ok || fr.res != want {
		t.Errorf("RETURNOK after TEXTVALUE returned %p, %v, want the action's value %p", fr.res, fr.ok, want)
	}
}
