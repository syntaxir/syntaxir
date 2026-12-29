package libgo

import (
	"runtime"
	"testing"
	"weak"
)

// TestTypedWalkFreesDroppedElements checks the lifetimes of the values of a typed walk: a record that
// keeps the last element of a walk's list, and a value read from that list, keep no other value of the
// walk alive once the walk has ended.
func TestTypedWalkFreesDroppedElements(t *testing.T) {
	const n = 100
	type value struct {
		at   int
		next *value // a pointer, so that the collector tracks each value alone
	}
	refs := make([]weak.Pointer[value], n)
	p := &Parser{}
	var rec recTvals
	w := &skipWalk{}
	func() {
		w.vals.typed = true
		for i := range n {
			v := &value{at: i}
			refs[i] = weak.Make(v)
			w.vals.tvals.vals = append(w.vals.tvals.vals, v)
		}
		w.valPlace(p, false)
		tail, _ := w.vals.tlist.SuffixCounted(n-1, typedShift)
		rec = recTvals{list: tail}
		w.valEnd()
	}()
	alive := func() (got []int) {
		runtime.GC()
		for i, r := range refs {
			if r.Value() != nil {
				got = append(got, i)
			}
		}
		return got
	}
	if got := alive(); len(got) != 1 || got[0] != n-1 {
		t.Errorf("the record of the last element keeps the values %v alive, want only %d", got, n-1)
	}
	x, _ := rec.list.Elem(0)
	rec = recTvals{}
	if got := alive(); len(got) != 1 || got[0] != n-1 {
		t.Errorf("the last element keeps the values %v alive, want only %d", got, n-1)
	}
	if x.(*value).at != n-1 {
		t.Errorf("the last element is %d", x.(*value).at)
	}
	runtime.KeepAlive(w)
}
