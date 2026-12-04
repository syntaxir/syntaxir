package vm

import (
	"slices"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// The fused operations. Each is the operation of the first decoded instruction of the run of
// instructions it covers, and runs those instructions in order from their own operands, as their
// operations do, with one dispatch. The other instructions of the run stay in place with their own
// operations, so that a jump to one of them runs it and what follows as before.
const (
	opZeroNReturnOk          bytecode.FlowOp = opLeW + 1 + iota // ZERON, RETURNOK
	opPosConstW                                                 // POS, CONSTW
	opPosRecLen                                                 // POS, RECLEN
	opConstWAdd                                                 // CONSTW, ADD
	opConstWScanAtEnd                                           // CONSTW, SCANCLASSAT, SCANENDAT
	opScanAtEnd                                                 // SCANCLASSAT, SCANENDAT
	opGuardLitJump2                                             // GUARDLITJUMP, GUARDLITJUMP
	opMarkGuardLitJump                                          // MARK, GUARDLITJUMP
	opPeekGuardJump                                             // PEEK, GUARDJUMP
	opEqWJumpFalse                                              // EQW, JUMPFALSE
	opEqWJumpTrue                                               // EQW, JUMPTRUE
	opLtWJumpFalse                                              // LTW, JUMPFALSE
	opLtWJumpTrue                                               // LTW, JUMPTRUE
	opPosMarkPosEqWJumpFalse                                    // POS, MARKPOS, EQW, JUMPFALSE
	opPosMarkPos                                                // POS, MARKPOS
	opMarkMatchLitJump                                          // MARK, MATCHLITJUMP
	opMatchClassAdvance                                         // MATCHCLASS, ADVANCE
	opPosCall                                                   // POS, CALL or CALLJUMP
	opMarkCall                                                  // MARK, CALL or CALLJUMP
	opResetCall                                                 // RESET, CALL or CALLJUMP
)

// fusions are the runs of decoded operations that a fused operation covers, longest first where
// one run begins another.
var fusions = []struct {
	ops []bytecode.FlowOp
	op  bytecode.FlowOp
}{
	{[]bytecode.FlowOp{opZeroN, bytecode.FlowReturnOk}, opZeroNReturnOk},
	{[]bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowMarkPos, opEqW, bytecode.FlowJumpFalse}, opPosMarkPosEqWJumpFalse},
	{[]bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowMarkPos}, opPosMarkPos},
	{[]bytecode.FlowOp{bytecode.FlowPos, opConstW}, opPosConstW},
	{[]bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowCall}, opPosCall},
	{[]bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowCallJump}, opPosCall},
	{[]bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowCall}, opMarkCall},
	{[]bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowCallJump}, opMarkCall},
	{[]bytecode.FlowOp{bytecode.FlowReset, bytecode.FlowCall}, opResetCall},
	{[]bytecode.FlowOp{bytecode.FlowReset, bytecode.FlowCallJump}, opResetCall},
	{[]bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowMatchLitJump}, opMarkMatchLitJump},
	{[]bytecode.FlowOp{bytecode.FlowMatchClass, bytecode.FlowAdvance}, opMatchClassAdvance},
	{[]bytecode.FlowOp{opLtW, bytecode.FlowJumpFalse}, opLtWJumpFalse},
	{[]bytecode.FlowOp{opLtW, bytecode.FlowJumpTrue}, opLtWJumpTrue},
	{[]bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowRecLen}, opPosRecLen},
	{[]bytecode.FlowOp{opConstW, bytecode.FlowScanClassAt, bytecode.FlowScanEndAt}, opConstWScanAtEnd},
	{[]bytecode.FlowOp{opConstW, bytecode.FlowAdd}, opConstWAdd},
	{[]bytecode.FlowOp{bytecode.FlowScanClassAt, bytecode.FlowScanEndAt}, opScanAtEnd},
	{[]bytecode.FlowOp{bytecode.FlowGuardLitJump, bytecode.FlowGuardLitJump}, opGuardLitJump2},
	{[]bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowGuardLitJump}, opMarkGuardLitJump},
	{[]bytecode.FlowOp{bytecode.FlowPeek, bytecode.FlowGuardJump}, opPeekGuardJump},
	{[]bytecode.FlowOp{opEqW, bytecode.FlowJumpFalse}, opEqWJumpFalse},
	{[]bytecode.FlowOp{opEqW, bytecode.FlowJumpTrue}, opEqWJumpTrue},
}

// fuse gives each decoded instruction of code that begins a run of fusions the fused operation of
// the run. It matches the operations as decoded, before any of them is fused, so runs may overlap:
// an instruction inside one run may begin another, for the jumps that reach it.
func fuse(code []xins) {
	ops := make([]bytecode.FlowOp, len(code))
	for i := range code {
		ops[i] = code[i].op
	}
	for i := range code {
	next:
		for _, f := range fusions {
			if i+len(f.ops) > len(ops) {
				continue
			}
			for k, op := range f.ops {
				if ops[i+k] != op {
					continue next
				}
			}
			code[i].op = f.op
			break
		}
	}
}

// Unfuse decodes every fused instruction of vm back to the first instruction of its run, which leaves
// the instructions that follow to run from their own places, as the reference build decodes them,
// and returns the function that fuses them again and the number of instructions it decoded back. It is exported for the tests of the engine, which
// pin the parses of the fused decode to those of the decode with one VM instruction per Flow
// instruction.
func (vm *Program) Unfuse() (refuse func(), n int) {
	first := map[bytecode.FlowOp]bytecode.FlowOp{}
	for _, f := range fusions {
		first[f.op] = f.ops[0]
	}
	var undo []func()
	for _, xf := range slices.Concat(vm.flows, vm.streams, vm.lines) {
		if xf == nil {
			continue
		}
		for i := range xf.code {
			x := &xf.code[i]
			if op, ok := first[x.op]; ok {
				fused := x.op
				x.op = op
				undo = append(undo, func() { x.op = fused })
			}
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}, len(undo)
}
