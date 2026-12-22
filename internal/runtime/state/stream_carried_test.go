package state

import (
	"strings"
	"testing"
)

// The bindings that the elements of a stream make in the start rule's scope outlive the commits, so a
// split of the chunks keeps counted what the start rule's environment holds beyond the one at the start
// of the repetition, each string by its value (spec/runtime/streaming.md, Memory): a string copied from
// the input, a literal, which takes no storage of its own, and one string that two slots share, counted
// for each slot. The values built before the repetition stay counted for the whole stream.
func TestStreamCarriedBindings(t *testing.T) {
	long := strings.Repeat("a", 500)
	for _, c := range []struct {
		name  string
		binds [][2]any
		want  uint64
	}{
		{"copied", [][2]any{{0, long}}, envNodeBytes + 500},
		{"literal", [][2]any{{0, "lit"}}, envNodeBytes + 3},
		{"shared", [][2]any{{0, long}, {1, long}}, envNodeBytes + 1000},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := memoryParser(t)
			p.Env = NewEnv([]any{"", "", 0}, 0)
			p.envLevels = 0
			p.chargeValueBytes(300) // the values of the start rule before the repetition
			p.StartStream()
			start := p.Control.MemoryUsed()
			// The element charges the copy of the text that it binds, as text() and a rebind do.
			for _, b := range c.binds {
				if s := b[1].(string); s == long && b[0] == 0 {
					p.chargeValueBytes(len(s))
				}
				p.Bind(b[0].(int), b[1])
			}
			p.chargeValueBytes(640)
			values := p.Control.MemoryUsed() - start
			p.splitChunks()
			if p.Control.carried != c.want {
				t.Fatalf("the split counts %d bytes of bindings, want %d", p.Control.carried, c.want)
			}
			if used := p.Control.MemoryUsed(); used != start+values {
				t.Fatalf("the split changes the count by %d", int64(used)-int64(start+values))
			}
			// A later element binds nothing: its split counts the same bindings.
			p.chargeValueBytes(320)
			p.splitChunks()
			if p.Control.carried != c.want {
				t.Fatalf("a split that binds nothing counts %d bytes of bindings, want %d", p.Control.carried, c.want)
			}
			// Past every holder, the prune returns the values but for the bindings and the prefix.
			p.Control.releaseRetired(1 << 30)
			if used := p.Control.MemoryUsed(); used != start+c.want {
				t.Fatalf("after the prune the count is %d past the start, want the %d of the bindings", int64(used)-int64(start), c.want)
			}
			if p.Control.prefix != 300 {
				t.Fatalf("the prefix keeps %d bytes, want 300", p.Control.prefix)
			}
			// An element that binds the slots back lets the environment before and its strings go at its
			// split, and the copy of the environment that it made takes their place.
			before := p.Control.MemoryUsed()
			for _, b := range c.binds {
				p.Bind(b[0].(int), "")
			}
			p.splitChunks()
			p.Control.releaseRetired(1 << 30)
			if p.Control.carried != envNodeBytes {
				t.Fatalf("after the slots are bound back the count holds %d bytes of bindings, want the %d of the environment", p.Control.carried, envNodeBytes)
			}
			if want := before + envNodeBytes - c.want; p.Control.MemoryUsed() != want {
				t.Fatalf("binding the slots back changes the count by %d, want %d", int64(p.Control.MemoryUsed())-int64(before), int64(envNodeBytes)-int64(c.want))
			}
		})
	}
}
