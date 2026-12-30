package vm

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// xflow is a Flow body decoded for the interpreter (runFlow) when the program is built: each
// register is a slot in the bank of each type it holds (bytecode.Flow.Types), and each instruction
// names the slots it reads and writes, with an operation of its own for each type of a polymorphic
// operation and its immediate decoded.
type xflow struct {
	code []xins
	uses []bankUse // the banks the body uses and the number of its slots in each
	mask uint16    // the banks of uses, a bit for each
	src  *bytecode.Flow
	// pcs holds, by instruction of the body, the index of its first decoded instruction.
	pcs []int32
	// slots holds, by register and bank, the slot of the register in the bank, or -1.
	slots [][numBanks]int32
}

// bankUse is the number of slots n of a body in the bank bank.
type bankUse struct {
	bank uint8
	n    int
}

// xins is a decoded instruction. r holds the slots of the destinations and then of the arguments,
// in the order of the instruction, and an opArgs right after it holds those that r has no room for;
// the immediate is in x, k and flag as each operation says, k indexing a table of the program for the
// immediates that do not fit (Program.trivia and Program.shapes), and src is the instruction it was
// decoded from, which only diagnostics and the operations that run rarely read.
type xins struct {
	op     bytecode.FlowOp
	flag   bool
	target int32
	r      [6]int32
	x      [3]int32
	k      int
	src    *bytecode.FlowInstr
}

// The operations of decoded instructions beyond those of bytecode.FlowOp: the polymorphic
// operations of each bank, the writes of the null value, and the trap of an instruction no path
// reaches. A decoded body has no FlowConst, FlowMove, FlowEq, FlowNe, FlowLt or FlowLe. They begin
// after the last operation of bytecode.FlowOp (opBase).
const (
	opConstW bytecode.FlowOp = opBase + iota // a word constant k into r[0]
	opNop                                    // nothing: a write of a discarded destination
	opTrap                                   // an instruction that no path reaches
	opMoveW                                  // r[1] into r[0], in the bank of the operation
	opMoveN
	opMoveV
	opMoveT
	opMoveM
	opMoveX
	opMoveE
	opMoveF
	opMoveY
	opMoveU
	opZeroW // the zero value into r[0], in the bank of the operation (a write of the null value)
	opZeroN
	opZeroV
	opZeroT
	opZeroM
	opZeroX
	opZeroE
	opZeroF
	opZeroY
	opZeroU
	opEqW // whether r[1] and r[2] are equal, in the bank of the operation, into r[0]; flag negates
	opEqN
	opEqT
	opEqF
	opEqY
	opEqU
	opLtW // whether r[1] < r[2] into r[0]
	opLeW // whether r[1] <= r[2] into r[0]
	// opArgs holds in r the slots of the registers of the instruction before it that do not fit in its
	// own r, in the same order. It is never run: the instruction it extends steps over it.
	opArgs
)

// opBase is the first operation of the decoded instructions beyond those of bytecode.FlowOp, which
// end with FlowResumeStream: the constant below fails to compile when they reach it.
const (
	opBase                 = 0xA0
	_      bytecode.FlowOp = opBase - bytecode.FlowResumeStream - 1
)

