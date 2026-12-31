package state

import (
	"math/bits"
	"testing"
	"unsafe"
)

// A Document parse charges the run records it makes while it parses (spec/runtime/parsing.md, Memory
// Limit): the lists of new elements by the capacity each growth takes, and a record by its struct, its
// entry in the map when the key is new, and its list of elements when it does not fit in the old run's
// list. A record that fits there is built in place and charges only its struct.
func TestRunRecordsCharged(t *testing.T) {
	p := &Parser{Runs: map[RunKey]*RunRecord{}}
	r := &RunState{Key: RunKey{1, 0}, J: -1}
	var want uint64
	for i := range 5 {
		c := cap(r.Mid)
		p.runAdd(r, false, i, i+1, i, i+1, i, nil, nil)
		if cap(r.Mid) != c {
			want += uint64(cap(r.Mid)) * runElemBytes
		}
		if p.runBytes != want {
			t.Fatalf("after %d elements: %d bytes, want %d", i+1, p.runBytes, want)
		}
	}
	if want == 0 {
		t.Fatal("the list of new elements charged nothing")
	}
	r.Post = nil
	p.runAdd(r, true, 5, 6, 5, 6, 5, nil, nil)
	want += uint64(cap(r.Post)) * runElemBytes
	if p.runBytes != want {
		t.Fatalf("an element after the edit: %d bytes, want %d", p.runBytes, want)
	}
	r.Post = nil

	// A new record: its struct, its entry and a list of exactly its elements.
	p.runRecord(r)
	rec := p.Runs[r.Key]
	if len(rec.Elems) != 5 || cap(rec.Elems) != 5 {
		t.Fatalf("record of %d elements, capacity %d, want 5 and 5", len(rec.Elems), cap(rec.Elems))
	}
	want += uint64(unsafe.Sizeof(RunRecord{})) + uint64(unsafe.Sizeof(RunKey{})) + ptrBytes + 5*runElemBytes
	if p.runBytes != want {
		t.Fatalf("a new record: %d bytes, want %d", p.runBytes, want)
	}
	if got := RunsBytes(p.Runs); got != uint64(unsafe.Sizeof(RunRecord{}))+uint64(unsafe.Sizeof(RunKey{}))+ptrBytes+5*runElemBytes {
		t.Fatalf("RunsBytes %d does not count the record as runRecord charged it", got)
	}

	// The run again at the same key, taking over the record: three old elements and two new ones fit
	// in its list, which it updates in place.
	r2 := &RunState{Key: r.Key, J: -1, K: 3, Old: rec.Elems}
	r2.Mid = append(r2.Mid, RunElem{Start: 3}, RunElem{Start: 4})
	p.runRecord(r2)
	want += uint64(unsafe.Sizeof(RunRecord{}))
	if p.runBytes != want {
		t.Fatalf("a record in place: %d bytes, want %d", p.runBytes, want)
	}
	if unsafe.SliceData(p.Runs[r.Key].Elems) != unsafe.SliceData(rec.Elems) {
		t.Fatal("a record that fits did not reuse the old list")
	}

	// Elements that do not fit take a new list. A quarter more than the old five is six, so here it
	// holds exactly the six elements.
	r3 := &RunState{Key: r.Key, J: -1, K: 5, Old: p.Runs[r.Key].Elems, Mid: []RunElem{{Start: 5}}}
	p.runRecord(r3)
	want += uint64(unsafe.Sizeof(RunRecord{})) + 6*runElemBytes
	if p.runBytes != want {
		t.Fatalf("a record that outgrows the old list: %d bytes, want %d", p.runBytes, want)
	}
}

// RecordElems builds the run that takes over old: old[:k], mid, old[j:j+t], post, in place when they
// fit and in a new list otherwise, which in these cases holds exactly their number.
func TestRecordElems(t *testing.T) {
	for _, c := range []struct {
		old, mid, post []int
		capOld         int
		k, j, t        int
		want           []int
		fresh          bool
	}{
		{nil, []int{1, 2}, nil, 0, 0, -1, 0, []int{1, 2}, true},
		{[]int{1, 2, 3}, []int{9}, nil, 3, 1, -1, 0, []int{1, 9}, false},
		{[]int{1, 2, 3, 4}, []int{8, 9}, []int{7}, 4, 1, 2, 2, []int{1, 8, 9, 3, 4, 7}, true},
		{[]int{1, 2, 3, 4}, []int{9}, []int{7}, 8, 1, 3, 1, []int{1, 9, 4, 7}, false},
	} {
		old := append(make([]int, 0, c.capOld), c.old...)
		got, fresh := RecordElems(old, c.mid, c.post, c.k, c.j, c.t)
		if fresh != c.fresh || len(got) != len(c.want) || fresh && cap(got) != len(c.want) {
			t.Fatalf("%+v: %v (capacity %d), fresh %v", c, got, cap(got), fresh)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%+v: %v, want %v", c, got, c.want)
			}
		}
	}
}

// A run that takes one element more at each parse is not copied whole at each one: the new lists
// hold spare room, so their number grows with the logarithm of the elements, and each is charged by
// its capacity.
func TestRunListGrowsAmortized(t *testing.T) {
	for _, n := range []int{1000, 2000, 4000} {
		p := &Parser{Runs: map[RunKey]*RunRecord{}}
		key := RunKey{1, 0}
		var old []RunElem
		lists, want := 0, uint64(0)
		for i := range n {
			p.runRecord(&RunState{Key: key, J: -1, K: len(old), Old: old, Mid: []RunElem{{Start: i}}})
			next := p.Runs[key].Elems
			want += uint64(unsafe.Sizeof(RunRecord{}))
			if unsafe.SliceData(next) != unsafe.SliceData(old) {
				lists++
				want += uint64(cap(next)) * runElemBytes
			}
			old = next
		}
		// A list that grows by a quarter passes n elements from 4 within 30 lists for n of 4000.
		if lists > 4+4*bits.Len(uint(n)) {
			t.Errorf("%d elements added one by one took %d lists", n, lists)
		}
		if want += runEntryBytes; p.runBytes != want {
			t.Errorf("%d elements: %d bytes charged, want %d", n, p.runBytes, want)
		}
	}
}
