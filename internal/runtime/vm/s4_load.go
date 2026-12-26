package vm

import (
	"fmt"
	"math"
	"slices"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// s4Refusal is why the loader refuses a module: the operation or the fact it cannot serve.
type s4Refusal struct {
	Rule   string // the rule, line or skip whose body has it, or "" for the module
	Reason string
}

func (r s4Refusal) Error() string {
	if r.Rule == "" {
		return "s4: " + r.Reason
	}
	return fmt.Sprintf("s4: %s: %s", r.Rule, r.Reason)
}

// s4Load lowers the decoded bodies of vm to an S4 program: every rule body, every stream body and
// every line and skip of the Operators Rules, with the call kinds and save sets of the rules. It
// returns the refusal instead when some body has an operation or a fact the engine does not serve,
// and the module then runs on the recursive driver.
func s4Load(vm *Program) (*s4prog, error) {
	s := &s4prog{vm: vm, rules: make([]srule, len(vm.rules)), flows: make([]int32, len(vm.rules)), lines: make([]int32, len(vm.lines))}
	streams := make([]int32, len(vm.rules))
	for i := range vm.rules {
		s.flows[i], streams[i] = -1, -1
	}
	for i, xf := range vm.flows {
		if xf != nil {
			b, err := s.lower(xf, int32(i), vm.rules[i].Name)
			if err != nil {
				return nil, err
			}
			s.flows[i] = b
		}
	}
	for i, xf := range vm.streams {
		if xf != nil {
			b, err := s.lower(xf, -1, vm.rules[i].Name+" (stream)")
			if err != nil {
				return nil, err
			}
			streams[i] = b
		}
	}
	for i, xf := range vm.lines {
		b, err := s.lower(xf, -1, fmt.Sprintf("line %d", i))
		if err != nil {
			return nil, err
		}
		s.lines[i] = b
	}
	if len(s.code) > math.MaxInt32/2 {
		return nil, s4Refusal{Reason: "the program is too large"}
	}
	s.litRepl = make([]bool, len(vm.runes))
	for i, rs := range vm.runes {
		for _, r := range rs {
			if r == 0xFFFD {
				s.litRepl[i] = true
			}
		}
	}
	s.summarize(streams)
	s.callKinds()
	return s, nil
}

// lower appends the S4 code of the decoded body xf, of the rule rule (-1 for a line, a skip or a
// stream body), and returns the index of the body.
func (s *s4prog) lower(xf *xflow, rule int32, name string) (int32, error) {
	base := int32(len(s.code))
	b := sbody{entry: base, rule: rule, xf: xf}
	for _, u := range xf.uses {
		if u.bank == bankWord {
			b.words = int32(u.n)
		} else {
			b.tuses = append(b.tuses, u)
			b.tmask |= 1 << u.bank
		}
	}
	b.nw = b.words
	id := int32(len(s.bodies))
	reads := s4Reads(xf.src)
	// targeted holds, by decoded instruction, whether a jump of the body reaches it.
	targeted := make([]bool, len(xf.code)+1)
	for i := range xf.code {
		if x := &xf.code[i]; x.src != nil {
			if sh, ok := x.src.Op.Shape(); ok && sh.Target && x.op != opArgs {
				targeted[x.target] = true
			}
		}
	}
	for i := range xf.code {
		x := xf.code[i]
		decoded := x.op
		x.op = baseOp(x.op)
		e := opClass[x.op]
		if e.kind == opNone {
			return 0, s4Refusal{Rule: name, Reason: fmt.Sprintf("operation %v", x.op)}
		}
		if s, ok := x.src.Op.Shape(); ok && s.Target && x.op == x.src.Op {
			x.target += base
		}
		in := sins{op: e.op, fail: base + int32(i) + 1}
		if e.kind == opFastK {
			if !lowerFast(&in, &x, base) {
				in.op = sHost
			} else if s4Arm2 {
				s4Dsts(&in, &x, reads)
			}
		}
		if so, ok := s4InLoop[x.op]; s4Arm2 && ok && e.kind == opHostK && decoded == x.op {
			in.op = so
		}
		if s4Arm2 && decoded == opScanAtEnd {
			// The loop runs both instructions of the run as one, from the operands of each; the
			// SCANENDAT keeps its own operation for a jump that reaches it.
			x.op, in.op = decoded, sScanAtEnd
		}
		s.code = append(s.code, in)
		s.xs = append(s.xs, x)
		s.bodyOf = append(s.bodyOf, id)
	}
	if s4Arm2 {
		s.fuse(xf, base, reads, targeted)
	}
	b.end = int32(len(s.code))
	s.bodies = append(s.bodies, b)
	return id, nil
}

// s4Fusion is a fused operation of the engine: the decoded fused operation, the engine operations
// of the instructions of its run, and the fused engine operation.
type s4Fusion struct {
	op    bytecode.FlowOp
	run   []sop
	fused sop
}

// s4Fusions are the fused operations of arm 2, one for each run of the decoder's fusions whose
// instructions all run in the inner loop. ScanAtEnd has none: both of its instructions leave the
// loop, and the outer loop runs them as one (s4prog.slowOp).
var s4Fusions = []s4Fusion{
	{opZeroNReturnOk, []sop{sZeroN, sReturnOk}, sZeroNReturnOk},
	{opPosMarkPosEqWJumpFalse, []sop{sPos, sMarkPos, sEqW, sJumpFalse}, sPosMarkPosEqWJumpFalse},
	{opPosMarkPos, []sop{sPos, sMarkPos}, sPosMarkPos},
	{opPosConstW, []sop{sPos, sConstW}, sPosConstW},
	{opPosCallJump, []sop{sPos, sCall}, sPosCall},
	{opMarkCallJump, []sop{sMark, sCall}, sMarkCall},
	{opResetCallJump, []sop{sReset, sCall}, sResetCall},
	{opMarkMatchLitJump, []sop{sMark, sMatchLitJump}, sMarkMatchLitJump},
	{opMatchClassAdvance, []sop{sMatchClass, sAdvance}, sMatchClassAdvance},
	{opLtWJumpFalse, []sop{sLtW, sJumpFalse}, sLtWJumpFalse},
	{opLtWJumpTrue, []sop{sLtW, sJumpTrue}, sLtWJumpTrue},
	{opPosRecLen, []sop{sPos, sRecLen}, sPosRecLen},
	{opConstWAdd, []sop{sConstW, sAdd}, sConstWAdd},
	{opMarkGuardLitJump, []sop{sMark, sGuardLitJump}, sMarkGuardLitJump},
	{opPeekGuardJump, []sop{sPeek, sGuardJump}, sPeekGuardJump},
	{opEqWJumpFalse, []sop{sEqW, sJumpFalse}, sEqWJumpFalse},
	{opEqWJumpTrue, []sop{sEqW, sJumpTrue}, sEqWJumpTrue},
}

// fuse gives each instruction of the body xf, lowered at base, that the decoder fused the fused
// engine operation of its run, when every instruction of the run runs in the inner loop. The other
// instructions of the run keep their own operations, for the jumps that reach them. A fused
// MATCHCLASS passes its size to its ADVANCE in a local where s4SizeToAdvance allows it, and then
// writes no register.
func (s *s4prog) fuse(xf *xflow, base int32, reads []int, targeted []bool) {
next:
	for i := range xf.code {
		for _, f := range s4Fusions {
			if xf.code[i].op != f.op || i+len(f.run) > len(xf.code) {
				continue
			}
			for k, op := range f.run {
				if s.code[base+int32(i+k)].op != op {
					continue next
				}
			}
			in := &s.code[base+int32(i)]
			in.op = f.fused
			if f.fused == sMatchClassAdvance && s4SizeToAdvance(xf, i, in.fl, reads, targeted) {
				in.fl = 0
			}
			continue next
		}
	}
}

// rewriteFused rewrites the fused instructions of s as Program.rewriteFused rewrites the decoded
// ones, by the kinds of the decoded fused operations: to the first instruction of the run, or to
// the trap that op returns for TrapFusion, which the outer loop runs. It counts each instruction
// it rewrites in counts and returns the functions that undo the rewrites.
func (s *s4prog) rewriteFused(kind map[bytecode.FlowOp]int, op func(kind int) (bytecode.FlowOp, bool), counts map[string]int) (undo []func()) {
	for pc := range s.code {
		in, x := &s.code[pc], &s.xs[pc]
		var k int
		var first sop
		switch {
		case x.op == opScanAtEnd:
			k, first = kind[opScanAtEnd], sHost
		default:
			i := slices.IndexFunc(s4Fusions, func(f s4Fusion) bool { return f.fused == in.op })
			if i < 0 {
				continue
			}
			k, first = kind[s4Fusions[i].op], s4Fusions[i].run[0]
		}
		to, ok := op(k)
		if !ok {
			continue
		}
		oldIn, oldX := *in, x.op
		if to == opTrap {
			in.op, x.op = sHost, opTrap
		} else {
			in.op, x.op = first, to
			if oldIn.op == sMatchClassAdvance {
				// The fused instruction may pass the size to the ADVANCE in a local and write no
				// register (fuse); the MATCHCLASS alone writes every destination, as the head of a
				// decoded fused run does (s4LiveDsts).
				in.fl = 0xFF
			}
		}
		counts[fusions[k].name]++
		undo = append(undo, func() { *in, x.op = oldIn, oldX })
	}
	return undo
}

// dropUsedBanks removes the last bank of the uses of every rule body of s, as Program.DropUsedBanks
// removes it from the decoded body the S4 body was lowered from, and returns the functions that undo
// it: the bank's last typed use, so that the body's frames have no window in it and their first
// access faults (push), or the body's own word slots when it uses no typed bank. With maskOnly it
// removes a typed bank from the mask alone, which the engine does not read.
func (s *s4prog) dropUsedBanks(maskOnly bool) (undo []func()) {
	for i := range s.bodies {
		b := &s.bodies[i]
		if b.rule < 0 || b.xf != s.vm.flows[b.rule] || len(b.tuses) == 0 && b.words == 0 {
			continue
		}
		old := *b
		undo = append(undo, func() { *b = old })
		if n := len(b.tuses) - 1; n >= 0 {
			b.tmask &^= 1 << b.tuses[n].bank
			if !maskOnly {
				b.tuses = b.tuses[:n:n]
			}
		} else if !maskOnly {
			b.nw -= b.words
			b.words = 0
		}
	}
	return undo
}

// baseOp returns the operation of the first instruction of the run that the fused operation op
// covers, or op itself: the engine runs each instruction of a fused run with its own operation,
// which the decoder leaves in place after the first (fuse).
// s4InLoop holds the host operations that arm 2 runs in the inner loop, as their slow twins run
// them, with the position written to the parser for the ones that read it.
var s4InLoop = map[bytecode.FlowOp]sop{
	bytecode.FlowSetCapture:  sSetCapture,
	bytecode.FlowPushKid:     sPushKid,
	bytecode.FlowNewTerminal: sNewTerminal,
	bytecode.FlowText:        sText,
	bytecode.FlowRunHot:      sRunHot,
	bytecode.FlowRunWalked:   sRunWalked,
}

func baseOp(op bytecode.FlowOp) bytecode.FlowOp {
	for _, f := range fusions {
		if f.op == op {
			return f.ops[0]
		}
	}
	return op
}

// lowerFast sets the operands of the engine instruction in lowered from the decoded instruction x
// of a body that starts at base, and reports whether the fast form serves x; the instruction runs
// through its slow twin otherwise.
func lowerFast(in *sins, x *xins, base int32) bool {
	small := func(v int32) bool { return v >= 0 && v <= math.MaxUint16 }
	switch in.op {
	case sConstW:
		if !small(x.r[0]) || int64(x.k) != int64(int32(x.k)) {
			return false
		}
		in.a, in.x = uint16(x.r[0]), int32(x.k)
	case sMoveW, sMoveN, sMoveV, sMoveT, sMoveM, sNot:
		if !small(x.r[0]) {
			return false
		}
		in.a, in.x = uint16(x.r[0]), x.r[1]
	case sZeroW, sZeroN, sZeroV, sZeroT, sPos, sSetPos, sAdvance, sRecLen:
		if !small(x.r[0]) {
			return false
		}
		in.a = uint16(x.r[0])
	case sJump:
		in.fail = x.target
	case sJumpFalse, sJumpTrue:
		if !small(x.r[0]) {
			return false
		}
		in.a, in.fail = uint16(x.r[0]), x.target
	case sMatchClass, sGuardJump:
		if !small(x.x[0]) {
			return false
		}
		in.a, in.x, in.fail = uint16(x.x[0]), x.x[1], x.target
	case sGuardLitJump:
		in.x, in.fail = x.x[1], x.target
	case sMatchLitJump:
		in.x, in.fail = x.x[0], x.target
	case sMatchLit:
		in.x = x.x[0]
	case sExpect:
		in.x = x.x[0]
	case sScanClass:
		if !small(x.x[0]) {
			return false
		}
		in.a, in.x = uint16(x.x[0]), x.x[1]
	case sCall:
		in.x = x.x[0]
		if x.op == bytecode.FlowCallJump || x.op == bytecode.FlowCallJumpIf {
			in.fail = x.target
		}
	}
	return true
}

// opEffects returns the save-set rows that the operation op of a body can change by itself
// (design record 093, Save sets): the rows of the states it writes beyond what it restores.
func opEffects(op bytecode.FlowOp) saveSet {
	switch op {
	case bytecode.FlowAppendError, bytecode.FlowRestore, bytecode.FlowMakeError:
		return svRec
	case bytecode.FlowInsertMissing:
		return svRec | svMissing
	case bytecode.FlowResetMissing, bytecode.FlowMissingScope, bytecode.FlowMissingScopeEnd, bytecode.FlowNewMissingNode:
		return svMissing
	case bytecode.FlowSetCapture:
		return svTrail
	case bytecode.FlowBind:
		return svEnv
	case bytecode.FlowCut, bytecode.FlowSetCut:
		return svCut
	case bytecode.FlowNewFrame:
		return svFrameTop
	case bytecode.FlowSetFrame, bytecode.FlowClearVals, bytecode.FlowFrame, bytecode.FlowFrameVal, bytecode.FlowAttachFrame:
		return svFrame
	case bytecode.FlowStreamStart, bytecode.FlowEmitStream:
		return svUnknown
	}
	return 0
}

// The rows of a summary that a call passes up to its caller: a state that a callee's frame does
// not restore on success. The others are restored by the callee's own frame or protocol, so only
// the rule's own operations set them.
const svTransitive = svRec | svMissing | svTrail | svEnv | svUnknown

// summarize computes the save set of every rule as the least fixpoint over the call graph of the
// module (design record 093, Save sets): the rows of its own operations, of its Operators Rule's
// lines and skip, and the transitive rows of every rule it calls.
func (s *s4prog) summarize(streams []int32) {
	vm := s.vm
	n := len(vm.rules)
	own := make([]saveSet, n)
	calls := make([][]int32, n)
	bodyFacts := func(b int32, r int) {
		bd := &s.bodies[b]
		for pc := bd.entry; pc < bd.end; pc++ {
			x := &s.xs[pc]
			own[r] |= opEffects(x.op)
			if x.op.Calls() {
				calls[r] = append(calls[r], x.x[0])
			}
		}
	}
	for i, r := range vm.rules {
		if b := s.flows[i]; b >= 0 {
			bodyFacts(b, i)
		}
		if b := streams[i]; b >= 0 {
			bodyFacts(b, i)
			own[i] |= svUnknown
		}
		if pr := r.OperatorsRule; pr != nil {
			// Lines open capture frames and read the cut flag, and give back their frames with the
			// rule's own call.
			own[i] |= svFrameTop | svCut
			lines := func(l *state.OperatorsRuleLine) { bodyFacts(s.lines[l.Entry], i) }
			for _, l := range pr.Operands {
				lines(l)
			}
			for _, o := range pr.Prefix {
				lines(o.Line)
			}
			for _, o := range pr.Led {
				lines(o.Line)
			}
			if pr.SkipEntry >= 0 {
				bodyFacts(s.lines[pr.SkipEntry], i)
			}
		}
		if len(r.Scope.Names) > 0 {
			own[i] |= svFrame | svTrail | svFrameTop
		}
		if r.Act != nil {
			own[i] |= svFrameTop
		}
		if r.Rec {
			own[i] |= svDepth
		}
	}
	sum := make([]saveSet, n)
	copy(sum, own)
	for changed := true; changed; {
		changed = false
		for i := range n {
			v := sum[i]
			for _, c := range calls[i] {
				v |= sum[c] & svTransitive
			}
			if v != sum[i] {
				sum[i], changed = v, true
			}
		}
	}
	for i := range n {
		s.rules[i].save = sum[i]
	}
}

// callKinds gives each rule its call kind and lays out its frame's saved words.
func (s *s4prog) callKinds() {
	vm := s.vm
	for i, r := range vm.rules {
		sr := &s.rules[i]
		// The finish of a rule with captures takes its capture frame, whatever its value.
		sr.body, sr.rec, sr.novalue = s.flows[i], r.Rec, r.Novalue && len(r.Scope.Names) == 0
		for k := range sr.slots {
			sr.slots[k] = -1
		}
		switch {
		case sr.body < 0:
			sr.kind, sr.why = kindGeneric, "operators rule"
		case vm.streams[i] != nil:
			sr.kind, sr.why = kindGeneric, "stream body"
		case sr.save&svUnknown != 0:
			sr.kind, sr.why = kindGeneric, "stream operations"
		case sr.save&svFrame != 0 && len(r.Scope.Names) == 0:
			sr.kind, sr.why = kindGeneric, "frame operations"
		case vm.direct[i] && len(r.Scope.Names) > 0:
			sr.kind, sr.why = kindGeneric, "plain with captures"
		case r.Leader:
			sr.kind, sr.why = kindGeneric, "leader"
		case vm.direct[i]:
			sr.kind = kindPlain
		case vm.step[i]:
			sr.kind = kindStep
		case r.Memo && !r.Transient && len(r.VarSlots) > 0 && S4Mutant != "no-charge-key":
			// The mutant no-charge-key makes such a rule a frame, which the check below refuses.
			sr.kind, sr.why = kindGeneric, "memo key"
		case r.Memo && !r.Transient && r.Seen < 0:
			sr.kind, sr.why = kindGeneric, "memoized at once"
		case r.Memo && !r.Transient:
			sr.kind = kindFirstM
		default:
			sr.kind = kindFirst
		}
		if sr.kind&kFrame != 0 && r.Memo && !r.Transient && len(r.VarSlots) > 0 {
			// The generic call of a rule that a parse from scratch memoizes charges its key, one unit
			// for each variable the rule reads and for each byte of their strings (state.ChargeKey).
			// No frame charges a key: such a rule runs in the generic protocol ("memo key" above).
			panic(fmt.Sprintf("internal error: vm: s4: rule %s runs as a frame, but its memo key has variables", r.Name))
		}
		if sr.kind&kFrame == 0 {
			continue
		}
		if len(r.Scope.Names) > 0 {
			// A rule with captures runs its body in a capture frame of its own, as invoke runs it.
			sr.kind |= kCaps
		}
		b := &s.bodies[sr.body]
		next := b.words
		slot := func(k int) {
			sr.slots[k] = int16(next)
			next++
		}
		if sr.save&svRec != 0 {
			slot(slotRec)
		}
		if sr.save&svMissing != 0 {
			slot(slotMissing)
		}
		if sr.save&svTrail != 0 {
			slot(slotTrail)
		}
		if sr.save&svCut != 0 {
			slot(slotCut)
		}
		if next > math.MaxInt16 {
			sr.kind, sr.why = kindGeneric, "window"
			continue
		}
		b.nw = next
		sr.ptrs = sr.save&(svEnv|svFrameTop) != 0 || sr.kind&kCaps != 0
	}
	// Each call site takes the kind of its callee, but for the calls that the inlined family
	// makes otherwise (execFlow): a left call answers from the growth in progress, and a step rule
	// is a step call only at binding level 0.
	for pc := range s.code {
		in := &s.code[pc]
		if in.op != sCall {
			continue
		}
		x := &s.xs[pc]
		rule := x.x[0]
		k := s.rules[rule].kind
		switch {
		case vm.direct[rule]:
			// A plain rule is called plainly, a left call or not (execFlow).
		case x.flag && vm.inlined:
			k = kindLeft
		case k&kStepCall != 0 && x.x[1] != 0:
			k = kindGeneric
		}
		in.fl = uint8(k)
	}
}

// s4Reads returns, by register of the Flow body f, the number of the arguments of its
// instructions that read it: a destination that no instruction reads is dead, and the loader may
// drop its write.
func s4Reads(f *bytecode.Flow) []int {
	reads := make([]int, f.Regs)
	for i := range f.Code {
		for _, a := range f.Code[i].Args {
			reads[a]++
		}
	}
	return reads
}

// s4LiveDsts returns the mask of the destinations of the decoded instruction x that some
// instruction of its body reads (reads, by s4Reads), a bit for each destination in order; every
// bit when x is not the whole of its Flow instruction.
func s4LiveDsts(x *xins, reads []int) uint8 {
	if x.op != x.src.Op || len(x.src.Dst)+len(x.src.Args) > len(x.r) {
		return 0xFF
	}
	var m uint8
	for i, d := range x.src.Dst {
		if d >= 0 && reads[d] > 0 {
			m |= 1 << i
		}
	}
	return m
}

// s4Dsts sets the live destinations of the engine instruction in, lowered from the decoded
// instruction x, for the operations that skip the writes of dead destinations: in.fl for a
// terminal, which is 0 when it writes none, and in.a for a call.
func s4Dsts(in *sins, x *xins, reads []int) {
	switch live := s4LiveDsts(x, reads); in.op {
	case sMatchClass, sMatchLitJump, sMatchLit, sScanClass:
		in.fl = live
	case sCall:
		in.a = uint16(live)
	}
}

// s4SizeToAdvance reports whether the MATCHCLASS at i of the body xf, fused with the ADVANCE
// after it, may pass its size to the ADVANCE in a local: it writes no other live destination, and
// the ADVANCE, which no jump reaches, reads the size from the same slot and is its only reader.
func s4SizeToAdvance(xf *xflow, i int, live uint8, reads []int, targeted []bool) bool {
	x, a := &xf.code[i], &xf.code[i+1]
	return live == 1<<1 && !targeted[i+1] && a.op == a.src.Op && a.r[0] == x.r[1] && reads[x.src.Dst[1]] == 1
}
