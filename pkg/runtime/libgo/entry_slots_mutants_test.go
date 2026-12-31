package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// memoFormMutants break the slots by entry of a memo of threshold entries, and the steps into them and out
// of them, in the Node memo and in the typed one.
var memoFormMutants = []struct {
	head string
	goMutant
}{
	{"func (t *memoTable) ", goMutant{"a lookup does not ask for the slots by entry", "lib.go", "find", "return t.few.at(pos)", "return nil"}},
	{"func (p *TParser) ", goMutant{"a typed lookup does not ask for the slots by entry", "typed.go", "memoHead", "return *s", "_ = s"}},
	{"func (t *memoTable) ", goMutant{"a threshold entry is kept apart in a dense memo", "lib.go", "needThreshold", "t.doc != nil || len(t.slots) != 0", "t.doc != nil"}},
	{"func (p *TParser) ", goMutant{"a typed threshold entry is kept apart in a dense memo", "typed.go", "memoNeed", "threshold && len(p.memoSlots) == 0", "threshold"}},
	{"func (t *memoTable) ", goMutant{"the entries do not move to the slots by position", "lib.go", "need", "t.few.move(t.slots)", ""}},
	{"func (p *TParser) ", goMutant{"the typed entries do not move to the slots by position", "typed.go", "memoNeed", "p.memoFew.move(p.memoSlots)", ""}},
	{"func (t *memoTable) ", goMutant{"the slots by position end at the store that makes them", "lib.go", "need", "last = max(last, t.few.last())", ""}},
	{"func (p *TParser) ", goMutant{"the typed slots by position end at the store that makes them", "typed.go", "memoNeed", "last = max(last, p.memoFew.last())", ""}},
	{"func (t *memoTable) ", goMutant{"a memo made dense loses its hash indexes", "lib.go", "need", "t.few.move(t.slots)", "t.few.move(t.slots)\n\t\tt.index = nil"}},
	{"func (p *TParser) ", goMutant{"a typed memo made dense loses its hash indexes", "typed.go", "memoNeed", "p.memoFew.move(p.memoSlots)", "p.memoFew.move(p.memoSlots)\n\t\tp.memoIndexes = nil"}},
	{"func (f *entrySlots[S]) ", goMutant{"a memo made dense keeps its slots by entry", "entry_slots.go", "move", "*f = f.emptied(true)", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a memo made dense holds the entries twice", "entry_slots.go", "emptied", "clear(f.heads)", ""}},
	{"func (m *memoTable) ", goMutant{"the next parse finds the slots by entry", "lib.go", "keep", "m.few.emptied(b.keep(m.few.storage()))", "m.few"}},
	{"func (p *TParser) ", goMutant{"the next typed parse finds the slots by entry", "typed.go", "recycle", "p.memoFew.emptied(b.keep(p.memoFew.storage()))", "p.memoFew"}},
	{"func (p *Parser) ", goMutant{"a prune leaves the slots by entry", "stream.go", "pruneStreamMemo", "t.few.prune(k, drop)", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune does not move the positions", "entry_slots.go", "prune", "f.floor += int32(k)", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune leaves entries past the slots", "entry_slots.go", "prune", "clear(f.heads[n:])", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"the report follows the stores", "entry_slots.go", "each", "slices.Sort(at)", "_ = slices.Sort[[]int]"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune keeps the map that a long element grew", "entry_slots.go", "prune", "if anew {", "if false && anew {"}},
	{"func (f *entrySlots[S]) ", goMutant{"every prune makes a map", "entry_slots.go", "prune", "if anew {", "if anew = true; anew {"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune goes over the slots that stay", "entry_slots.go", "prune", "all := k >= len(f.heads)", "all := true"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune loses the slot that takes the place of another", "entry_slots.go", "remove", "f.where[f.ats[i]] = i", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune leaves an entry past the slots", "entry_slots.go", "remove", "f.heads[last] = none", "_ = none"}},
	{"func ", goMutant{"a prune goes over the hash indexes that stay", "memo_index.go", "pruneIndexes[E any]", "pos-floor < *room", "false"}},
	{"func ", goMutant{"a prune keeps the map that the indexes of a long element grew", "memo_index.go", "pruneIndexes[E any]", "if anew {", "if false && anew {"}},
	{"func ", goMutant{"a new map of the hash indexes loses those that stay", "memo_index.go", "pruneIndexes[E any]", "maps.Copy(kept, *all)", "maps.Copy(kept, map[int]memoIndex[E]{})"}},
	{"func (p *Parser) ", goMutant{"a prune does not move the hash indexes", "stream.go", "pruneStreamMemo", "t.indexFloor += k", ""}},
	{"func (t *memoTable) ", goMutant{"Memory leaves out the slots by entry", "budget_memory.go", "chargedBytes", "t.few.bytes() + ", ""}},
	{"func (p *TParser) ", goMutant{"Memory leaves out the typed slots by entry", "budget_memory.go", "heldBytes", " + p.memoFew.bytes()", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"Memory counts the room of the slots by entry", "entry_slots.go", "bytes", "uint64(len(f.heads))", "uint64(cap(f.heads))"}},
}

// TestMemoFormMutants is the proof that the tests of the two forms of the memo hold them: with the source of
// each mutant, one of them fails.
func TestMemoFormMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "TestMemoTurnsDense", "TestMemoFormAcrossParses", "TestMemoPruneSteps",
		"TestMemoPruneDrains", "TestMemoPruneModel", "TestMemoPruneSurvivors", "TestMemoPruneKeepsIndexes")
	for _, m := range memoFormMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the form tests pass with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestMemo") {
				t.Fatalf("the mutant %q fails no form test:\n%s", m.name, out)
			}
		})
	}
}
