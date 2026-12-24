package vm

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// hostEvent is how a run goes on after an operation that hostOp ran.
type hostEvent int

const (
	hostNext   hostEvent = iota // continue at the instruction that hostOp returns
	hostCall                    // the run suspends at a call, at flowRun.pc
	hostReturn                  // the body returned, with its result in the run
)

// hostOp runs the operation of the decoded instruction in of the run fr on the parser p: an operation
// that the interpreter's own loop (runFlow) does not run. pc is the index of the instruction after
// in, and next the one the run continues at. Each operation calls the parser's primitive that the Go
// form of the same operation calls, so that results and charges agree.
//
// A case computes a value first and then stores it through the bank read from fr at that moment,
// because the call that makes it may start a nested run: "*at(fr.n, r[0]) = call()" would take the
// destination before the call.
func (vm *Program) hostOp(p *state.Parser, fr *flowRun, in *xins, pc int) (next int, ev hostEvent) {
	r := &in.r
	switch in.op {
	case opTrap:
		panic(fmt.Sprintf("internal error: vm: %v at an instruction that no path reaches", in.src.Op))
	case bytecode.FlowNot:
		*at(fr.w, r[0]) = 1 - *at(fr.w, r[1])
	case bytecode.FlowCut:
		*at(fr.w, r[0]) = b2i(p.Cut)
	case bytecode.FlowSetCut:
		p.Cut = *at(fr.w, r[0]) != 0
	case bytecode.FlowTriviaGuardJump:
		if vm.triviaSkips(p, &vm.trivia[in.k]) {
			pc = int(in.target)
		}
	case bytecode.FlowAssertJump:
		if !atAnchor(p, int(in.x[0])) {
			p.Expect(p.Pos, state.ExpID(in.x[1]))
			pc = int(in.target)
		}
	case bytecode.FlowGuard:
		v := b2i(vm.guardFails(p, in.x[0], in.k, rune(*at(fr.w, r[1])), *at(fr.w, r[2]) != 0))
		*at(fr.w, r[0]) = v
	case bytecode.FlowGuardLit:
		v := b2i(litGuardFails(p, in.x[0], in.flag, in.k))
		*at(fr.w, r[0]) = v
	case bytecode.FlowTriviaGuard:
		v := b2i(vm.triviaSkips(p, &vm.trivia[in.k]))
		*at(fr.w, r[0]) = v
	case bytecode.FlowCommit:
		if fr.committed {
			p.MarkCommitPoint()
		}
	case bytecode.FlowCommitIf:
		if fr.committed && *at(fr.w, r[0]) != 0 {
			p.MarkCommitPoint()
		}
	case bytecode.FlowMinReached:
		*at(fr.w, r[0]) = b2i(*at(fr.w, r[1]) >= *at(fr.w, r[2]))
	case bytecode.FlowMinReachedAnd:
		*at(fr.w, r[0]) = b2i(*at(fr.w, r[1]) != 0 && *at(fr.w, r[2]) >= *at(fr.w, r[3]))
	case bytecode.FlowScanHot:
		t := 0
		if fr.committed && p.ScanHot(in.k) {
			t = p.Tuning().ScanHotSpan()
		}
		*at(fr.w, r[0]) = t
	case bytecode.FlowAnchor:
		*at(fr.w, r[0]) = len(p.Anchors)
		if fr.committed {
			p.Anchor(*at(fr.w, r[1]), in.k)
		}
	case bytecode.FlowUnanchor:
		if fr.committed {
			p.Unanchor(*at(fr.w, r[0]))
		}
	case bytecode.FlowUnfresh:
		if v := *at(fr.n, r[0]); v != nil {
			nodes.D(v).SetFresh(false)
		}
	case bytecode.FlowAdd:
		*at(fr.w, r[0]) = *at(fr.w, r[1]) + *at(fr.w, r[2])
	case bytecode.FlowSub:
		*at(fr.w, r[0]) = *at(fr.w, r[1]) - *at(fr.w, r[2])
	case bytecode.FlowInClass:
		v := b2i(vm.has(p, int32(in.k), rune(*at(fr.w, r[1]))))
		*at(fr.w, r[0]) = v
	case bytecode.FlowAtAnchor:
		v := b2i(atAnchor(p, in.k))
		*at(fr.w, r[0]) = v
	case bytecode.FlowMatchLit:
		v := b2i(vm.flowMatchLit(p, in.x[0], in.x[1], in.flag))
		*at(fr.w, r[1]) = v
	case bytecode.FlowIsolate:
		v := p.Isolate(p.Pos)
		*at(fr.x, r[0]) = v
	case bytecode.FlowUnisolate:
		a, b := p.Unisolate(*at(fr.x, r[2]))
		*at(fr.w, r[0]), *at(fr.e, r[1]) = a, b
	case bytecode.FlowMergeExpected:
		p.MergeExpected(*at(fr.w, r[0]), *at(fr.e, r[1]))
	case bytecode.FlowMergeRenamed:
		p.MergeExpected(*at(fr.w, r[0]), state.RenamedExpected(p, *at(fr.e, r[1]), state.ExpID(in.x[0])))
	case bytecode.FlowTextValue:
		v := p.TextValue(vm.rules[in.k], *at(fr.w, r[1]))
		*at(fr.n, r[0]) = v
	case bytecode.FlowSpread:
		t, d := valueimpl.Follow(*at(fr.n, r[2]), 0)
		v := nodes.D(t).AppendElemsAt(*at(fr.v, r[1]), d, p.Shift)
		*at(fr.v, r[0]) = v
	case bytecode.FlowLiteralText:
		v := p.LiteralText(*at(fr.w, r[1]), vm.literals[in.k])
		*at(fr.t, r[0]) = v
	case bytecode.FlowStr:
		// A string constant keeps its bytes: it is no matching text (nodes.LiteralValue).
		*at(fr.t, r[0]) = vm.m.Strings[in.k]
	case bytecode.FlowDropKids:
		p.TruncateKids(*at(fr.w, r[0]))
	case bytecode.FlowShapeSingle:
		x := &vm.shapes[in.k]
		v, start := *at(fr.n, r[2]), *at(fr.w, r[3])
		switch x.Mode {
		case int(program.SinglePass):
			e, ok := flowShaper(x).OneFlat(v)
			if !ok {
				e = flowShaper(x).One(v, p.Shift)
			}
			*at(fr.n, r[0]), *at(fr.w, r[1]) = e, 1
		case int(program.SingleTuple):
			v := flowShapeTuple(p, x, v, start)
			*at(fr.n, r[0]), *at(fr.w, r[1]) = v, 1
		default:
			*at(fr.n, r[0]), *at(fr.w, r[1]) = nil, 0
		}
	case bytecode.FlowScopeValue:
		x := &vm.shapes[in.k]
		v, start := *at(fr.n, r[1]), *at(fr.w, r[2])
		if x.Tuple {
			v := flowShapeTuple(p, x, v, start)
			*at(fr.n, r[0]) = v
		} else {
			e, ok := flowShaper(x).OneFlat(v)
			if !ok {
				e = flowShaper(x).One(v, p.Shift)
			}
			*at(fr.n, r[0]) = e
		}
	case bytecode.FlowMarkPos:
		*at(fr.w, r[0]) = (*at(fr.m, r[1])).Pos
	case bytecode.FlowAttachFrame:
		sc, fv := vm.scopeOf[in.k], *at(fr.f, r[3])
		if len(sc.Names) != len(fv.Vals) {
			p.Fail("vm: a scope of %d names attached from a frame of %d slots", len(sc.Names), len(fv.Vals))
		}
		v := p.AttachCaptures(*at(fr.n, r[1]), sc, fv, *at(fr.w, r[2]), p.Pos)
		*at(fr.n, r[0]) = v
	case bytecode.FlowShapeCapture:
		// As the Go library's ShapeCapture: ShapeSingle, or the unit node of the range, which
		// charges a unit for the value (spec/runtime/parsing.md#cost).
		x := &vm.shapes[in.k]
		v, start := *at(fr.n, r[1]), *at(fr.w, r[2])
		switch x.Mode {
		case int(program.SinglePass):
			if e, ok := flowShaper(x).OneFlat(v); ok {
				v = e
			} else {
				v = flowShaper(x).One(v, p.Shift)
			}
		case int(program.SingleTuple):
			v = flowShapeTuple(p, x, v, start)
		default:
			v = p.NewNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), valueimpl.FlagFresh))
		}
		*at(fr.n, r[0]) = v
	case bytecode.FlowRunBegin:
		if in.flag {
			p.SkipBeginList(int(in.x[0]), in.k != 0)
		} else {
			p.SkipBegin(int(in.x[0]), in.k != 0)
		}
	case bytecode.FlowSkipVisit:
		p.SkipVisit()
	case bytecode.FlowSkipHit:
		v := b2i(p.SkipHit())
		*at(fr.w, r[0]) = v
	case bytecode.FlowSkipValue:
		p.SkipValue(*at(fr.n, r[0]))
	case bytecode.FlowSkipEnd:
		p.SkipEndDrop()
	case bytecode.FlowSkipKids:
		v := p.SkipKids()
		*at(fr.v, r[0]) = v
	case bytecode.FlowScanReach:
		v := p.ScanReach(in.k, *at(fr.w, r[1]), *at(fr.w, r[2]))
		*at(fr.w, r[0]) = v
	case bytecode.FlowScanEnd:
		p.ScanEnd(in.k, *at(fr.w, r[0]), *at(fr.w, r[1]))
	case bytecode.FlowScanReachAt:
		c := *at(fr.w, r[2])
		if c == p.Tuning().ScanHotSpan() {
			c = p.ScanReach(in.k, *at(fr.w, r[1]), c)
		}
		*at(fr.w, r[0]) = c
	case bytecode.FlowScanEndAt:
		if c := *at(fr.w, r[1]); c >= p.Tuning().ScanHotSpan() {
			p.ScanEnd(in.k, *at(fr.w, r[0]), c)
		}
	case bytecode.FlowScanKids:
		v := p.ScanKids(in.k, *at(fr.w, r[1]), *at(fr.w, r[2]), *at(fr.w, r[3]))
		*at(fr.v, r[0]) = v
	case bytecode.FlowPred:
		// Evaluates the predicate's action expression in the current frame.
		v := b2i(vm.predicate(p, in.k))
		*at(fr.w, r[0]) = v
	case bytecode.FlowBind:
		// Evaluates the bound action expression in the current frame.
		v := b2i(vm.bind(p, int(in.x[0]), int(in.x[1])))
		*at(fr.w, r[0]) = v
	case bytecode.FlowKeep:
		// Keeps the expectations of a failed recovery body beyond their scope.
		v := p.Keep(*at(fr.e, r[1]))
		*at(fr.e, r[0]) = v
	case bytecode.FlowMakeError:
		v := p.RecoveryError(*at(fr.w, r[1]), *at(fr.e, r[2]))
		*at(fr.y, r[0]) = v
	case bytecode.FlowAppendError:
		p.PushRecovered(*at(fr.y, r[0]))
	case bytecode.FlowNewErrorNode:
		v := errorNode(p, *at(fr.w, r[1]), *at(fr.y, r[2]))
		*at(fr.n, r[0]) = v
	case bytecode.FlowRecLen:
		*at(fr.w, r[0]) = len(p.Recovered)
	case bytecode.FlowInserting:
		v := b2i(p.Inserting())
		*at(fr.w, r[0]) = v
	case bytecode.FlowInsertMissing:
		se, ok := p.InsertMissingAt(int(in.x[0]), *at(fr.w, r[2]), *at(fr.e, r[3]))
		*at(fr.y, r[0]), *at(fr.w, r[1]) = se, b2i(ok)
	case bytecode.FlowMissingActivation:
		v := p.MissingActivation()
		*at(fr.w, r[0]) = v
	case bytecode.FlowNewMissingNode:
		v := p.MissingNode(*at(fr.w, r[1]), vm.m.Strings[in.x[1]], *at(fr.y, r[2]))
		*at(fr.n, r[0]) = v
	case bytecode.FlowMissingScope:
		v := int(p.EnterMissingScope(state.ExpID(in.x[0])))
		*at(fr.w, r[0]) = v
	case bytecode.FlowMissingScopeEnd:
		p.LeaveMissingScope(state.ExpID(*at(fr.w, r[0])))
	case bytecode.FlowMissingLen:
		*at(fr.w, r[0]) = p.MissingLen
	case bytecode.FlowResetMissing:
		p.ResetMissing(*at(fr.w, r[0]))
	case bytecode.FlowStreamOn:
		rule := vm.rules[in.k]
		v := b2i(p.StreamsIn(rule.ID, rule.Rec))
		*at(fr.w, r[0]) = v
	case bytecode.FlowStreamStart:
		// Begins the capture frames and the chunks of a #stream repetition.
		p.MarkStreamFrames()
		if state.StreamPrefixIsolation {
			p.StartStreamChunks()
		}
	case bytecode.FlowEmitStream:
		p.EmitStream(*at(fr.n, r[0]), p.Pos)
	case bytecode.FlowResumeOn:
		*at(fr.w, r[0]) = b2i(p.Runs != nil && p.Silent == 0)
	case bytecode.FlowResumeStart:
		// A run lives until its repetition ends, which may be after nested calls that start runs
		// of their own, so each has its own state.
		run := &state.RunState{}
		s := &vm.resumes[in.k]
		p.RunStart(run, s.Site, s.Min, s.Max, s.Shiftable)
		*at(fr.u, r[0]) = run
	case bytecode.FlowResumeMore:
		v := b2i(p.RunMore(*at(fr.u, r[1])))
		*at(fr.w, r[0]) = v
	case bytecode.FlowResumeNext:
		v, ok := p.RunNext(*at(fr.u, r[2]))
		*at(fr.n, r[0]), *at(fr.w, r[1]) = v, b2i(ok)
	case bytecode.FlowResumeBegin:
		p.RunBegin(*at(fr.u, r[0]))
	case bytecode.FlowResumeEnd:
		p.RunEnd(*at(fr.u, r[0]), *at(fr.w, r[1]) != 0, *at(fr.n, r[2]))
	case bytecode.FlowResumeFinish:
		p.RunFinish(*at(fr.u, r[0]))
	default:
		panic(fmt.Sprintf("internal error: vm: flow operation %d", in.op))
	}
	return pc, hostNext
}
