package libgo_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// memoEntryMutants lose a part of a memo entry between its cell and its records (memo_table.go), or a
// record itself, in one way each.
var memoEntryMutants = []goMutant{
	{"an entry with a value loses its edits", "memo_table.go", "write", "key := next&memoRefMask", "if d.v != *new(V) {\n\t\tref &^= memoGenMask\n\t}\n\tkey := next&memoRefMask"},
	{"an entry without a record of its examined input stays", "memo_table.go", "write", "ref |= memoPinned", ""},
	{"an extension loses the examined end of the cell", "memo_table.go", "newExt", "reach: reach, ", "reach: 0 * reach, "},
	{"an extension loses the expectation of the cell", "memo_table.go", "newExt", "form, x.exp = memoExpInline, unpackExp(n)", "_ = n"},
	{"an extension loses the present set of the cell", "memo_table.go", "newExt", "present: uint32(c.ref >> memoPresentShift),", ""},
	{"the errors of an entry are lost", "memo_table.go", "setRecs", "r.errp = unsafe.Pointer(rs.err)", "_ = rs.err"},
	{"a list of errors reads as one", "memo_table.go", "setRecs", "r.expN |= sideErrList", ""},
	{"a set of several expectations is lost", "memo_table.go", "setExpectedExt", "form = memoExpRare", ""},
	{"an expectation past the packed ones is lost", "memo_table.go", "setExpectedExt", "form, x.exp = memoExpInline, exps[0]", "form = memoExpInline"},
	{"a wide present set is lost", "memo_table.go", "setPresent", "e.extend().present = s", "e.extend()"},
	{"a wide key is lost", "memo_table.go", "setKeyExt", "r.rule, r.min, r.missing = k.rule, k.min, k.missing", "_ = r"},
	{"a retired entry leaves its rare part to the next", "memo_table.go", "dropExt", "*t.rareOf(x) = memoRare{}", ""},
	{"a retired entry drops its extension", "memo_table.go", "dropExt", "t.freeExt = memoRef(r)", "_ = r"},
	{"a retired entry drops its cell", "memo_table.go", "retire", "t.free[list] = r", "_ = r"},
}

// TestMemoEntryMutants is the proof that TestMemoEntryKeepsWhatItIsGiven holds the cell and the records
// of the memo entries: with the source of each mutant, it fails.
func TestMemoEntryMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "TestMemoEntryKeepsWhatItIsGiven")
	for _, m := range memoEntryMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := m.memoLib(t)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the entry test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestMemoEntryKeepsWhatItIsGiven") {
				t.Fatalf("the mutant %q fails no entry test:\n%s", m.name, out)
			}
		})
	}
}

