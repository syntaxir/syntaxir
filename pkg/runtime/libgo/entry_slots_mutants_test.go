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
	{"func (t *memoTable[V]) ", goMutant{"a lookup does not ask for the slots by entry", "memo_table.go", "get", "head = t.few.at(i)", "_ = t.few.at(i)"}},
	{"func (t *memoTable[V]) ", goMutant{"a table with slots by entry is vacant", "memo_table.go", "vacant", " && !t.few.used()", ""}},
	{"func (t *memoTable[V]) ", goMutant{"a threshold entry takes a slot by position", "memo_table.go", "store", "if k.threshold {", "if false && k.threshold {"}},
	{"func (t *memoTable[V]) ", goMutant{"a threshold entry is kept apart in a dense memo", "memo_table.go", "needThreshold", "t.doc != nil || len(t.slots) != 0", "t.doc != nil"}},
	{"func (t *memoTable[V]) ", goMutant{"a store takes a slot of the storage beside the slots by entry", "memo_table.go", "needThreshold", "t.slots = nil", ""}},
	{"func (t *memoTable[V]) ", goMutant{"the entries do not move to the slots by position", "memo_table.go", "needSlot", "t.few.move(t.slots)", ""}},
	{"func (t *memoTable[V]) ", goMutant{"the slots by position end at the store that makes them", "memo_table.go", "needSlot", "max(i, t.few.last())", "i"}},
	{"func (t *memoTable[V]) ", goMutant{"a memo made dense loses its hash indexes", "memo_table.go", "needSlot", "t.few.move(t.slots)", "t.few.move(t.slots)\n\t\tt.index = nil"}},
	{"func (f *entrySlots[S]) ", goMutant{"a memo made dense keeps its slots by entry", "entry_slots.go", "move", "*f = f.emptied(true)", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a memo made dense holds the entries twice", "entry_slots.go", "emptied", "clear(f.heads)", ""}},
	{"func (t *memoTable[V]) ", goMutant{"the next parse finds the slots by entry", "memo_table.go", "reset", "t.few = t.few.emptied(b.keep(t.few.storage()))", ""}},
	{"func (t *memoTable[V]) ", goMutant{"a prune leaves the slots by entry", "memo_table.go", "prune", "if t.few.used() {", "if false {"}},
	{"func (t *memoTable[V]) ", goMutant{"a prune leaves the hash indexes of the slots by entry", "memo_table.go", "pruneFew", "pruneIndexes(&t.index, &t.indexBytes, &t.indexRoom, t.base, t.base+k)", "0"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune does not move the positions", "entry_slots.go", "prune", "f.floor += int32(k)", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune leaves entries past the slots", "entry_slots.go", "prune", "clear(f.heads[n:])", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"the report follows the stores", "entry_slots.go", "each", "slices.Sort(at)", "_ = slices.Sort[[]int]"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune keeps the map that a long element grew", "entry_slots.go", "prune", "if anew {", "if false && anew {"}},
	{"func (f *entrySlots[S]) ", goMutant{"every prune makes a map", "entry_slots.go", "prune", "if anew {", "if anew = true; anew {"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune goes over the slots that stay", "entry_slots.go", "prune", "all := k >= len(f.heads)", "all := true"}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune loses the slot that takes the place of another", "entry_slots.go", "remove", "f.where[f.ats[i]] = i", ""}},
	{"func (f *entrySlots[S]) ", goMutant{"a prune leaves an entry past the slots", "entry_slots.go", "remove", "f.heads[last] = none", "_ = none"}},
	{"func (t *memoTable[V]) ", goMutant{"Memory leaves out the slots by entry", "memo_table.go", "tableBytes", "t.few.bytes() + ", ""}},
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
		"TestMemoPruneDrains", "TestMemoPruneModel", "TestMemoPruneSurvivors", "TestMemoPruneKeepsIndexes", "TestMemoIndexAfterPrune")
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
