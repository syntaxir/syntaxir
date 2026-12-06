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
	opZeroNReturnOk             bytecode.FlowOp = opLeW + 1 + iota // ZERON, RETURNOK
	opPosConstW                                                    // POS, CONSTW
	opPosRecLen                                                    // POS, RECLEN
	opConstWAdd                                                    // CONSTW, ADD
	opScanAtEnd                                                    // SCANCLASSAT, SCANENDAT
	opMarkGuardLitJump                                             // MARK, GUARDLITJUMP
	opPeekGuardJump                                                // PEEK, GUARDJUMP
	opEqWJumpFalse                                                 // EQW, JUMPFALSE
	opEqWJumpTrue                                                  // EQW, JUMPTRUE
	opLtWJumpFalse                                                 // LTW, JUMPFALSE
	opLtWJumpTrue                                                  // LTW, JUMPTRUE
	opPosMarkPosEqWJumpFalse                                       // POS, MARKPOS, EQW, JUMPFALSE
	opPosMarkPos                                                   // POS, MARKPOS
	opMarkMatchLitJump                                             // MARK, MATCHLITJUMP
	opMatchClassAdvance                                            // MATCHCLASS, ADVANCE
	opPosCallJump                                                  // POS, CALLJUMP
	opMarkCallJump                                                 // MARK, CALLJUMP
	opResetCallJump                                                // RESET, CALLJUMP
	opPosAdvanceTextNewTerminal                                    // POS, ADVANCE, TEXT, NEWTERMINAL
	opAdvanceJump                                                  // ADVANCE, JUMP
)

// fusions are the runs of decoded operations that a fused operation covers, longest first where
// one run begins another. Each run has a fused operation of its own and a name, by which the tests
// find that every kind is fused and run.
var fusions = []struct {
	name string
	ops  []bytecode.FlowOp
	op   bytecode.FlowOp
}{
	{"ZeroNReturnOk", []bytecode.FlowOp{opZeroN, bytecode.FlowReturnOk}, opZeroNReturnOk},
	{"PosMarkPosEqWJumpFalse", []bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowMarkPos, opEqW, bytecode.FlowJumpFalse}, opPosMarkPosEqWJumpFalse},
	{"PosMarkPos", []bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowMarkPos}, opPosMarkPos},
	{"PosConstW", []bytecode.FlowOp{bytecode.FlowPos, opConstW}, opPosConstW},
	{"PosCallJump", []bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowCallJump}, opPosCallJump},
	{"MarkCallJump", []bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowCallJump}, opMarkCallJump},
	{"ResetCallJump", []bytecode.FlowOp{bytecode.FlowReset, bytecode.FlowCallJump}, opResetCallJump},
	{"MarkMatchLitJump", []bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowMatchLitJump}, opMarkMatchLitJump},
	{"MatchClassAdvance", []bytecode.FlowOp{bytecode.FlowMatchClass, bytecode.FlowAdvance}, opMatchClassAdvance},
	{"PosAdvanceTextNewTerminal", []bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowAdvance, bytecode.FlowText, bytecode.FlowNewTerminal}, opPosAdvanceTextNewTerminal},
	{"AdvanceJump", []bytecode.FlowOp{bytecode.FlowAdvance, bytecode.FlowJump}, opAdvanceJump},
	{"LtWJumpFalse", []bytecode.FlowOp{opLtW, bytecode.FlowJumpFalse}, opLtWJumpFalse},
	{"LtWJumpTrue", []bytecode.FlowOp{opLtW, bytecode.FlowJumpTrue}, opLtWJumpTrue},
	{"PosRecLen", []bytecode.FlowOp{bytecode.FlowPos, bytecode.FlowRecLen}, opPosRecLen},
	{"ConstWAdd", []bytecode.FlowOp{opConstW, bytecode.FlowAdd}, opConstWAdd},
	{"ScanAtEnd", []bytecode.FlowOp{bytecode.FlowScanClassAt, bytecode.FlowScanEndAt}, opScanAtEnd},
	{"MarkGuardLitJump", []bytecode.FlowOp{bytecode.FlowMark, bytecode.FlowGuardLitJump}, opMarkGuardLitJump},
	{"PeekGuardJump", []bytecode.FlowOp{bytecode.FlowPeek, bytecode.FlowGuardJump}, opPeekGuardJump},
	{"EqWJumpFalse", []bytecode.FlowOp{opEqW, bytecode.FlowJumpFalse}, opEqWJumpFalse},
	{"EqWJumpTrue", []bytecode.FlowOp{opEqW, bytecode.FlowJumpTrue}, opEqWJumpTrue},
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

// FusionKinds returns the names of the kinds of fused runs, one for each fused operation. It is
// exported for the tests of the engine (Program.Unfuse, Program.TrapFusion).
func FusionKinds() []string {
	names := make([]string, len(fusions))
	for i, f := range fusions {
		names[i] = f.name
	}
	return names
}

// rewriteFused gives every fused instruction of vm the operation that op returns for its kind, and
// returns the function that restores the fused operations and the number of instructions of each
// kind that it rewrote.
func (vm *Program) rewriteFused(op func(kind int) (bytecode.FlowOp, bool)) (restore func(), counts map[string]int) {
	kind := map[bytecode.FlowOp]int{}
	for i, f := range fusions {
		kind[f.op] = i
	}
	counts = map[string]int{}
	var undo []func()
	for _, xf := range slices.Concat(vm.flows, vm.streams, vm.lines) {
		if xf == nil {
			continue
		}
		for i := range xf.code {
			x := &xf.code[i]
			k, ok := kind[x.op]
			if !ok {
				continue
			}
			to, ok := op(k)
			if !ok {
				continue
			}
			fused := x.op
			x.op = to
			counts[fusions[k].name]++
			undo = append(undo, func() { x.op = fused })
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}, counts
}

// Unfuse decodes every fused instruction of vm back to the first instruction of its run, which
// leaves the instructions that follow to run from their own places, as the reference build decodes
// them. It returns the function that fuses them again and the number of instructions of each kind
// (FusionKinds) that it decoded back. It is exported for the tests of the engine, which pin the
// parses of the fused decode to those of the decode with one VM instruction per Flow instruction.
func (vm *Program) Unfuse() (refuse func(), counts map[string]int) {
	return vm.rewriteFused(func(k int) (bytecode.FlowOp, bool) { return fusions[k].ops[0], true })
}

// TrapFusion makes every fused instruction of the kind named kind (FusionKinds) a trap, which
// panics when a parse runs it, and returns the function that restores them. It is exported for the
// tests of the engine, which check by it that the parses they compare run each kind.
func (vm *Program) TrapFusion(kind string) (restore func()) {
	restore, _ = vm.rewriteFused(func(k int) (bytecode.FlowOp, bool) { return opTrap, fusions[k].name == kind })
	return restore
}
