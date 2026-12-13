package state

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The exports of the internal test helpers to the tests of package state_test, which compile action expressions
// with the compiler side (actionlower) that imports this package.
var (
	Element           = element
	EngineMemberCanon = engineMemberCanon
)

// InternBytes and PresentWide export internBytes and presentWide to TestContextPresentMemory.
const (
	InternBytes = internBytes
	PresentWide = presentWide
)

// NamePresent names twice, as a call in a context does, the present set of a context of a growth
// of each of the leaders at one position, and returns the set and the memory used after each time.
func NamePresent(leaders []*program.Rule) (sets, mem [2]uint64) {
	p := &Parser{}
	for _, r := range leaders {
		p.gamma = append(p.gamma, growRec{key: MemoKey{Rule: r.ID}, num: int32(program.GrowthNumber(r.LeaderIndex, r.CycleLeaders, 0)), cycle: int32(r.Cycle)})
	}
	for i := range sets {
		sets[i], mem[i] = p.present(0), p.MemUsed
	}
	return sets, mem
}

// ShiftResult exports shiftResult to the checkpoint tests of the work of a Document, with the shift
// of the entry, which the edits set.
func ShiftResult(p *Parser, e *MemoEntry, shift int32) {
	e.ext(nil).shift = shift
	p.shiftResult(e)
}

// EntryShift returns the shift that edits left on e, which shiftResult places.
func EntryShift(e *MemoEntry) int32 { return e.shift() }

// The dependency-memo mutants of Tuning.MemoMut and the skip-record mutants of Tuning.SkipMut that
// only the tests of package state_test set.
const (
	CtxIgnoreSeeds      = ctxMutIgnoreSeeds
	CtxIgnoreObs        = ctxMutIgnoreObs
	CtxJumpAnySeed      = ctxMutJumpAnySeed
	CtxStaleReplay      = ctxMutStaleReplay
	CtxNoReplayObs      = ctxMutNoReplayObs
	CtxCapDeps          = ctxMutCapDeps
	CtxConstWide        = ctxMutConstWide
	CtxNoStepMemo       = ctxMutNoStepMemo
	CtxNoJumpReplayDeps = ctxMutNoJumpReplayDeps
	CtxNoJumpMergeExp   = ctxMutNoJumpMergeExp
	CtxNoStepReplayDeps = ctxMutNoStepReplayDeps
	CtxNoStepMergeExp   = ctxMutNoStepMergeExp
	CtxNoJumpSeedRead   = ctxMutNoJumpSeedRead
	CtxNoStepSeedRead   = ctxMutNoStepSeedRead
	CtxOutcomeRanges    = ctxMutOutcomeRanges
	CtxNoHull           = ctxMutNoHull
	CtxNoCompareTouch   = ctxMutNoCompareTouch
)

const (
	SkipEarlyStore = skipEarlyStore
	SkipIgnoreEnv  = skipIgnoreEnv
	SkipKeepEnv    = skipKeepEnv
	SkipAnyList    = skipAnyList
	SkipScanKeys   = skipScanKeys
)

// TraceExpectations returns the expectations of the farthest failure that the exit event e, the one
// the trace function is handling, records.
func TraceExpectations(e TraceEvent) []ExpID {
	if t, ok := e.Source().(*Tracer); ok && e.Kind == TraceExit {
		return t.exp
	}
	return nil
}

// LoadAction makes the ActionProgram of one action code x, as LoadActions does for several. It checks
// that every operand is in range for its kind and that the code ends with a return or a jump.
func LoadAction(x *bytecode.Action, strs []string, vars int, types ActionTypes) (*ActionProgram, error) {
	t := new(ActionProgram)
	if err := loadAction(t, x, strs, vars, types); err != nil {
		return nil, err
	}
	return t, nil
}

// SetOld makes the elements elems, with the values vals if not nil, the old run of r, as the take of a
// record does.
func (r *RunState) SetOld(elems []RunElem, vals []*valueimpl.Node) {
	r.old = &runOld{Parts: NewRunParts(elems), List: testRunList(vals)}
}

// OldElems returns the elements of the old run of r, nil if it has none.
func (r *RunState) OldElems() []RunElem {
	if r.old == nil {
		return nil
	}
	return RunElems(r.old.Parts)
}

// RunElems returns the elements of p in order.
func RunElems(p RunParts) []RunElem {
	var out []RunElem
	for _, e := range p.All() {
		out = append(out, e)
	}
	return out
}

// RunValues returns the values of the list of the record r in order, placed at their positions.
func RunValues(p *Parser, r *RunRecord) []*valueimpl.Node { return runValues(p, r.List) }
