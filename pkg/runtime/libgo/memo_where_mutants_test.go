package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// memoFormMutants break what a store by position rests on in a table kept by entry (pastSlots), in the
// Node memo and in the typed one: the gap and the form of the slots no longer change together, or the store
// past the slots does not ask for the form.
var memoFormMutants = []struct {
	head string
	goMutant
}{
	{"func (p *Parser) ", goMutant{"the first threshold entry leaves the gap empty", "budget.go", "thrSlot", "t.byEntry, t.memoGap = true, memoGap{gapLen: pastSlots}", "t.byEntry = true"}},
	{"func (p *TParser) ", goMutant{"the first typed threshold entry leaves the gap empty", "typed.go", "thrSlot", "w.byEntry, p.memoGap = true, memoGap{gapLen: pastSlots}", "w.byEntry = true"}},
	{"func (p *Parser) ", goMutant{"a table made dense keeps the gap", "budget.go", "memoDensify", "t.memoGap = memoGap{}", ""}},
	{"func (p *TParser) ", goMutant{"a typed table made dense keeps the gap", "typed.go", "memoDensify", "p.memoGap = memoGap{}", ""}},
	{"func (m *memoTable) ", goMutant{"the storage of a parse keeps its form", "lib.go", "keep", "return memoTable{slots: slots,", "return memoTable{memoWhere: m.memoWhere, slots: slots,"}},
	{"func (m *memoTable) ", goMutant{"the storage of a parse keeps its gap", "lib.go", "keep", "return memoTable{slots: slots,", "return memoTable{memoGap: m.memoGap, slots: slots,"}},
	{"func (p *TParser) ", goMutant{"the storage of a typed parse keeps its form", "typed.go", "recycle", "memoSlots: memoSlots,", "memoSlots: memoSlots, memoWhere: p.memoWhere,"}},
	{"func (p *TParser) ", goMutant{"the storage of a typed parse keeps its gap", "typed.go", "recycle", "memoSlots: memoSlots,", "memoSlots: memoSlots, memoGap: p.memoGap,"}},
	{"func (p *Parser) ", goMutant{"a prune empties the gap", "stream.go", "pruneStreamMemo", "t.slots, moved = pruneSparse(&t.memoWhere, t.slots, k, free)", "t.slots, moved = pruneSparse(&t.memoWhere, t.slots, k, free)\n\t\tt.memoGap = memoGap{}"}},
	{"func (t *memoTable) ", goMutant{"a store past the slots does not ask for the form", "lib.go", "putAt", "if pos >= pastSlots {", "if pos -= pos / pastSlots * pastSlots; false {"}},
	{"func (p *Parser) ", goMutant{"a store under a limit does not ask for the form", "budget.go", "memoPutControlled", "if i >= pastSlots {", "if i -= i / pastSlots * pastSlots; false {"}},
	{"func (p *TParser) ", goMutant{"a typed store past the slots does not ask for the form", "typed.go", "memoPutAt", "if i >= pastSlots {", "if i -= i / pastSlots * pastSlots; false {"}},
	{"func (p *TParser) ", goMutant{"a typed store under a limit does not ask for the form", "typed.go", "memoPutControlled", "if i >= pastSlots {", "if i -= i / pastSlots * pastSlots; false {"}},
}

// TestMemoFormMutants is the proof that TestMemoFormAcrossParses holds the form of the memo and its gap
// together: with the source of each mutant, it fails.
func TestMemoFormMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	tests := checkedLibTests(t, "TestMemoFormAcrossParses")
	for _, m := range memoFormMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedLib(t, m.file, m.head, m.fn, m.old, m.new)
			out, err := tests.Mutated(t, overlay).CombinedOutput()
			if err == nil {
				t.Fatalf("the form test passes with the mutant %q:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestMemoFormAcrossParses") {
				t.Fatalf("the mutant %q fails no form test:\n%s", m.name, out)
			}
		})
	}
}
