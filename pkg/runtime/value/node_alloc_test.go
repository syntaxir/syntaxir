package value

import "testing"

// TestReadsDoNotAllocate pins that the readers of a handle allocate nothing, the iterator over the
// elements of a list included, for flat and chunked lists alike: a typed view reads through them,
// and record 082 has no read allocate.
func TestReadsDoNotAllocate(t *testing.T) {
	for _, chunked := range []bool{false, true} {
		root := chunkedTree(40, chunked)
		sink := 0
		read := func() {
			items, s := root.Elem(0), root.Elem(1)
			for i, e := range items.Elems() {
				sink += i + e.Start() + e.End() + len(e.Text())
			}
			xs := s.Field("xs")
			for i, e := range xs.Elems() {
				if e.IsValid() {
					sink += i + e.Start()
				}
			}
			sink += xs.Elem(3).End() + s.Field("n").Value().(int)
		}
		read()
		if n := testing.AllocsPerRun(20, read); n != 0 {
			t.Errorf("chunked %v: %v allocations per read", chunked, n)
		}
		_ = sink
	}
}
