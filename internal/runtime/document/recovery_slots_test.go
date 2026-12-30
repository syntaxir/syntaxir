package document_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestDocumentRecoveryClosesStrictSlots checks that the chunks of the slots of the strict memo have the
// form that they keep when a parse ends, also after a recovery pass whose reads of the strict memo made
// packed chunks plain again. The first parse stores a result of word on each line, at one position of
// sixteen. The edits after it, more than an entry may lag behind, put an error on the first line, where
// the strict pass stops; the recovery pass reads word on every line and removes the entries there. The
// mutant leaves the chunks plain. A stop of the recovery pass at the limit of missing tokens, which
// keeps the strict memo, closes them too.
func TestDocumentRecoveryClosesStrictSlots(t *testing.T) {
	t.Parallel()
	const line = "abcdefghijklmno;"
	const grammar = "rule main = line* $$\nrule line = (&(word \";\") word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+"
	const inserting = "rule main = line* tail $$\nrule line = (&(word \";\") word \";\") #recover(skip=[^;]* \";\")\nrule word = [a-z]+\nrule tail = (\"!\" #missing) (\"?\" #missing)"
	for _, c := range []struct {
		name, src, end string
		limit          int
	}{{"recovered", grammar, "", 8}, {"limit", inserting, "!?", 1}} {
		prog := mustCompile(t, c.src)
		for _, b := range docBackends {
			for _, mut := range []int{0, state.DocPassStrictOpen} {
				o := docRecovering(b, state.Tuning{DocPassMut: mut})
				o.MissingTokens = c.limit
				d, err := prog.NewDocumentWith("main", strings.Repeat(line, 512)+c.end, o)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.Parse(); err != nil {
					t.Fatalf("%s %s: %v", c.name, b, err)
				}
				entries := d.Memo().Len()
				if closed := closedSlots(d); !closed {
					t.Fatalf("%s %s: the first parse left chunks open", c.name, b)
				}
				edit := func(start, end int, text string) {
					if err := d.Edit(start, end, text); err != nil {
						t.Fatal(err)
					}
				}
				if c.end != "" {
					edit(512*len(line), 512*len(line)+len(c.end), "")
				}
				for range state.PendingEditLimit + 1 {
					edit(0, 1, "1")
				}
				if _, err := d.Parse(); err == nil {
					t.Fatalf("%s %s: the parse of an invalid text has no error", c.name, b)
				}
				if left := d.Memo().Len(); left > entries/2 {
					t.Fatalf("%s %s: the strict memo has %d of %d entries, so the recovery pass removed few", c.name, b, left, entries)
				}
				if closed := closedSlots(d); closed != (mut == 0) {
					t.Errorf("%s %s mutant %d: the slots of the strict memo are closed: %v", c.name, b, mut, closed)
				}
			}
		}
	}
}

// closedSlots reports whether closing the slots of the strict memo of d again changes nothing that they hold.
func closedSlots(d *document.Document) bool {
	held := d.Memo().SlotStorage()
	d.Memo().CloseSlots()
	return d.Memo().SlotStorage() == held
}