// decodeFlow decodes the Flow body f, which must be well typed (bytecode.Flow.Types), as a loaded
// module is.
func decodeFlow(vm *Program, f *bytecode.Flow) *xflow {
	// The interpreter reads the registers of an instruction by the counts of its operation and
	// indexes their slots without bounds checks, so an instruction with other counts or a register
	// outside the frame, which a loaded module cannot have, stops the decoding.
	for pc := range f.Code {
		in := &f.Code[pc]
		if s, ok := in.Op.Shape(); !ok || len(in.Dst) != s.Dst || len(in.Args) != s.Args {
			panic(fmt.Sprintf("internal error: vm: %v at %d with %d destinations and %d arguments", in.Op, pc, len(in.Dst), len(in.Args)))
		}
		for _, r := range in.Dst {
			if r < -1 || r >= f.Regs {
				panic(fmt.Sprintf("internal error: vm: %v at %d writes register %d of a frame of %d", in.Op, pc, r, f.Regs))
			}
		}
		for _, r := range in.Args {
			if r < 0 || r >= f.Regs {
				panic(fmt.Sprintf("internal error: vm: %v at %d reads register %d of a frame of %d", in.Op, pc, r, f.Regs))
			}
		}
	}
	ty, err := f.Types()
	if err != nil {
		panic(fmt.Sprintf("internal error: vm: a Flow body that is not well typed: %v", err))
	}
	// slot holds, by register and bank, the register's slot in the bank, or -1.
	slot := make([][numBanks]int32, f.Regs)
	var next [numBanks]int32
	for r, h := range ty.Holds {
		for b := range slot[r] {
			slot[r][b] = -1
		}
		for t := range bytecode.FlowType(32) {
			if b := bankOf(t); h.Has(t) && b >= 0 && slot[r][b] < 0 {
				slot[r][b] = next[b]
				next[b]++
			}
		}
	}
	sinks := [numBanks]int32{-1, -1, -1, -1, -1, -1, -1, -1, -1, -1}
	sink := func(b int) int32 {
		if sinks[b] < 0 {
			sinks[b] = next[b]
			next[b]++
		}
		return sinks[b]
	}
	xf := &xflow{src: f, pcs: make([]int32, len(f.Code)), slots: slot}
	for pc := range f.Code {
		in := &f.Code[pc]
		xf.pcs[pc] = int32(len(xf.code))
		args, dsts := ty.Args[pc], ty.Dst[pc]
		if args == nil {
			xf.code = append(xf.code, xins{op: opTrap, src: in})
			continue
		}
		// zeros writes the null value to every slot of the register d.
		zeros := func(d int) {
			if d < 0 {
				return
			}
			for i, n := range in.Dst {
				if n == d && dsts[i] != bytecode.FlowTNull {
					panic(fmt.Sprintf("internal error: vm: %v at %d writes register %d twice", in.Op, pc, d))
				}
			}
			for b, s := range slot[d] {
				if s >= 0 {
					xf.code = append(xf.code, xins{op: opZeroW + bytecode.FlowOp(b), r: [6]int32{s}, src: in})
				}
			}
		}
		x := xins{op: in.Op, src: in}
		// ext extends x when its registers do not fit in x.r (opArgs).
		ext := xins{op: opArgs, src: in}
		reg := func(i int) *int32 {
			if i < len(x.r) {
				return &x.r[i]
			}
			return &ext.r[i-len(x.r)]
		}
		for i, d := range in.Dst {
			t := dsts[i]
			switch b := bankOf(t); {
			case t == bytecode.FlowTNull:
				zeros(d)
				*reg(i) = -1
			case d < 0:
				*reg(i) = sink(b)
			default:
				*reg(i) = mustSlot(slot[d][b], pc, d)
			}
		}
		for i, a := range in.Args {
			*reg(len(in.Dst) + i) = -1 // the null value of a MOVE, which reads nothing
			if b := bankOf(args[i]); b >= 0 {
				*reg(len(in.Dst) + i) = mustSlot(slot[a][b], pc, a)
			}
		}
		vm.decodeImm(&x, in, args)
		if x.op == opNop && len(xf.code) > int(xf.pcs[pc]) {
			continue // the zeros are the whole instruction
		}
		xf.code = append(xf.code, x)
		if len(in.Dst)+len(in.Args) > len(x.r) {
			xf.code = append(xf.code, ext)
		}
	}
	for i := range xf.code {
		x := &xf.code[i]
		if s, _ := x.src.Op.Shape(); s.Target && x.op == x.src.Op {
			x.target = xf.pcs[x.src.Target]
		}
	}
	if fuseInstructions {
		fuse(xf.code)
	}
	for b, n := range next {
		if n > 0 {
			xf.uses = append(xf.uses, bankUse{bank: uint8(b), n: int(n)})
			xf.mask |= 1 << b
		}
	}
	return xf
}

