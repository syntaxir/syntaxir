package vm

import (
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestRunStack checks that the runs of the iterative model stay where they are while runs above them
// are pushed and popped across chunks, that popping returns to the run below, that each new chunk is
// counted once in memory, and that clearing the inactive runs keeps those in use.
func TestRunStack(t *testing.T) {
	var s runStack
	var mem uint64
	rules := make([]state.Rule, 1000)
	var held []*flowFrame
	for i := range rules {
		f := s.push(&mem)
		f.r = &rules[i]
		held = append(held, f)
	}
	per := uint64(unsafe.Sizeof(flowFrame{})) + 2*uint64(unsafe.Sizeof(iframe(nil)))
	var want uint64
	for _, c := range s.chunks {
		want += uint64(len(c)) * per
	}
	if mem != want || len(s.chunks[0]) != minRunChunk || len(s.chunks[len(s.chunks)-1]) != maxRunChunk {
		t.Fatalf("counted %d bytes for chunks of %d bytes, first chunk %d runs, last %d", mem, want, len(s.chunks[0]), len(s.chunks[len(s.chunks)-1]))
	}
	for i := len(rules) - 1; i >= 0; i-- {
		if f := s.last(); f != held[i] || f.r != &rules[i] {
			t.Fatalf("run %d moved or changed", i)
		}
		if i == 500 {
			s.clearInactive()
			if held[501].r != nil || held[999].r != nil || held[500].r != &rules[500] || held[0].r != &rules[0] {
				t.Fatal("clearing the inactive runs cleared a run in use or kept one above")
			}
		}
		s.pop()
	}
	if s.cur != 0 || s.top != 0 {
		t.Fatalf("the empty stack is at chunk %d top %d", s.cur, s.top)
	}
	before := mem
	for range rules {
		s.push(&mem)
	}
	if mem != before {
		t.Fatal("pushing into chunks taken before counted them again")
	}
}
