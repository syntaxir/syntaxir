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
func (vm *Program) hostOp(p *state.Parser, fr *flowRun, in *xins, pc int) (next int, ev hostEvent) {
	w := fr.w
	n := fr.n
	vs := fr.v
	t := fr.t
	m := fr.m
	xm := fr.x
	e := fr.e
	f := fr.f
	r := &in.r
	switch in.op {
	case opTrap:
		panic(fmt.Sprintf("internal error: vm: %v at an instruction that no path reaches", in.src.Op))
	case bytecode.FlowNot:
		*at(w, r[0]) = 1 - *at(w, r[1])
	case bytecode.FlowCut:
		*at(w, r[0]) = b2i(p.Cut)
	case bytecode.FlowSetCut:
		p.Cut = *at(w, r[0]) != 0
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
		*at(w, r[0]) = b2i(vm.guardFails(p, in.x[0], in.k, rune(*at(w, r[1])), *at(w, r[2]) != 0))
	case bytecode.FlowGuardLit:
		*at(w, r[0]) = b2i(litGuardFails(p, in.x[0], in.flag, in.k))
	case bytecode.FlowTriviaGuard:
		*at(w, r[0]) = b2i(vm.triviaSkips(p, &vm.trivia[in.k]))
	case bytecode.FlowCommit:
		if fr.committed {
			p.MarkCommitPoint()
		}
	case bytecode.FlowCommitIf:
		if fr.committed && *at(w, r[0]) != 0 {
			p.MarkCommitPoint()
		}
	case bytecode.FlowMinReached:
		*at(w, r[0]) = b2i(*at(w, r[1]) >= *at(w, r[2]))
	case bytecode.FlowMinReachedAnd:
		*at(w, r[0]) = b2i(*at(w, r[1]) != 0 && *at(w, r[2]) >= *at(w, r[3]))
	case bytecode.FlowScanHot:
		t := 0
		if fr.committed && p.ScanHot(in.k) {
			t = p.Tuning().ScanHotSpan()
		}
		*at(w, r[0]) = t
	case bytecode.FlowAnchor:
		*at(w, r[0]) = len(p.Anchors)
		if fr.committed {
			p.Anchor(*at(w, r[1]), in.k)
		}
	case bytecode.FlowUnanchor:
		if fr.committed {
			p.Unanchor(*at(w, r[0]))
		}
	case bytecode.FlowUnfresh:
		if v := *at(n, r[0]); v != nil {
			nodes.D(v).SetFresh(false)
		}
	case bytecode.FlowAdd:
		*at(w, r[0]) = *at(w, r[1]) + *at(w, r[2])
	case bytecode.FlowSub:
		*at(w, r[0]) = *at(w, r[1]) - *at(w, r[2])
	case bytecode.FlowInClass:
		*at(w, r[0]) = b2i(vm.has(p, int32(in.k), rune(*at(w, r[1]))))
	case bytecode.FlowAtAnchor:
		*at(w, r[0]) = b2i(atAnchor(p, in.k))
	case bytecode.FlowMatchLit:
		*at(w, r[1]) = b2i(vm.flowMatchLit(p, in.x[0], in.x[1], in.flag))
	case bytecode.FlowIsolate:
		*at(xm, r[0]) = p.Isolate(p.Pos)
	case bytecode.FlowUnisolate:
		*at(w, r[0]), *at(e, r[1]) = p.Unisolate(*at(xm, r[2]))
	case bytecode.FlowMergeExpected:
		p.MergeExpected(*at(w, r[0]), *at(e, r[1]))
	case bytecode.FlowMergeRenamed:
		p.MergeExpected(*at(w, r[0]), state.RenamedExpected(p, *at(e, r[1]), state.ExpID(in.x[0])))
	case bytecode.FlowTextValue:
		*at(n, r[0]) = p.TextValue(vm.rules[in.k], *at(w, r[1]))
	case bytecode.FlowSpread:
		t, d := valueimpl.Follow(*at(n, r[2]), 0)
		*at(vs, r[0]) = nodes.D(t).AppendElemsAt(*at(vs, r[1]), d, p.Shift)
	case bytecode.FlowLiteralText:
		*at(t, r[0]) = p.LiteralText(*at(w, r[1]), vm.literals[in.k])
	case bytecode.FlowStr:
		// A string constant keeps its bytes: it is no matching text (nodes.LiteralValue).
		*at(t, r[0]) = vm.m.Strings[in.k]
	case bytecode.FlowDropKids:
		p.TruncateKids(*at(w, r[0]))
	case bytecode.FlowShapeSingle:
		x := &vm.shapes[in.k]
		v, start := *at(n, r[2]), *at(w, r[3])
		switch x.Mode {
		case int(program.SinglePass):
			e, ok := flowShaper(x).OneFlat(v)
			if !ok {
				e = flowShaper(x).One(v, p.Shift)
			}
			*at(n, r[0]), *at(w, r[1]) = e, 1
		case int(program.SingleTuple):
			*at(n, r[0]), *at(w, r[1]) = flowShapeTuple(p, x, v, start), 1
		default:
			*at(n, r[0]), *at(w, r[1]) = nil, 0
		}
	case bytecode.FlowScopeValue:
		x := &vm.shapes[in.k]
		v, start := *at(n, r[1]), *at(w, r[2])
		if x.Tuple {
			*at(n, r[0]) = flowShapeTuple(p, x, v, start)
		} else {
			e, ok := flowShaper(x).OneFlat(v)
			if !ok {
				e = flowShaper(x).One(v, p.Shift)
			}
			*at(n, r[0]) = e
		}
	case bytecode.FlowMarkPos:
		*at(w, r[0]) = (*at(m, r[1])).Pos
	case bytecode.FlowAttachFrame:
		sc, fv := vm.scopeOf[in.k], *at(f, r[3])
		if len(sc.Names) != len(fv.Vals) {
			p.Fail("vm: a scope of %d names attached from a frame of %d slots", len(sc.Names), len(fv.Vals))
		}
		*at(n, r[0]) = p.AttachCaptures(*at(n, r[1]), sc, fv, *at(w, r[2]), p.Pos)
	case bytecode.FlowShapeCapture:
		// As the Go library's ShapeCapture: ShapeSingle, or the unit node of the range, which
		// charges a unit for the value (spec/runtime/parsing.md#cost).
		x := &vm.shapes[in.k]
		v, start := *at(n, r[1]), *at(w, r[2])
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
		*at(n, r[0]) = v
	case bytecode.FlowRunBegin:
		if in.flag {
			p.SkipBeginList(int(in.x[0]), in.k != 0)
		} else {
			p.SkipBegin(int(in.x[0]), in.k != 0)
		}
	case bytecode.FlowSkipVisit:
		p.SkipVisit()
	case bytecode.FlowSkipHit:
		*at(w, r[0]) = b2i(p.SkipHit())
	case bytecode.FlowSkipValue:
		p.SkipValue(*at(n, r[0]))
	case bytecode.FlowSkipEnd:
		p.SkipEndDrop()
	case bytecode.FlowSkipKids:
		*at(vs, r[0]) = p.SkipKids()
	case bytecode.FlowScanReach:
		*at(w, r[0]) = p.ScanReach(in.k, *at(w, r[1]), *at(w, r[2]))
	case bytecode.FlowScanEnd:
		p.ScanEnd(in.k, *at(w, r[0]), *at(w, r[1]))
	case bytecode.FlowScanReachAt:
		c := *at(w, r[2])
		if c == p.Tuning().ScanHotSpan() {
			c = p.ScanReach(in.k, *at(w, r[1]), c)
		}
		*at(w, r[0]) = c
	case bytecode.FlowScanEndAt:
		if c := *at(w, r[1]); c >= p.Tuning().ScanHotSpan() {
			p.ScanEnd(in.k, *at(w, r[0]), c)
		}
	case bytecode.FlowScanKids:
		*at(vs, r[0]) = p.ScanKids(in.k, *at(w, r[1]), *at(w, r[2]), *at(w, r[3]))
	case bytecode.FlowPred:
		// Evaluates the predicate's action expression in the current frame.
		*at(w, r[0]) = b2i(vm.predicate(p, in.k))
	case bytecode.FlowBind:
		// Evaluates the bound action expression in the current frame.
		*at(w, r[0]) = b2i(vm.bind(p, int(in.x[0]), int(in.x[1])))
	case bytecode.FlowKeep:
		// Keeps the expectations of a failed recovery body beyond their scope.
		*at(e, r[0]) = p.Keep(*at(e, r[1]))
	case bytecode.FlowMakeError:
		*at(fr.y, r[0]) = p.RecoveryError(*at(w, r[1]), *at(e, r[2]))
	case bytecode.FlowAppendError:
		p.PushRecovered(*at(fr.y, r[0]))
	case bytecode.FlowNewErrorNode:
		*at(n, r[0]) = errorNode(p, *at(w, r[1]), *at(fr.y, r[2]))
	case bytecode.FlowRecLen:
		*at(w, r[0]) = len(p.Recovered)
	case bytecode.FlowInserting:
		*at(w, r[0]) = b2i(p.Inserting())
	case bytecode.FlowInsertMissing:
		se, ok := p.InsertMissingAt(int(in.x[0]), *at(w, r[2]), *at(e, r[3]))
		*at(fr.y, r[0]), *at(w, r[1]) = se, b2i(ok)
	case bytecode.FlowMissingActivation:
		*at(w, r[0]) = p.MissingActivation()
	case bytecode.FlowNewMissingNode:
		*at(n, r[0]) = p.MissingNode(*at(w, r[1]), vm.m.Strings[in.x[1]], *at(fr.y, r[2]))
	case bytecode.FlowMissingScope:
		*at(w, r[0]) = int(p.EnterMissingScope(state.ExpID(in.x[0])))
	case bytecode.FlowMissingScopeEnd:
		p.LeaveMissingScope(state.ExpID(*at(w, r[0])))
	case bytecode.FlowMissingLen:
		*at(w, r[0]) = p.MissingLen
	case bytecode.FlowResetMissing:
		p.ResetMissing(*at(w, r[0]))
	case bytecode.FlowStreamOn:
		rule := vm.rules[in.k]
		*at(w, r[0]) = b2i(p.StreamsIn(rule.ID, rule.Rec))
	case bytecode.FlowStreamStart:
		// Begins the capture frames and the chunks of a #stream repetition.
		p.MarkStreamFrames()
		if state.StreamPrefixIsolation {
			p.StartStreamChunks()
		}
	case bytecode.FlowEmitStream:
		p.EmitStream(*at(n, r[0]), p.Pos)
	case bytecode.FlowResumeOn:
		*at(w, r[0]) = b2i(p.Runs != nil && p.Silent == 0)
	case bytecode.FlowResumeStart:
		// A run lives until its repetition ends, which may be after nested calls that start runs
		// of their own, so each has its own state.
		run := &state.RunState{}
		s := &vm.resumes[in.k]
		p.RunStart(run, s.Site, s.Min, s.Max, s.Shiftable)
		*at(fr.u, r[0]) = run
	case bytecode.FlowResumeMore:
		*at(w, r[0]) = b2i(p.RunMore(*at(fr.u, r[1])))
	case bytecode.FlowResumeNext:
		v, ok := p.RunNext(*at(fr.u, r[2]))
		*at(n, r[0]), *at(w, r[1]) = v, b2i(ok)
	case bytecode.FlowResumeBegin:
		p.RunBegin(*at(fr.u, r[0]))
	case bytecode.FlowResumeEnd:
		p.RunEnd(*at(fr.u, r[0]), *at(w, r[1]) != 0, *at(n, r[2]))
	case bytecode.FlowResumeFinish:
		p.RunFinish(*at(fr.u, r[0]))
	default:
		panic(fmt.Sprintf("internal error: vm: flow operation %d", in.op))
	}
	return pc, hostNext
}