// decodeImm sets the operation of x, decoded from in whose arguments have the types args, for the
// polymorphic operations, and decodes the immediates that the interpreter reads from x.
func (vm *Program) decodeImm(x *xins, in *bytecode.FlowInstr, args []bytecode.FlowType) {
	switch in.Op {
	case bytecode.FlowConst:
		switch v := in.Imm.(type) {
		case bool:
			x.op, x.k = opConstW, b2i(v)
		case int:
			x.op, x.k = opConstW, v
		default: // the null value, written by zeros
			x.op = opNop
		}
		if x.r[0] < 0 {
			x.op = opNop
		}
	case bytecode.FlowMove:
		if args[0] == bytecode.FlowTNull {
			x.op = opNop // written by zeros
			break
		}
		x.op = opMoveW + bytecode.FlowOp(bankOf(args[0]))
	case bytecode.FlowEq, bytecode.FlowNe:
		x.flag = in.Op == bytecode.FlowNe
		switch b := bankOf(args[0]); b {
		case bankWord:
			x.op = opEqW
		case bankNode:
			x.op = opEqN
		case bankText:
			x.op = opEqT
		case bankFrame:
			x.op = opEqF
		case bankError:
			x.op = opEqY
		case bankRun:
			x.op = opEqU
		default:
			panic(fmt.Sprintf("internal error: vm: %v of %v", in.Op, args[0]))
		}
	case bytecode.FlowLt:
		x.op = opLtW
	case bytecode.FlowLe:
		x.op = opLeW
	case bytecode.FlowNewTerminal, bytecode.FlowNewSeq, bytecode.FlowNewList, bytecode.FlowNewErrorNode:
		x.k = ownFlag(in.Imm.(bool))
	case bytecode.FlowMatchClassNode:
		t := in.Imm.(bytecode.FlowClassNodeOf)
		x.x[0], x.x[1], x.k = imm32(t.Test.Class), imm32(expID(t.Test.Expect)), ownFlag(t.Own)
	case bytecode.FlowMatchClass, bytecode.FlowScanClass, bytecode.FlowScanClassCount:
		t := in.Imm.(bytecode.FlowClassTestOf)
		x.x[0], x.x[1] = imm32(t.Class), imm32(expID(t.Expect))
	case bytecode.FlowScanClassAt:
		t := in.Imm.(bytecode.FlowScanClassOf)
		x.x[0], x.x[1], x.x[2] = imm32(t.Test.Class), imm32(expID(t.Test.Expect)), imm32(t.Site)
	case bytecode.FlowScanClassCommit, bytecode.FlowScanClassCommitIf:
		t := in.Imm.(bytecode.FlowScanCommitOf)
		x.x[0], x.x[1], x.x[2] = imm32(t.Test.Class), imm32(expID(t.Test.Expect)), imm32(t.Site)
	case bytecode.FlowGuard:
		g := in.Imm.(bytecode.FlowGuardOf)
		x.x[0], x.k = imm32(g.Class), g.Depth
	case bytecode.FlowGuardJump:
		t := in.Imm.(bytecode.FlowGuardTestOf)
		x.x[0], x.k, x.x[1] = imm32(t.Guard.Class), t.Guard.Depth, imm32(expID(t.Expect))
	case bytecode.FlowGuardLit:
		g := in.Imm.(bytecode.FlowLitGuardOf)
		x.x[0], x.flag, x.k = g.Rune, g.Fold, g.Depth
	case bytecode.FlowGuardLitJump:
		t := in.Imm.(bytecode.FlowLitGuardTestOf)
		x.x[0], x.flag, x.k, x.x[1] = t.Guard.Rune, t.Guard.Fold, t.Guard.Depth, imm32(expID(t.Expect))
	case bytecode.FlowAssertJump:
		t := in.Imm.(bytecode.FlowAnchorTestOf)
		x.x[0], x.x[1] = imm32(t.Anchor), imm32(expID(t.Expect))
	case bytecode.FlowExpect, bytecode.FlowMergeRenamed, bytecode.FlowMissingScope:
		x.x[0] = imm32(expID(in.Imm.(bytecode.FlowExpectOf)))
	case bytecode.FlowMatchLit, bytecode.FlowMatchLitJump:
		l := in.Imm.(bytecode.FlowLitOf)
		x.x[0], x.x[1], x.flag = imm32(l.Str), imm32(l.Exp), l.Fold
	case bytecode.FlowMatchLitNode:
		l := in.Imm.(bytecode.FlowLitNodeOf)
		x.x[0], x.x[1], x.flag, x.x[2] = imm32(l.Lit.Str), imm32(l.Lit.Exp), l.Lit.Fold, imm32(l.Text)
		x.k = ownFlag(l.Own)
	case bytecode.FlowCall, bytecode.FlowCallJump, bytecode.FlowCallIf, bytecode.FlowCallJumpIf:
		c := in.Imm.(bytecode.FlowCallOf)
		x.x[0], x.x[1], x.flag, x.x[2] = imm32(c.Rule), imm32(c.Level), c.Left, int32(b2i(c.Commit))
	case bytecode.FlowAnchor:
		x.k = in.Imm.(bytecode.FlowKeepOf).UTF8
	case bytecode.FlowNewVals, bytecode.FlowInClass, bytecode.FlowAtAnchor, bytecode.FlowLiteralText,
		bytecode.FlowStr, bytecode.FlowSetCapture, bytecode.FlowNewFrame, bytecode.FlowFrameVal,
		bytecode.FlowAttachFrame, bytecode.FlowRunHot, bytecode.FlowRunWalked, bytecode.FlowScanReach,
		bytecode.FlowScanEnd, bytecode.FlowScanReachAt, bytecode.FlowScanEndAt, bytecode.FlowScanKids,
		bytecode.FlowPred, bytecode.FlowStreamOn, bytecode.FlowTextValue, bytecode.FlowScanHot,
		bytecode.FlowCheckpointOn, bytecode.FlowResumeTop:
		x.k = in.Imm.(int)
	case bytecode.FlowTriviaGuard, bytecode.FlowTriviaGuardJump:
		x.k = len(vm.trivia)
		vm.trivia = append(vm.trivia, in.Imm.(bytecode.FlowTriviaOf))
	case bytecode.FlowShapeSingle, bytecode.FlowScopeValue, bytecode.FlowShapeCapture:
		x.k = len(vm.shapes)
		vm.shapes = append(vm.shapes, in.Imm.(bytecode.FlowShapeOf))
	case bytecode.FlowSilent:
		s := in.Imm.(bytecode.FlowSilenceOf)
		x.x[0], x.x[1], x.flag = imm32(s.Delta), imm32(s.Site), s.Ok
	case bytecode.FlowRunBegin:
		s := in.Imm.(bytecode.FlowRunWalkOf)
		x.x[0], x.flag, x.k = imm32(s.Site), s.Build, b2i(s.KeyEnv)
	case bytecode.FlowBind:
		b := in.Imm.(bytecode.FlowBindOf)
		x.x[0], x.x[1] = imm32(b.Var), imm32(b.Action)
	case bytecode.FlowInsertMissing, bytecode.FlowNewMissingNode:
		s := in.Imm.(bytecode.FlowInsertionOf)
		x.x[0], x.x[1], x.flag = imm32(s.Site), imm32(s.Text), s.Own
	case bytecode.FlowResumeStart:
		s := in.Imm.(bytecode.FlowResumeOf)
		x.k = len(vm.resumes)
		vm.resumes = append(vm.resumes, s)
	}
}

