package vm

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestDecodeImmediateRanges checks that the decoder keeps the counts of a resumed repetition in
// their full range, which the load allows, and stops rather than truncate an immediate that does
// not fit the 32 bits of the instruction.
func TestDecodeImmediateRanges(t *testing.T) {
	const big = 1<<32 + 5
	vm := &Program{}
	xf := decodeFlow(vm, &bytecode.Flow{Regs: 1, Code: []bytecode.FlowInstr{
		{Op: bytecode.FlowResumeStart, Dst: []int{0}, Imm: bytecode.FlowResumeOf{Site: 1, Min: big - 1, Max: big}},
		{Op: bytecode.FlowReturnFail},
	}})
	if s := vm.resumes[xf.code[0].k]; s.Min != big-1 || s.Max != big {
		t.Errorf("RESUMESTART decodes counts %d to %d, want %d to %d", s.Min, s.Max, big-1, big)
	}
	func() {
		defer func() {
			if v := recover(); v == nil || !strings.Contains(v.(string), "out of the range of int32") {
				t.Errorf("a class past int32 decodes, or panics with %v", v)
			}
		}()
		var x xins
		(&Program{}).decodeImm(&x, &bytecode.FlowInstr{Op: bytecode.FlowMatchClass, Imm: bytecode.FlowClassTestOf{Class: big}}, nil)
	}()
}

// TestDecodeRegisterCounts checks that the decoder stops on an instruction whose registers are not
// those of its operation or not within the frame, which a loaded module cannot have, rather than
// leave the interpreter to read a slot outside the register file.
func TestDecodeRegisterCounts(t *testing.T) {
	for _, in := range []bytecode.FlowInstr{
		{Op: bytecode.FlowPos},
		{Op: bytecode.FlowPos, Dst: []int{0}, Args: []int{0}},
		{Op: bytecode.FlowSetPos},
		{Op: bytecode.FlowPos, Dst: []int{1}},
		{Op: bytecode.FlowSetPos, Args: []int{-1}},
		{Op: bytecode.FlowPos, Dst: []int{-2}},
	} {
		func() {
			defer func() {
				if v := recover(); v == nil || !strings.Contains(v.(string), "internal error: vm:") {
					t.Errorf("%v with %d destinations and %d arguments decodes, or panics with %v", in.Op, len(in.Dst), len(in.Args), v)
				}
			}()
			decodeFlow(&Program{}, &bytecode.Flow{Regs: 1, Code: []bytecode.FlowInstr{
				{Op: bytecode.FlowPos, Dst: []int{0}}, in, {Op: bytecode.FlowReturnFail},
			}})
		}()
	}
}

// TestDecodedOpsAboveInstructionSet checks that the operations of decoded instructions and the fused
// operations take codes above every operation of the instruction set and within the byte of an
// operation, so that no decoded code stands for two operations.
func TestDecodedOpsAboveInstructionSet(t *testing.T) {
	if n := len(bytecode.FlowShapes); n > int(opConstW) {
		t.Fatalf("the instruction set has %d operations, past the first decoded operation %#x", n, opConstW)
	}
	if opResetCallJump < opConstW || int(opResetCallJump) > 0xff {
		t.Fatalf("the last fused operation is %#x, outside [%#x, 0xff]", opResetCallJump, opConstW)
	}
}
