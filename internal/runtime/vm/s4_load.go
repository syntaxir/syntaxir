package vm

import (
	"fmt"
	"math"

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
	for i := range xf.code {
		x := xf.code[i]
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
			}
		}
		s.code = append(s.code, in)
		s.xs = append(s.xs, x)
		s.bodyOf = append(s.bodyOf, id)
	}
	if s4Arm2 {
		s.fuse(xf, base)
	}
	b.end = int32(len(s.code))
	s.bodies = append(s.bodies, b)
	return id, nil
}

// s4Fusions are the fused operations of arm 2: the decoded fused operation, the engine operations
// of the instruction it is at and of the next, and the fused engine operation.
var s4Fusions = []struct {
	op          bytecode.FlowOp
	first, next sop
	fused       sop
}{
	{opMatchClassAdvance, sMatchClass, sAdvance, sMatchClassAdvance},
	{opPeekGuardJump, sPeek, sGuardJump, sPeekGuardJump},
	{opEqWJumpFalse, sEqW, sJumpFalse, sEqWJumpFalse},
	{opEqWJumpTrue, sEqW, sJumpTrue, sEqWJumpTrue},
	{opMarkMatchLitJump, sMark, sMatchLitJump, sMarkMatchLitJump},
	{opMarkGuardLitJump, sMark, sGuardLitJump, sMarkGuardLitJump},
}

// fuse gives each instruction of the body xf, lowered at base, that begins a run of s4Fusions whose
// instructions both run in the inner loop the fused operation of the run.
func (s *s4prog) fuse(xf *xflow, base int32) {
	for i := range len(xf.code) - 1 {
		for _, f := range s4Fusions {
			if xf.code[i].op == f.op && s.code[base+int32(i)].op == f.first && s.code[base+int32(i)+1].op == f.next {
				s.code[base+int32(i)].op = f.fused
			}
		}
	}
}

// baseOp returns the operation of the first instruction of the run that the fused operation op
// covers, or op itself: the engine runs each instruction of a fused run with its own operation,
// which the decoder leaves in place after the first (fuse).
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
		case r.Memo && !r.Transient && len(r.VarSlots) > 0:
			sr.kind, sr.why = kindGeneric, "memo key"
		case r.Memo && !r.Transient && r.Seen < 0:
			sr.kind, sr.why = kindGeneric, "memoized at once"
		case r.Memo && !r.Transient:
			sr.kind = kindFirstM
		default:
			sr.kind = kindFirst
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
