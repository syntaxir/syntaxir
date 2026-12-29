package state

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// The exports of the internal test helpers to the tests of package state_test, which compile action expressions
// with the compiler side (actionlower) that imports this package.
var (
	Element           = element
	EngineMemberCanon = engineMemberCanon
)

// NestBytes and PresentWide export nestBytes and presentWide to TestContextNestMemory.
const (
	NestBytes   = nestBytes
	PresentWide = presentWide
)

// NameNests begins, twice, a growth of each of the leaders at one position, each in the context of those
// before it, and returns the present set of all of them, the identities of their sequences and the memory
// that the context table takes for them after each time.
func NameNests(leaders []*program.Rule) (set uint64, nests [2][]uint32, mem [2]uint64) {
	p := &Parser{}
	for i := range nests {
		p.gamma = p.gamma[:0]
		for j, r := range leaders {
			p.gamma = append(p.gamma, growRec{key: MemoKey{Rule: r.ID}, num: int32(program.GrowthNumber(r.LeaderIndex, r.CycleLeaders, 0)), cycle: int32(r.Cycle)})
			if j > 0 {
				p.nestIn(0, 0)
			}
			nests[i] = append(nests[i], p.nest())
		}
		mem[i] = p.table(0, 0, true).bytes - ctxTableBytes
	}
	return p.present(0), nests, mem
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
	CtxNarrowOutcome    = ctxMutNarrowOutcome
	CtxNestAlone        = ctxMutNestAlone
	CtxStaleCalled      = ctxMutStaleCalled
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
