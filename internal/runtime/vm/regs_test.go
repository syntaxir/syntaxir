package vm

import (
	"math/rand/v2"
	"testing"
	"unsafe"
)

// TestBankPushRelease checks that releasing the files of a bank by their sizes, in the reverse
// order of their pushes, returns the bank to where it was before each push, across chunks taken,
// taken again and replaced by larger ones, and that a file never overlaps a file below it.
func TestBankPushRelease(t *testing.T) {
	chunk := MinRegChunkBytes / int(unsafe.Sizeof(0))
	rng := rand.New(rand.NewPCG(1, 2))
	var b bank[int]
	type pushed struct {
		file     []int
		cur, top int // the bank before the push
		mark     int
	}
	var stack []pushed
	mark := 0
	for step := range 20000 {
		if len(stack) > 0 && (rng.IntN(2) == 0 || len(stack) > 200) {
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for i, v := range f.file {
				if v != f.mark {
					t.Fatalf("step %d: slot %d of a file holds %d, want %d: a later file overlapped it", step, i, v, f.mark)
				}
			}
			b.release(len(f.file))
			if b.cur != f.cur || b.top != f.top || len(b.chunks) > 0 && &b.c[0] != &b.chunks[b.cur][0] {
				t.Fatalf("step %d: released to chunk %d top %d, want chunk %d top %d", step, b.cur, b.top, f.cur, f.top)
			}
			continue
		}
		n := 1 + rng.IntN(chunk/8)
		if rng.IntN(50) == 0 {
			n = chunk + rng.IntN(chunk) // a file larger than a chunk takes a chunk of its own size
		}
		mark++
		f := pushed{cur: b.cur, top: b.top, mark: mark}
		f.file = b.push(n)
		if len(f.file) != n || cap(f.file) != n {
			t.Fatalf("step %d: a file of %d slots has length %d and capacity %d", step, n, len(f.file), cap(f.file))
		}
		for i := range f.file {
			f.file[i] = mark
		}
		stack = append(stack, f)
	}
	for len(stack) > 0 {
		b.release(len(stack[len(stack)-1].file))
		stack = stack[:len(stack)-1]
	}
	if b.cur != 0 || b.top != 0 {
		t.Fatalf("the empty bank is at chunk %d top %d", b.cur, b.top)
	}
	if e := b.push(0); len(e) != 0 || b.top != 0 {
		t.Fatal("an empty file changed the bank")
	}
	b.release(0)
	if b.cur != 0 || b.top != 0 {
		t.Fatal("releasing an empty file changed the bank")
	}
}
