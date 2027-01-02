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
	{"an entry without a record of its examined input stays", "memo_table.go", "write", "ref |= memoPinned | memoUnexamined", "ref |= memoUnexamined"},
	{"an entry without a record of its examined input has one", "memo_table.go", "write", "ref |= memoPinned | memoUnexamined", "ref |= memoPinned"},
	{"an extension loses the examined end of the cell", "memo_table.go", "newExt", "uint32(e.reach())", "0*uint32(e.reach())"},
	{"an extension loses the expectation of the cell", "memo_table.go", "newExt", "form, x.exp = memoExpInline, unpackExp(n)", "_ = n"},
	{"an extension loses the present set of the cell", "memo_table.go", "newExt", "x.present = e.present()", ""},
	{"an entry packs an examined end past its field", "memo_table.go", "packDist", "reach>>memoReachBits|", "reach>>(memoReachBits+1)|"},
	{"an entry packs a look past its field", "memo_table.go", "packDist", "(tail|back)>>memoGapBits", "(tail|back)>>(memoGapBits+1)"},
	{"an entry with a long look packs an examined end past its field", "memo_table.go", "packRest", "(reach|tail|back)>>memoReachBits", "(reach|tail|back)>>(memoReachBits+1)"},
	{"a long look takes the place of an expectation", "memo_table.go", "packRest", "fits && n <= 1 &&", "fits &&"},
	{"a present set takes the place of an expectation", "memo_table.go", "packExps", "fits && n <= 1 &&", "fits &&"},
	{"an entry packs a present set past its field", "memo_table.go", "packExps", "present>>memoSideBits", "present>>(memoSideBits+1)"},
	{"a message takes the code of a present set", "memo_table.go", "packExp", "n < memoPresentExp", "true"},
	{"a failed call has an end", "memo_table.go", "cellEnd", " * (data >> memoOKAt & 1)", ""},
	{"a long look past the end loses its high bits", "memo_table.go", "cellEnd", "*cellLong(data)", "*0"},
	{"a long look past the failure loses its high bits", "memo_table.go", "cellFar", "*cellLong(data)", "*0"},
	{"the high bits of a long look read as an expectation", "memo_table.go", "exp", "n &= 1", "_ = n"},
	{"the value stands beside another cell", "memo_table.go", "write", "t.cells.vals[r>>memoBlockLog][r&(memoBlockLen-1)] = d.v", "t.cells.vals[r>>memoBlockLog][(r+1)&(memoBlockLen-1)] = d.v"},
	{"the errors of an entry are lost", "memo_table.go", "setRecs", "r.errp = unsafe.Pointer(rs.err)", "_ = rs.err"},
	{"a list of errors reads as one", "memo_table.go", "setRecs", "r.expN |= sideErrList", ""},
	{"a set of several expectations is lost", "memo_table.go", "writeRest", "form = memoExpRare", "_ = r"},
	{"an expectation past the packed ones is lost", "memo_table.go", "writeRest", "form, x.exp = memoExpInline, d.exps[0]", "form = memoExpInline"},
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
	{goMutant{"every entry takes an extension", "memo_table.go", "packDist", "reach>>memoReachBits|", "1|reach>>memoReachBits|"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"an expectation takes an extension", "memo_table.go", "packExp", "n < memoPresentExp", "false"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"a present set takes an extension", "memo_table.go", "packExps", "present>>memoSideBits == 0", "false"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"an entry without a value keeps its shift", "memo_table.go", "advance", "shift != 0 && e.valued()", "shift != 0"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"a long look takes an extension", "memo_table.go", "packRest", "(reach|tail|back)>>memoReachBits == 0", "reach|tail|back == 1"}, "TestMemoTableBytesPerEntry"},
	{goMutant{"the largest examined end takes an extension", "memo_table.go", "packDist", "reach>>memoReachBits|", "(reach+1)>>memoReachBits|"}, "TestMemoCellForms"},
	{goMutant{"the largest look takes an extension", "memo_table.go", "packDist", "(tail|back)>>memoGapBits", "(tail+1|back)>>memoGapBits"}, "TestMemoCellForms"},
	{goMutant{"the earliest failure takes an extension", "memo_table.go", "packDist", "(tail|back)>>memoGapBits", "(tail|back+1)>>memoGapBits"}, "TestMemoCellForms"},
	{goMutant{"a failure that ends its examined input takes an extension", "memo_table.go", "memoGaps", "end = reach", "_ = end"}, "TestMemoCellForms"},
	{goMutant{"an entry whose value is placed keeps its extension", "memo_table.go", "place", "e.dropExt(x)", "_ = rest\n\t\treturn"}, "TestMemoCellForms"},
	{goMutant{"the value of a new entry stands beside another cell", "memo_table.go", "write", "t.cells.vals[r>>memoBlockLog][r&(memoBlockLen-1)] = d.v", "t.cells.vals[r>>memoBlockLog][(r^1)&(memoBlockLen-1)] = d.v"}, "TestEntriesKeepTheirValues"},
	{goMutant{"an entry with a value takes the cell of one without", "memo_table.go", "update", "(d.ref&memoValued != 0) == (val != nil)", "true"}, "TestEntriesKeepTheirValues"},
	{goMutant{"a replaced entry keeps its value", "memo_table.go", "update", "val[old&(memoBlockLen-1)] = d.v", "_ = val"}, "TestEntriesKeepTheirValues"},
	{goMutant{"a retired cell keeps its value", "memo_table.go", "retire", "v[r&(memoBlockLen-1)] = *new(V)", ""}, "TestEntriesKeepTheirValues"},
	{goMutant{"a retired cell joins the list of the other kind", "memo_table.go", "retire", "list = 1", "list = 0"}, "TestEntriesKeepTheirValues"},
	{goMutant{"a prune drops the value of another entry", "memo_table.go", "prune", "t.retire(c, r)", "t.retire(c, r^1)"}, "TestEntriesKeepTheirValues"},
	{goMutant{"an edit moves a cell without its value", "memo_table.go", "splice", "setLink(&e.c.key, e.r)\n\t\t\t\tmoved", "setLink(&e.c.key, e.r^1)\n\t\t\t\tmoved"}, "TestEntriesKeepTheirValues"},
	{goMutant{"a join drops the value of the entry that stays", "memo_table.go", "joinCopies", "t.retire(*drop, hit(*drop).r)", "t.retire(*drop, hit(keep).r)"}, "TestEntriesKeepTheirValues"},
	{goMutant{"an entry one edit past the limit stays", "memo_table.go", "splice", "memoLagged(e.c, uint32(gen))", "memoLagged(e.c, uint32(gen-1))"}, "TestSpliceDropsEntriesPastTheEditLimit"},
	{goMutant{"an edit leaves the entries at its end", "memo_slots.go", "take", "pos <= min(end,", "pos < min(end,"}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry that read before its position moves", "memo_table.go", "splice", "&& !e.before()", ""}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry with errors moves", "memo_table.go", "movable", "&& e.recs().None()", ""}, "TestMemoTableFollowsEdits"},
	{goMutant{"an entry of an assignment of an earlier parse stays", "memo_table.go", "outOfReach", "a.stamp <= t.reach", "a.stamp < 0"}, "TestEntriesOutOfReach"},
	{goMutant{"a Document keeps its indexes", "memo_table.go", "dropIndexes", "t.index, t.indexBytes, t.indexRoom = nil, 0, 0", ""}, "TestDocumentKeepsNoIndex"},
	{goMutant{"a deletion keeps two entries of one key", "memo_table.go", "splice", "ed.end+ed.delta == ed.start", "ed.end+ed.delta < 0"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a joined entry keeps its present set only", "memo_table.go", "joinCopies", "hit(keep).present() | hit(*drop).present()", "hit(keep).present()"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a join keeps a result of a lookahead", "memo_table.go", "joinCopies", "&& !hit(*drop).silent()", "&& false"}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"a join drops a cell", "memo_table.go", "joinCopies", "t.retire(*drop, hit(*drop).r)", ""}, "TestSpliceKeepsOneEntryOfEachKey"},
	{goMutant{"an entry hashes its key again", "memo_table.go", "hash", "x.hash = k.hash()", "return k.hash()"}, "TestDeletionsKeepOneHashedEntryOfEachKey"},
	{goMutant{"a kept list names the blocks of dropped chunks", "memo_table.go", "memoCells.reset", "clear(s.blocks)", ""}, "TestMemoTableKeepBudget"},
	{goMutant{"the list of the blocks is not counted", "memo_table.go", "memoCells.directory", "uint64(cap(s.blocks)+cap(s.vals))", "uint64(cap(s.blocks))"}, "TestMemoTableKeepBudget"},
	{goMutant{"a kept list of values names the blocks of dropped chunks", "memo_table.go", "memoCells.reset", "clear(s.vals)", ""}, "TestMemoTableKeepBudget"},
	{goMutant{"a kept list of records names the blocks of dropped chunks", "memo_table.go", "memoSlab.reset", "clear(s.blocks)", ""}, "TestMemoSlabKeepBudget"},
	{goMutant{"the list of the blocks of records is not counted", "memo_table.go", "memoSlab.directory", "uint64(cap(s.blocks))*uint64(unsafe.Sizeof(s.blocks[0])) + ", ""}, "TestMemoSlabKeepBudget"},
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
	{goMutant{"a short store packs a distance past the field", "memo_table.go", "put", "if !near || ", "if !near && pos < 0 || "}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops all but one expectation", "memo_table.go", "put", " || len(exps) > 1", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops the errors", "memo_table.go", "plain", " && d.recs.None()", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store drops the present set", "memo_table.go", "plain", "d.present == 0 && ", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store loses its edits", "memo_table.go", "put", "ref&^memoValued | uint64(gen)<<memoGenShift", "ref &^ memoValued"}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store keeps an entry without a record of its input", "memo_table.go", "put", "ref |= memoPinned | memoUnexamined", ""}, "TestMemoPutStoresAsStore"},
	{goMutant{"a short store sets the value beside another cell", "memo_table.go", "put", "t.cells.vals[r>>memoBlockLog][r&(memoBlockLen-1)] = v", "t.cells.vals[r>>memoBlockLog][(r^1)&(memoBlockLen-1)] = v"}, "TestMemoPutStoresAsStore"},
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
	head, fn := "func (e memoHit[V]) ", m.fn
	switch fn {
	case "memoGaps", "packDist", "packRest", "packExps", "packExp", "cellEnd", "cellFar":
		head = "func "
	case "write", "store", "put", "retire", "heldSlot", "vacant", "get", "splice", "outOfReach", "dropIndexes", "endParse", "joinCopies", "hash", "update", "prune", "writeRest":
		head = "func (t *memoTable[V]) "
	case "memoCells.reset", "memoCells.directory":
		head, fn = "func (s *memoCells[V]) ", strings.TrimPrefix(fn, "memoCells.")
	case "memoSlab.reset", "memoSlab.directory":
		head, fn = "func (s *memoSlab[T]) ", strings.TrimPrefix(fn, "memoSlab.")
	case "take":
		head = "func (d *docSlots[S]) "
	case "plain":
		head = "func (d *memoDraft[V]) "
	}
	return mutatedLib(t, m.file, head, fn, m.old, m.new)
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
