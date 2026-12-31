package libgo

import (
	"math/rand"
	"testing"
	"unicode/utf8"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestStreamPruneWindowInUnits checks that a stream drops what it keeps about the input before a commit point at
// the first one at least 1,024 position units past the last that did, whatever the size of its characters: the
// floor of the memo after each commit is that of a count of the characters of the input.
func TestStreamPruneWindowInUnits(t *testing.T) {
	pieces := []string{"a", "é", "日", "𝄞", "\xff", "\n"}
	for seed := range int64(60) {
		rng := rand.New(rand.NewSource(seed))
		text := []byte{}
		var bounds []int
		// Long runs of characters of one size reach the window at each number of bytes from 1 to 4 a unit.
		for len(bounds) < 9000 {
			from := rng.Intn(len(pieces))
			mixed := rng.Intn(2) == 0
			for range 1 + rng.Intn(3000) {
				i := from
				if mixed {
					i = rng.Intn(len(pieces))
				}
				bounds = append(bounds, len(text))
				text = append(text, pieces[i]...)
			}
		}
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			p := streamWindow(string(text), unit, true)
			floor, prunes := 0, 0
			for i := 0; i < len(bounds); i += 1 + rng.Intn(1+rng.Intn(400)) {
				pos := bounds[i]
				storeDraft(&p.memo.memoTable, draftAt[*valueimpl.Node](pos, nil, true, pos, false), memoKey{}, 0, 0)
				p.streamCommit(pos)
				units := pos - floor
				if unit == sxirinput.CodePoints {
					units = utf8.RuneCount(text[floor:pos])
				}
				if units >= 1024 {
					floor = pos
					prunes++
				}
				if p.memo.base != floor {
					t.Fatalf("seed %d, %s: the commit at %d leaves the floor at %d, want %d", seed, unit, pos, p.memo.base, floor)
				}
			}
			if prunes < 4 {
				t.Fatalf("seed %d, %s: %d prunes", seed, unit, prunes)
			}
		}
	}
}

// TestClearSpareStops checks what clearSpare clears by the elements themselves, since clear is one statement
// however long it runs: a small room is cleared whole, and a room that was once deep is let go without a write to
// it.
func TestClearSpareStops(t *testing.T) {
	for _, c := range []struct {
		used, room int
		written    bool
	}{{0, mapRoomKept, true}, {500, 1024, true}, {0, mapRoomKept + 1, false}, {100, 100_000, false}, {30_000, 100_000, true}} {
		room := make([]int, c.room)
		for i := range room {
			room[i] = i + 1
		}
		got, steps := clearSpare(room[:c.used])
		if len(got) != c.used || c.used > 0 && got[c.used-1] != c.used {
			t.Fatalf("%+v: the elements in use change", c)
		}
		for i, v := range got[len(got):cap(got)] {
			if v != 0 {
				t.Fatalf("%+v: the element %d of the room stays", c, i)
			}
		}
		for i := c.used; i < c.room; i++ {
			if (room[i] == 0) != c.written {
				t.Fatalf("%+v: the element %d is %d", c, i, room[i])
			}
		}
		if want := map[bool]int{true: c.room - c.used, false: c.used}[c.written]; steps != want {
			t.Errorf("%+v: %d steps, want %d", c, steps, want)
		}
	}
}