// memoTableMutants make entries larger, or decide the entries at an edit in another way, and name the test
// that fails.
var memoTableMutants = []struct {
	goMutant
	test string
}{
	{goMutant{"every entry takes an extension", "memo_table.go", "write", "fits := reach < memoFieldMax", "fits := reach < 0"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"an expectation takes an extension", "memo_table.go", "write", "one && len(d.exps) == 1", "one && len(d.exps) < 1"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"a present set takes an extension", "memo_table.go", "write", "d.present <= memoPresentMax &&", "d.present < 1 &&"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"an entry without a value keeps its shift", "memo_table.go", "advance", "shift != 0 && e.valRef() != 0", "shift != 0"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"an entry one edit past the limit stays", "memo_table.go", "splice", "memoLagged(e.c, uint32(gen))", "memoLagged(e.c, uint32(gen-1))"}, "TestSpliceDropsEntriesPastTheEditLimit"},
	{goMutant{"an edit leaves the entries at its end", "memo_slots.go", "take", "pos <= min(end,", "pos < min(end,"}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry that read before its position moves", "memo_table.go", "splice", "&& !e.before()", ""}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry with errors moves", "memo_table.go", "movable", "&& e.recs().None()", ""}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry of an assignment of an earlier parse stays", "memo_table.go", "outOfReach", "a.stamp <= t.reach", "a.stamp < 0"}, "TestEntriesOutOfReach"},
	{goMutant{"a Document keeps its indexes", "memo_table.go", "dropIndexes", "t.index, t.indexBytes, t.indexRoom = nil, 0, 0", ""}, "TestDocumentKeepsNoIndex"},
	{goMutant{"a deletion keeps two entries of one key", "memo_table.go", "splice", "ed.end+ed.delta == ed.start", "ed.end+ed.delta < 0"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a joined entry keeps its present set only", "memo_table.go", "joinCopies", "hit(keep).present() | hit(*drop).present()", "hit(keep).present()"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a join keeps a result of a lookahead", "memo_table.go", "joinCopies", "&& !hit(*drop).silent()", "&& false"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a join drops a cell", "memo_table.go", "joinCopies", "t.retire(*drop, memoRef((*drop).key&memoRefMask))", ""}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"an entry hashes its key again", "memo_table.go", "hash", "x.hash = k.hash()", "return k.hash()"}, "TestDeletionsKeepOneHashedEntryOfEachKey"},
	{goMutant{"a kept list names the blocks of dropped chunks", "memo_table.go", "reset", "clear(s.blocks)", ""}, "TestMemoTableKeepBudget"},
	{goMutant{"the list of the blocks is not counted", "memo_table.go", "directory", "uint64(cap(s.blocks))*uint64(unsafe.Sizeof(s.blocks[0])) + ", ""}, "TestMemoTableKeepBudget"},
	{goMutant{"a Document leaves its chunks open", "memo_table.go", "endParse", "t.doc.close()", ""}, "TestDocumentKeepsNoIndex"},
	{goMutant{"a store takes the slot of a lookup", "memo_table.go", "store", "head = t.heldSlot(i); head", "head = t.slot(i); head"}, "TestMemoTableMarksEveryStore"},
	{goMutant{"a table with chunks reports no entry", "memo_table.go", "vacant", "return t.doc == nil", "return true"}, "TestMemoTableFollowsEdits"},
	{goMutant{"a lookup takes the first entry past the limit of edits", "memo_table.go", "get", "&& !memoLagged(c, gen)", ""}, "TestMemoTableMarksEveryStore"},
	{goMutant{"a store does not mark its position", "memo_table.go", "heldSlot", "d.marks[w].mask |= 1 << (j & 63)", ""}, "TestMemoTableMarksEveryStore"},
	{goMutant{"a lookup leaves the slot of a chain that it empties", "memo_table.go", "get", "t.dropSlot(i)", ""}, "TestMemoTableMarksEveryStore"},
	{goMutant{"an entry that an edit moves takes the slot of a lookup", "memo_table.go", "splice", "head := t.doc.need(pos, t.doc.n)", "head := t.doc.at(pos)"}, "TestMemoTableMarksEveryStore"},
	{goMutant{"an entry that an edit moves marks its position only in a new slot", "memo_table.go", "splice", "head := t.doc.need(pos, t.doc.n)", "head := t.doc.at(pos)\n\t\tif head == nil {\n\t\t\thead = t.doc.need(pos, t.doc.n)\n\t\t}"}, "TestSpliceMarksWhatItStores"},
	{goMutant{"a short store ignores the entry of its key", "memo_table.go", "put", "next>>memoRefBits == packed {", "false {"}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store passes a chain longer than a walk", "memo_table.go", "put", "n == 0 || ", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store takes an entry that an edit may have left behind", "memo_table.go", "put", " || gen > pendingEditLimit", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store leaves an entry out of reach in its chain", "memo_table.go", "put", " || t.reach != 0", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store takes a position that a prune has passed", "memo_table.go", "put", "i < 0 || ", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store does not count the slots that it takes", "memo_table.go", "put", "t.slotBytes += uint64(i+1-n) * memoSlotBytes", "_ = n"}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store packs a distance past the field", "memo_table.go", "put", "} else if reach >= memoFieldMax {", "} else if reach > memoFieldMax {"}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops all but one expectation", "memo_table.go", "put", " || len(exps) > 1", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops the errors", "memo_table.go", "plain", " && d.recs.None()", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops the present set", "memo_table.go", "plain", "d.present == 0 && ", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store loses its edits", "memo_table.go", "put", "ref |= uint64(gen) << memoGenShift", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store keeps an entry without a record of its input", "memo_table.go", "put", "ref |= memoPinned", ""}, "TestMemoPutStoresAsStore"},
}

// TestMemoTableMutants is the proof that the tests of the table hold the size of an entry and the edits of a
// table: with the source of each mutant, its test fails.
func TestMemoTableMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	var names []string
	for _, m := range memoTableMutants {
		if !slices.Contains(names, m.test) {
			names = append(names, m.test)
		}
	}
	tests := checkedLibTests(t, names...)
	for _, m := range memoTableMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := m.memoLib(t)
			out, err := tests.Mutated(t, overlay, m.test).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "--- FAIL: "+m.test) {
				t.Fatalf("%s does not fail with the mutant %q (%v):\n%s", m.test, m.name, err, out)
			}
		})
	}
}

// memoLib returns the overlay of the library with the mutant m of the memo table (mutatedLib).
func (m goMutant) memoLib(t *testing.T) string {
	t.Helper()
	head := "func (e memoHit[V]) "
	switch m.fn {
	case "write", "store", "put", "retire", "heldSlot", "vacant", "get", "splice", "outOfReach", "dropIndexes", "endParse", "joinCopies", "hash":
		head = "func (t *memoTable[V]) "
	case "reset", "directory":
		head = "func (s *memoSlab[T]) "
	case "take":
		head = "func (d *docSlots[S]) "
	case "plain":
		head = "func (d *memoDraft[V]) "
	}
	return mutatedLib(t, m.file, head, m.fn, m.old, m.new)
}

// TestMemoMutantAnchors checks that the library still has the text that each mutant of the memo table changes. It
// builds and runs none of them, so that a change of the table that leaves a mutant behind fails also in a short run.
func TestMemoMutantAnchors(t *testing.T) {
	check := func(m goMutant) {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			m.memoLib(t)
		})
	}
	for _, m := range memoEntryMutants {
		check(m)
	}
	for _, m := range memoTableMutants {
		check(m.goMutant)
	}
}
