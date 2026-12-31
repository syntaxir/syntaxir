package state

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/bytecode"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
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

// MemoGet looks up the entry for k as a call does (memoGet), and returns it read out.
func (p *Parser) MemoGet(k MemoKey) (MemoStored, bool) {
	e := p.memoGet(k)
	if !e.found() {
		return MemoStored{}, false
	}
	return stored(e), true
}

// MemoPut stores x for k as a call does (memoStore), in a parse after x.Applied edits.
func (p *Parser) MemoPut(k MemoKey, x MemoStored) {
	if x.Applied != p.Gen {
		panic("a call stores a result of the current text")
	}
	p.memoStore(k, draftOf(k.Pos, &x.CtxResult, x.Present))
}

// Entry is an entry of the memo in its table.
type Entry = memoHit[*valueimpl.Node]

// NewEntry returns an entry at pos with the result x, of a table of its own.
func NewEntry(pos int, x CtxResult) Entry { return docEntry(pos, x, 0, 0) }

// EntryStored returns the entry e read out.
func EntryStored(e Entry) MemoStored { return stored(e) }

// ShiftResult exports shiftResult to the checkpoint tests of the work of a Document, with the shift
// of the entry, which the edits set.
func ShiftResult(p *Parser, e Entry, shift int32) {
	e.extend().shift = shift
	p.shiftResult(e)
}

// The dependency-memo mutants of Tuning.MemoMut and the skip-record mutants of Tuning.SkipMut that
// only the tests of package state_test set.
const (
	CtxIgnoreSeeds      = ctxMutIgnoreSeeds
	CtxIgnoreObs        = ctxMutIgnoreObs
	CtxJumpAnySeed      = ctxMutJumpAnySeed
	CtxStaleReplay      = ctxMutStaleReplay
	CtxNoReplayObs      = ctxMutNoReplayObs
	CtxCapDeps          = ctxMutCapDeps
	CtxNarrowOutcome    = ctxMutNarrowOutcome
	CtxConstWide        = ctxMutConstWide
	CtxNoStepMemo       = ctxMutNoStepMemo
	CtxNoJumpReplayDeps = ctxMutNoJumpReplayDeps
	CtxNoJumpMergeExp   = ctxMutNoJumpMergeExp
	CtxNoStepReplayDeps = ctxMutNoStepReplayDeps
	CtxNoStepMergeExp   = ctxMutNoStepMergeExp
	CtxNoJumpSeedRead   = ctxMutNoJumpSeedRead
	CtxNoStepSeedRead   = ctxMutNoStepSeedRead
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
	r.old = &runOld{rec: &RunRecord{Spans: &RunSpans{Parts: NewRunParts(elems), List: testRunList(vals)}}}
}

// OldElems returns the elements of the old run of r, nil if it has none.
func (r *RunState) OldElems() []RunElem {
	if r.old == nil {
		return nil
	}
	return RunElems(r.oldParts())
}

// RunElems returns the elements of p in order.
func RunElems(p RunParts) []RunElem {
	var out []RunElem
	for _, e := range p.All() {
		out = append(out, e)
	}
	return out
}

// RecordElems returns the elements of the record r in order.
func RecordElems(r *RunRecord) []RunElem {
	if r.Spans != nil {
		return RunElems(r.Spans.Parts)
	}
	return r.Elems
}

// RunValues returns the values of the record r in order, placed at their positions.
func RunValues(p *Parser, r *RunRecord) []*valueimpl.Node {
	if r.Spans != nil {
		return runValues(p, r.Spans.List)
	}
	return r.Vals
}
