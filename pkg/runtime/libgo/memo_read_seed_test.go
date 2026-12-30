package libgo

import "testing"

// TestStoreJoinsReadSeed checks that the entry that a store keeps under a key notes a read of the seed
// of a growth (memoSide.readSeed) if the evaluation of either entry read one, whichever of the two it
// keeps: a Document decides by the note which runs it records.
func TestStoreJoinsReadSeed(t *testing.T) {
	type entry interface {
		readSeed() bool
		setReadSeed(bool)
	}
	forms := map[string]func(p *TParser) (alloc func(silent bool) entry, put func(e entry) entry){
		"Node": func(p *TParser) (func(bool) entry, func(entry) entry) {
			return func(silent bool) entry {
					e := p.memo.alloc()
					e.ok, e.end, e.silent = true, 1, silent
					return e
				}, func(e entry) entry {
					return p.Parser.memoPut(1, 0, 0, nil, false, e.(*memoEntry))
				}
		},
		"typed": func(p *TParser) (func(bool) entry, func(entry) entry) {
			return func(silent bool) entry {
				e := &tmemoEntry{ok: true, end: 1}
				e.silent = silent
				return e
			}, func(e entry) entry { return p.memoPut(1, 0, 0, nil, false, e.(*tmemoEntry)) }
		},
	}
	for form, use := range forms {
		for _, silent := range []bool{false, true} { // whether the store keeps the entry stored before
			for _, reads := range [][2]bool{{false, false}, {false, true}, {true, false}, {true, true}} {
				alloc, put := use(&TParser{Parser: &Parser{}})
				before, after := alloc(false), alloc(silent)
				before.setReadSeed(reads[0])
				after.setReadSeed(reads[1])
				put(before)
				kept := put(after)
				if (kept == before) != silent {
					t.Fatalf("%s, silent %v: the store kept the entry before: %v, want %v", form, silent, kept == before, silent)
				}
				if got, want := kept.readSeed(), reads[0] || reads[1]; got != want {
					t.Errorf("%s, silent %v, reads %v: the entry notes %v, want %v", form, silent, reads, got, want)
				}
			}
		}
	}
}
