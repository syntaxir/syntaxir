package vm

import (
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// The S4 engine (design record 093): one iterative switch engine over compact instructions that
// carry their own failure targets. Its inner loop keeps the position, the units since the last flush
// and the farthest failure in locals and calls the parser only for its slow twins; every operation
// that may start a nested run, and every call it cannot run as a frame, leaves for an outer loop
// that writes the loop state back, runs the operation through the reference code (hostOp, stepOp
// and the generic call protocol of package state) and reloads.
//
// A program that the loader accepts (s4Load) runs every Flow body of the module on the engine:
// rule bodies, line and skip bodies of Operators Rules, and the bodies that a generic call starts
// as the root of a nested run. A module it refuses runs on the recursive driver; the refusal is
// scaffolding that leaves when S4 lowers every module.

// sop is an operation of the S4 engine.
type sop uint8

// sins is an instruction of the S4 engine, 12 bytes: the operation, its flags, a small operand,
// the failure target and an immediate. The instruction at the same index of s4prog.xs is the
// decoded instruction it was lowered from, whose operands the operations that need more than these
// read, and which the slow twins (stepOp, hostOp) run.
type sins struct {
	op   sop
	fl   uint8  // flags of the operation: the call kind of a call
	a    uint16 // a small operand: a register slot or a table index
	fail int32  // the failure target, a pc of the program, or the next instruction
	x    int32  // an immediate: the callee's rule ID of a call, a class, an expectation
}

// kindFlags is the call kind of a rule (design record 093, Call Kinds), a set of the behaviours of
// its frame. A kind with kFrame runs as a frame of the engine in a parse where its other flags
// allow it; every other call runs through the generic protocol of package state from the outer
// loop, which starts the callee's body as the root of a nested run.
type kindFlags uint8

const (
	kFrame     kindFlags = 1 << iota // the call runs as a frame
	kCharge                          // the frame counts the unit of the call
	kCaps                            // the frame takes the capture frame of the rule (InvokeBegin)
	kSeen                            // the frame tests and sets the rule's seen bit (FirstCall)
	kFastParse                       // the frame runs only in a parse that is not slow (s4Slow)
	kPlainCall                       // the reference of the call is CallPlain
	kStepCall                        // the reference of the call is StepCall
	kLeftCall                        // the reference of the call is LeftAnswer
)

// The call kinds as flag sets. A call site's kind is that of its callee, except that a CALL marked
// left in the inlined family is a left call, and a call of a step rule is a step call only at
// binding level 0 (Program.step).
const (
	kindPlain   = kFrame | kCharge | kPlainCall // CallPlain of a plain rule
	kindFirst   = kFrame | kCharge | kFastParse // Call of an unmemoized rule
	kindFirstM  = kindFirst | kSeen             // Call of a rule whose memoization the first call defers
	kindStep    = kFrame | kCharge | kFastParse | kStepCall
	kindGeneric = kindFlags(0)
	kindLeft    = kLeftCall
)

// saveSet is the set of parser states that a frame of a rule saves (design record 093, Save sets),
// a bit for each row of the table. The start position is always saved and is not a bit.
type saveSet uint16

const (
	svRec       saveSet = 1 << iota // recovered errors: the callee can reach #recover or #missing
	svMissing                       // the missing-token mark: the callee can reach #missing
	svFrame                         // the current capture frame: the callee has captures
	svTrail                         // the trail: the callee can extend it
	svEnv                           // the environment: the callee can bind a variable
	svCut                           // the cut flag: the callee's body reads or sets it
	svFrameTop                      // the capture-frame top: the body or its action can take a frame
	svDepth                         // the depth: the rule is on a cycle of the call graph
	svUnknown                       // a state the summary cannot decide: the rule runs generic
	numSaveRows = 9
)

// saveRowNames names the rows of a saveSet, for the tests and the summaries that they print.
var saveRowNames = [numSaveRows]string{"rec", "missing", "frame", "trail", "env", "cut", "frametop", "depth", "unknown"}

// The word slots of a frame's saved states at the end of its callee's window, in this order, each
// present when its row is in the save set. The environment and the capture-frame top are no words:
// they are saved in s4Machine.saves, one record for a frame that saves either.
const (
	slotRec = iota
	slotMissing
	slotTrail
	slotCut
	numSaveSlots
)

// srule is a rule of an S4 program: its call kind, its save set, its body (an index of
// s4prog.bodies, or -1 for a rule without a Flow body) and the facts of its frame.
type srule struct {
	kind kindFlags
	save saveSet
	body int32
	// slots holds, by saved word (slotRec ...), its slot in the callee's window, or -1.
	slots [numSaveSlots]int16
	// ptrs reports that the frame saves pointers in an entry of s4Machine.ptrs: the environment
	// or the capture-frame top, or the capture frames of a rule with captures.
	ptrs    bool
	rec     bool   // the rule is on a cycle (state.Rule.Rec): the frame enters the depth
	novalue bool   // the rule's value is nil (state.Rule.Novalue): its finish is inline
	why     string // why the rule's calls are generic, for the tests
}

// sbody is a Flow body of an S4 program: its entry, the words of its window (the body's word
// registers and then the saved words of a frame that runs it), and its slots in the typed banks.
type sbody struct {
	entry int32
	end   int32 // one past the body's last instruction
	words int32 // the body's own word slots: the saved words start here
	nw    int32 // the whole window: words and saved words
	tuses []bankUse
	tmask uint16
	rule  int32 // the rule whose body it is, or -1 for a line, a skip or a stream body
	xf    *xflow
}

// s4prog is a program of the S4 engine: the instructions of every body of the module, one after
// the other, the decoded instructions they were lowered from at the same indices, and the rules
// and bodies.
type s4prog struct {
	vm     *Program
	code   []sins
	xs     []xins
	bodyOf []int32 // by pc, the body it belongs to
	rules  []srule
	bodies []sbody
	// flows and lines hold the body of each rule's Flow body and of each line and skip
	// (Program.flows, Program.lines), or -1.
	flows []int32
	lines []int32
	// literal facts by string index: the literal holds U+FFFD (state.Parser.LiteralHasReplacement).
	litRepl []bool
	// mut holds the code mutants of the program (s4Mutant...), which only the tests set (S4Mutant).
	mut uint8
}

// The code mutants of the engine: each leaves out one step of the frame protocol in code, where
// the mutants of the call kinds and save sets leave out a step by the facts the loader computes.
// The test of each sits on a path that only some calls take (a failure, a rule on a cycle), but for
// s4MutantDropOkMissing, whose test of a byte every call that succeeds runs.
const (
	s4MutantKeepPos       uint8 = 1 << iota // a failed call leaves the position where its body failed
	s4MutantDepthLeave                      // a frame of a rule on a cycle enters the depth and never leaves it
	s4MutantDropOkMissing                   // a call that succeeds gives back the tokens its body inserted
)

// The operations of the engine. sHost runs the decoded instruction through its slow twin from the
// outer loop: stepOp for an operation of runFlow's own loop, hostOp for the others.
const (
	sHost sop = iota
	sNop
	sConstW
	sMoveW
	sZeroW
	sEqW
	sLtW
	sLeW
	sMoveN
	sZeroN
	sMoveV
	sZeroV
	sMoveT
	sZeroT
	sMoveM
	sEqN
	sPos
	sSetPos
	sJump
	sJumpFalse
	sJumpTrue
	sNot
	sAdd
	sSub
	sMatchClass
	sAdvance
	sPeek
	sGuardJump
	sGuardLitJump
	sMatchLitJump
	sMatchLit
	sMark
	sReset
	sMarkPos
	sExpect
	sStep
	sRecLen
	sRestore
	sScanClass
	sReturn
	sReturnOk
	sReturnFail
	sCall
	// The fused operations of arm 2: each runs the instructions of its run (s4Fusions) from the
	// one it is at, which keep their own operations for the jumps that reach them, with one
	// dispatch (fuse).
	sZeroNReturnOk
	sPosMarkPosEqWJumpFalse
	sPosMarkPos
	sPosConstW
	sPosCall
	sMarkCall
	sResetCall
	sMarkMatchLitJump
	sMatchClassAdvance
	sLtWJumpFalse
	sLtWJumpTrue
	sPosRecLen
	sConstWAdd
	sMarkGuardLitJump
	sPeekGuardJump
	sEqWJumpFalse
	sEqWJumpTrue
	// sScanAtEnd runs the decoded opScanAtEnd, a SCANCLASSAT and the SCANENDAT after it, in the loop;
	// only the walk of its site at the hot span and the end of a hot run reach the parser's state.
	sScanAtEnd
	// The host operations that arm 2 runs in the loop, on the frame's windows and the loop's
	// position (s4InLoop): none of them charges units or checks the counter.
	sSetCapture
	sPushKid
	sNewTerminal
	sText
	sRunHot
	sRunWalked
	numSops
)

// opClass classifies every operation of a decoded instruction: an operation that the inner loop
// runs (opFast, with the engine operation it is lowered to), one that the outer loop runs through
// its slow twin (opHost), or one that no body of a module has (opNone, which the loader refuses).
// Later streams move operations from opHost to opFast with one line each.
type opKind uint8

const (
	opNone opKind = iota
	opHostK
	opFastK
)

type opEntry struct {
	kind opKind
	op   sop
}

var opClass = func() (t [256]opEntry) {
	host := func(ops ...bytecode.FlowOp) {
		for _, o := range ops {
			t[o] = opEntry{kind: opHostK, op: sHost}
		}
	}
	fast := func(o bytecode.FlowOp, s sop) { t[o] = opEntry{kind: opFastK, op: s} }
	// Every operation of the Flow IR runs through its slow twin, unless a line below runs it in
	// the inner loop.
	for o := range bytecode.FlowOp(0x80) {
		if _, ok := o.Shape(); ok {
			host(o)
		}
	}
	host(opConstW, opNop, opTrap, opMoveW, opMoveN, opMoveV, opMoveT, opMoveM, opMoveX, opMoveE,
		opMoveF, opMoveY, opMoveU, opZeroW, opZeroN, opZeroV, opZeroT, opZeroM, opZeroX, opZeroE,
		opZeroF, opZeroY, opZeroU, opEqW, opEqN, opEqT, opEqF, opEqY, opEqU, opLtW, opLeW)
	t[opArgs] = opEntry{kind: opHostK, op: sNop} // never run: the instruction before it reads it
	// Moves, constants and comparisons of words and of the common typed registers.
	fast(opConstW, sConstW)
	fast(opNop, sNop)
	fast(opMoveW, sMoveW)
	fast(opZeroW, sZeroW)
	fast(opEqW, sEqW)
	fast(opLtW, sLtW)
	fast(opLeW, sLeW)
	fast(opMoveN, sMoveN)
	fast(opZeroN, sZeroN)
	fast(opMoveV, sMoveV)
	fast(opZeroV, sZeroV)
	fast(opMoveT, sMoveT)
	fast(opZeroT, sZeroT)
	fast(opMoveM, sMoveM)
	fast(opEqN, sEqN)
	fast(bytecode.FlowNot, sNot)
	fast(bytecode.FlowAdd, sAdd)
	fast(bytecode.FlowSub, sSub)
	// Position, control and the terminals.
	fast(bytecode.FlowPos, sPos)
	fast(bytecode.FlowSetPos, sSetPos)
	fast(bytecode.FlowJump, sJump)
	fast(bytecode.FlowJumpFalse, sJumpFalse)
	fast(bytecode.FlowJumpTrue, sJumpTrue)
	fast(bytecode.FlowMatchClass, sMatchClass)
	fast(bytecode.FlowAdvance, sAdvance)
	fast(bytecode.FlowPeek, sPeek)
	fast(bytecode.FlowGuardJump, sGuardJump)
	fast(bytecode.FlowGuardLitJump, sGuardLitJump)
	fast(bytecode.FlowMatchLitJump, sMatchLitJump)
	fast(bytecode.FlowMatchLit, sMatchLit)
	fast(bytecode.FlowMark, sMark)
	fast(bytecode.FlowReset, sReset)
	fast(bytecode.FlowMarkPos, sMarkPos)
	fast(bytecode.FlowExpect, sExpect)
	fast(bytecode.FlowStep, sStep)
	fast(bytecode.FlowRecLen, sRecLen)
	fast(bytecode.FlowRestore, sRestore)
	fast(bytecode.FlowScanClass, sScanClass)
	fast(bytecode.FlowScanClassCount, sScanClass)
	// Returns and calls.
	fast(bytecode.FlowReturn, sReturn)
	fast(bytecode.FlowReturnOk, sReturnOk)
	fast(bytecode.FlowReturnFail, sReturnFail)
	fast(bytecode.FlowCall, sCall)
	fast(bytecode.FlowCallJump, sCall)
	fast(bytecode.FlowCallIf, sCall)
	fast(bytecode.FlowCallJumpIf, sCall)
	return t
}()

// s4Slow reports whether the parse p is slow for the engine's frames (design record 093, Call
// Kinds): it reads a Document, takes a trace or a profile, or inserts missing tokens. The call
// kinds with kFastParse then run through the generic protocol.
func s4Slow(p *state.Parser) bool { return p.MemoAll || p.Tr != nil || p.Missing != nil }
