package valueimpl

import (
	"fmt"
	"testing"
)

// BenchmarkLargeList measures what a persistent chunked list is for: the operations that a resumed
// Document run does to a long list. Replacing one element, and cutting the list at an element and
// joining its halves again (the edit of one element in the middle of the list), cost time and
// memory proportional to the length of a flat list, which has to be copied so that the lists of
// earlier parses keep their elements, and proportional to the height of the tree (a few nodes of
// at most 32 entries) for a chunked list. Reading by index is the price: a descent of the tree
// where the flat list takes one load. allocs/op and B/op are exact; ns/op needs a timing window.
func BenchmarkLargeList(b *testing.B) {
	for _, n := range []int{1_000, 100_000, 1_000_000} {
		list := elems(0, n)
		repl := &elem{v: -1}
		chunked := NewChunked(list)
		mid := n / 2
		b.Run(fmt.Sprintf("with/n=%d/flat", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c := make([]*elem, n)
				copy(c, list)
				c[mid] = repl
			}
		})
		b.Run(fmt.Sprintf("with/n=%d/chunked", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = chunked.With(mid, repl, shiftElem)
			}
		})
		b.Run(fmt.Sprintf("splitjoin/n=%d/flat", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c := make([]*elem, 0, n+1)
				c = append(c, list[:mid]...)
				c = append(c, repl)
				c = append(c, list[mid+1:]...)
			}
		})
		b.Run(fmt.Sprintf("splitjoin/n=%d/chunked", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				left, right := chunked.Split(mid, shiftElem)
				_, right = right.Split(1, shiftElem)
				_ = Join(Join(left, NewChunked([]*elem{repl}), shiftElem), right, shiftElem)
			}
		})
		var sink *elem
		b.Run(fmt.Sprintf("elem/n=%d/flat", n), func(b *testing.B) {
			i := 0
			for b.Loop() {
				sink = list[i]
				i = (i + 7919) % n
			}
		})
		b.Run(fmt.Sprintf("elem/n=%d/chunked", n), func(b *testing.B) {
			i := 0
			for b.Loop() {
				sink, _ = chunked.Elem(i)
				i = (i + 7919) % n
			}
		})
		_ = sink
	}
}