// ownFlag returns the flag of a node whose immediate own (bytecode.FlowImmOwn) is as given, so that an
// instruction that makes the node tests nothing.
func ownFlag(own bool) int { return int(valueimpl.FlagIf(own, valueimpl.FlagFresh)) }

// imm32 returns the immediate v of a decoded instruction as the int32 that the instruction holds.
// A loaded module reads such an immediate as an int32 and bounds it by a table of the module or by
// the number of its instructions, so it fits; the decoder stops rather than truncate one that does
// not.
func imm32[T ~int | ~int32](v T) int32 {
	if int64(v) != int64(int32(v)) {
		panic(fmt.Sprintf("internal error: vm: immediate %d out of the range of int32", v))
	}
	return int32(v)
}

// mustSlot returns the slot s of register r, which an operand of the instruction at pc names. Every
// slot comes from the count of its bank (decodeFlow), so it is below the number of slots that each
// run of the body takes in the bank, after decodeFlow has checked that every register is within the
// frame and that each instruction has the registers of its operation; a register that the types of
// the body give no slot in the bank of an operand would make it -1, which the load check of the
// types rules out (bytecode.Flow.Types). The interpreter indexes the register files without bounds
// checks (at) on this ground, so the decoder stops rather than decode such an operand.
func mustSlot(s int32, pc, r int) int32 {
	if s < 0 {
		panic(fmt.Sprintf("internal error: vm: register %d at %d has no slot of the type of its operand", r, pc))
	}
	return s
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// DropUsedBanks removes the last bank of the uses of every decoded rule body of vm, as a decoding
// that missed a bank would, and returns the function that undoes it. With maskOnly it removes the
// bank from the mask alone, which only the check of the reference build of mechanism G320 reads. It
// is exported for the tests of the engine, which check what a parse does with such a body.
func (vm *Program) DropUsedBanks(maskOnly bool) (restore func()) {
	var undo []func()
	for _, xf := range vm.flows {
		if xf == nil || len(xf.uses) == 0 {
			continue
		}
		uses, mask := xf.uses, xf.mask
		n := len(uses) - 1
		xf.mask &^= 1 << uses[n].bank
		if !maskOnly {
			xf.uses = uses[:n:n]
		}
		undo = append(undo, func() { xf.uses, xf.mask = uses, mask })
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}
}

// DamageLiterals makes every decoded literal instruction of vm name a literal past the string table,
// as a corrupted module that escaped the checks of a loaded file would, so that a parse faults when
// it runs one, and returns the function that undoes it. It is exported for the tests of the engine
// and of package document, which check how a fault of the VM is reported.
func (vm *Program) DamageLiterals() (restore func()) {
	var undo []func()
	for _, xf := range slices.Concat(vm.flows, vm.streams, vm.lines) {
		if xf == nil {
			continue
		}
		for i := range xf.code {
			switch x := &xf.code[i]; x.op {
			case bytecode.FlowMatchLit, bytecode.FlowMatchLitJump, bytecode.FlowMatchLitNode:
				old := x.x[0]
				x.x[0] = int32(len(vm.runes))
				undo = append(undo, func() { x.x[0] = old })
			}
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}
}
