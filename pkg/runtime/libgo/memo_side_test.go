package libgo

import (
	"slices"
	"testing"

	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
)

// TestMemoSideKeepsWhatItIsGiven checks that a memo entry gives back the errors, the expectations
// and the key it was given, in any order of the setters: the errors as the same error or list, and
// the slices over the same arrays, so that they keep the same memory alive and count the same bytes.
func TestMemoSideKeepsWhatItIsGiven(t *testing.T) {
	err := &sxirvalue.SyntaxError{}
	list := &errList{n: 2}
	exps := []ExpID{3, 1, 4}
	key := []any{"a", 2}
	for _, r := range []recEntry{{}, {err: err}, {list: list}} {
		for _, x := range [][]ExpID{nil, {}, exps} {
			for _, k := range [][]any{nil, {}, key} {
				for order := range 2 {
					var s memoSide
					if order == 0 {
						s.setRecs(nil, r)
						s.setExps(nil, x)
					} else {
						s.setExps(nil, x)
						s.setRecs(nil, r)
					}
					s.setKey(k)
					if got := s.recs(); got != r {
						t.Fatalf("errors %+v, want %+v", got, r)
					}
					if got := s.exps(); !slices.Equal(got, x) || len(x) > 0 && &got[0] != &x[0] || len(got) != cap(got) {
						t.Fatalf("expectations %v (capacity %d), want %v over the same array", got, cap(got), x)
					}
					if got := s.key(); !slices.Equal(got, k) || len(k) > 0 && &got[0] != &k[0] {
						t.Fatalf("key %v, want %v over the same array", got, k)
					}
				}
			}
		}
	}
	// Setting the errors again replaces the kind of pointer, and setting the expectations again
	// keeps it.
	var s memoSide
	s.setRecs(nil, recEntry{list: list})
	s.setRecs(nil, recEntry{err: err})
	s.setExps(nil, exps)
	if s.recs() != (recEntry{err: err}) || len(s.exps()) != 3 {
		t.Fatalf("errors %+v and %d expectations after resetting", s.recs(), len(s.exps()))
	}
	s.setRecs(nil, recEntry{list: list})
	s.setExps(nil, nil)
	if s.recs() != (recEntry{list: list}) || s.exps() != nil {
		t.Fatalf("errors %+v and expectations %v after resetting", s.recs(), s.exps())
	}
}

// docSide returns the part of a memo entry with a record of edits that moved it by shift.
func docSide(shift int32) memoSide {
	return memoSide{x: &memoExt{shift: shift}}
}

// TestMemoSideKeepsItsRecords checks that an entry gives back what its setters were given, the parts
// kept in its records included, from an entry that has no record yet: the edits it accounts for, the
// errors, a set of more than one expectation and a present set of a leader of 16 or more; and that
// clearing the entry, as retire and a new store do, reads every part as zero again while it keeps
// its records for the next result, which then takes no new chunk; and that a store of nothing over a
// result leaves no part of it.
func TestMemoSideKeepsItsRecords(t *testing.T) {
	var sides memoSides
	err := &sxirvalue.SyntaxError{}
	list := &errList{n: 2}
	exps := []ExpID{3, 1, 4}
	check := func(m *memoSide, gen uint32, rs recEntry, x []ExpID, present uint32) {
		t.Helper()
		if m.vgen() != gen {
			t.Fatalf("edits %d, want %d", m.vgen(), gen)
		}
		if m.recs() != rs {
			t.Fatalf("errors %+v, want %+v", m.recs(), rs)
		}
		if got := m.exps(); !slices.Equal(got, x) {
			t.Fatalf("expectations %v, want %v", got, x)
		}
		if m.presentSet() != present {
			t.Fatalf("present set %#x, want %#x", m.presentSet(), present)
		}
	}
	for _, rs := range []recEntry{{}, {err: err}, {list: list}} {
		for _, x := range [][]ExpID{nil, exps[:1], exps} {
			for _, present := range []uint32{0, 1 << 3, 1 << 20} {
				for _, gen := range []uint32{0, 5} {
					m := &memoSide{}
					set := func(gen uint32) {
						m.setVgen(&sides, gen)
						m.setRecs(&sides, rs)
						m.setExps(&sides, x)
						m.setPresentSet(&sides, present)
					}
					set(gen)
					check(m, gen, rs, x, present)
					had, bytes := m.x, sides.bytes
					m.clear()
					check(m, 0, recEntry{}, nil, 0)
					if m.x != had {
						t.Fatal("clearing dropped the records of the entry")
					}
					set(7)
					check(m, 7, rs, x, present)
					if had != nil && sides.bytes != bytes {
						t.Fatalf("a cleared entry took new records: %d bytes, %d before", sides.bytes, bytes)
					}
					// A store of nothing over a result replaces every part of it.
					m.setVgen(&sides, 0)
					m.setRecs(&sides, recEntry{})
					m.setExps(&sides, nil)
					m.setPresentSet(&sides, 0)
					check(m, 0, recEntry{}, nil, 0)
				}
			}
		}
	}
}
