package state

import (
	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/pkg/runtime/value"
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
		p.gamma = append(p.gamma, growRec{key: MemoKey{Rule: r.ID}, idx: int32(r.LeaderIndex), cycle: int32(r.Cycle)})
	}
	for i := range sets {
		sets[i], mem[i] = p.present(0), p.MemUsed
	}
	return sets, mem
}

// SeedRunElems puts the elements mid and post on the stack of run elements as the new elements of r,
// where a run that added them would have: mid first, then post.
func (p *Parser) SeedRunElems(r *RunState, mid, post []RunElem) {
	r.base = len(p.runElems)
	p.runElems = append(append(p.runElems, mid...), post...)
	r.nMid, r.post, r.top = len(mid), len(post) > 0, len(p.runElems)
}

// RunMidLen is the number of new elements of r before the elements after the edit, and RunMidAt the exp of
// the element i of them.
func (p *Parser) RunMidLen(r *RunState) int { return len(p.runMid(r)) }

// RunMidExp returns the expectations of the new element i of r.
func (p *Parser) RunMidExp(r *RunState, i int) []ExpID { return p.runMid(r)[i].exp }

// RunWithOld returns r with the old run parts, as takeover of a record of them makes it.
func RunWithOld(r RunState, parts RunParts) RunState {
	r.takeOver(&RunRecord{Elems: parts})
	return r
}

// RunWithOldPtr is RunWithOld, returning a pointer.
func RunWithOldPtr(r RunState, parts RunParts) *RunState {
	r = RunWithOld(r, parts)
	return &r
}

// RunWithOldList sets the old run of r and the list of its values.
func RunWithOldList(r *RunState, parts RunParts, list *valueimpl.Chunked[value.Node]) {
	r.takeOver(&RunRecord{Elems: parts, List: list})
}
