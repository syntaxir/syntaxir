package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestLoadActionLoops checks that LoadAction accepts counted loops and rejects every other way back:
// a backward jump, a loop end that does not match its loop, a jump into a loop's body, a body that
// writes its loop's index or count, and loops that do not nest. Each rejected case differs from an
// accepted one in the one instruction that breaks the rule.
func TestLoadActionLoops(t *testing.T) {
	in := func(op ActionOp, dst, a, b, c int32) bytecode.ActionInstr {
		return bytecode.ActionInstr{Op: uint8(op), Dst: dst, A: a, B: b, C: c}
	}
	loop := func(exit, index, count int32) bytecode.ActionInstr { return in(TLoop, exit, 0, index, count) }
	end := func(body, index, count int32) bytecode.ActionInstr { return in(TEndLoop, body, 0, index, count) }
	set := func(r int32) bytecode.ActionInstr { return in(TIntK, r, 1, 0, 0) }
	ret := in(TRet, 0, 0, 0, 0)
	for _, tc := range []struct {
		name string
		code []bytecode.ActionInstr
		want string // "" when LoadAction accepts the code
	}{
		{"loop", []bytecode.ActionInstr{loop(3, 0, 1), set(2), end(1, 0, 1), ret}, ""},
		{"empty body", []bytecode.ActionInstr{loop(2, 0, 1), end(1, 0, 1), ret}, ""},
		{"nested loops", []bytecode.ActionInstr{loop(5, 0, 1), loop(4, 2, 3), set(4), end(2, 2, 3), end(1, 0, 1), ret}, ""},
		{"loops one after another", []bytecode.ActionInstr{loop(2, 0, 1), end(1, 0, 1), loop(4, 0, 1), end(3, 0, 1), ret}, ""},
		{"jump out of a body", []bytecode.ActionInstr{loop(3, 0, 1), in(TJump, 4, 0, 0, 0), end(1, 0, 1), ret, ret}, ""},
		{"jump to a body's end", []bytecode.ActionInstr{loop(3, 0, 1), in(TJump, 2, 0, 0, 0), end(1, 0, 1), ret}, ""},
		{"index set before the loop", []bytecode.ActionInstr{set(0), loop(4, 0, 1), set(2), end(2, 0, 1), ret}, ""},

		{"backward jump", []bytecode.ActionInstr{set(2), in(TJump, 0, 0, 0, 0), ret}, "back to"},
		{"jump to itself", []bytecode.ActionInstr{in(TJumpF, 0, 2, 0, 0), ret}, "back to"},
		{"loop end with another index", []bytecode.ActionInstr{loop(3, 0, 1), set(2), end(1, 2, 1), ret}, "no matching end"},
		{"loop end with another count", []bytecode.ActionInstr{loop(3, 0, 1), set(2), end(1, 0, 2), ret}, "no matching end"},
		{"loop end to another place", []bytecode.ActionInstr{loop(3, 0, 1), set(2), end(2, 0, 1), ret}, "no matching end"},
		{"index register as count", []bytecode.ActionInstr{loop(3, 0, 0), set(2), end(1, 0, 0), ret}, "no matching end"},
		{"loop exit not after its end", []bytecode.ActionInstr{loop(2, 0, 1), set(2), end(1, 0, 1), ret}, "no matching end"},
		{"loop end without a loop", []bytecode.ActionInstr{set(2), set(2), end(1, 0, 1), ret}, "without a loop"},
		{"jump into a body", []bytecode.ActionInstr{in(TJump, 2, 0, 0, 0), loop(4, 0, 1), set(2), end(2, 0, 1), ret}, "into the loop"},
		{"body writes the index", []bytecode.ActionInstr{loop(3, 0, 1), set(0), end(1, 0, 1), ret}, "writes the index or count"},
		{"body writes the count", []bytecode.ActionInstr{loop(3, 0, 1), set(1), end(1, 0, 1), ret}, "writes the index or count"},
		{"inner loop reuses the index", []bytecode.ActionInstr{loop(4, 0, 1), loop(3, 0, 2), end(2, 0, 2), end(1, 0, 1), ret}, "writes the index or count"},
		{"loops that overlap", []bytecode.ActionInstr{loop(4, 0, 1), loop(5, 2, 3), set(4), end(1, 0, 1), end(2, 2, 3), ret}, "do not nest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := bytecode.Action{Regs: [4]int{1, 5, 1, 1}, Code: tc.code}
			_, err := LoadAction(&x, nil, 0, ActionTypes{})
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("rejected: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// TestLoadActionElements checks that LoadAction accepts KEEP and ENTER of an element only where the
// index is below the length of the sequence (in the body of the loop over that sequence, which does
// not write it), and LEAVE only after the ENTER of its range in the same body. Each rejected case
// differs from an accepted one in the one instruction that breaks the rule; such code would index a
// sequence out of range or restore a range that nothing saved.
func TestLoadActionElements(t *testing.T) {
	in := func(op ActionOp, dst, a, b, c int32) bytecode.ActionInstr {
		return bytecode.ActionInstr{Op: uint8(op), Dst: dst, A: a, B: b, C: c}
	}
	// Registers: s0, s1 sequences; n0 index, n1 count, n2 and n3 the saved range, n4 another integer.
	loop := func(exit int32) bytecode.ActionInstr { return in(TLoop, exit, 0, 0, 1) }
	end := func(body int32) bytecode.ActionInstr { return in(TEndLoop, body, 0, 0, 1) }
	keep := func(seq, index int32) bytecode.ActionInstr { return in(TKeep, 0, seq, index, 0) }
	enter := func(seq, index int32) bytecode.ActionInstr { return in(TEnter, 2, seq, index, 3) }
	leave := func(a, b int32) bytecode.ActionInstr { return in(TLeave, 0, a, b, 0) }
	ret := in(TRet, 0, 0, 0, 0)
	for _, tc := range []struct {
		name string
		code []bytecode.ActionInstr
		want string // "" when LoadAction accepts the code
	}{
		{"keep in its loop", []bytecode.ActionInstr{loop(3), keep(0, 0), end(1), ret}, ""},
		{"enter and leave in their loop", []bytecode.ActionInstr{loop(4), enter(0, 0), leave(2, 3), end(1), ret}, ""},
		{"keep in a nested loop", []bytecode.ActionInstr{loop(5), in(TLoop, 4, 1, 4, 5), keep(0, 0), in(TEndLoop, 2, 0, 4, 5), end(1), ret}, ""},
		{"other sequence written outside the loop", []bytecode.ActionInstr{in(TMoveS, 1, 0, 0, 0), loop(4), keep(0, 0), end(2), ret}, ""},

		{"keep outside a loop", []bytecode.ActionInstr{keep(0, 0), ret}, "outside a loop"},
		{"enter outside a loop", []bytecode.ActionInstr{enter(0, 0), ret}, "outside a loop"},
		{"keep of another sequence", []bytecode.ActionInstr{loop(3), keep(1, 0), end(1), ret}, "outside a loop"},
		{"keep by another index", []bytecode.ActionInstr{loop(3), keep(0, 4), end(1), ret}, "outside a loop"},
		{"keep after the loop", []bytecode.ActionInstr{loop(2), end(1), keep(0, 0), ret}, "outside a loop"},
		{"keep in a loop over another sequence", []bytecode.ActionInstr{in(TLoop, 3, 1, 0, 1), keep(0, 0), end(1), ret}, "outside a loop"},
		{"body writes the sequence", []bytecode.ActionInstr{loop(4), in(TMoveS, 0, 1, 0, 0), keep(0, 0), end(1), ret}, "writes the sequence"},
		{"nested loop writes the sequence", []bytecode.ActionInstr{loop(6), keep(0, 0), in(TLoop, 5, 1, 4, 5), in(TMoveS, 0, 1, 0, 0), in(TEndLoop, 3, 0, 4, 5), end(1), ret}, "writes the sequence"},
		{"leave outside a loop", []bytecode.ActionInstr{leave(2, 3), ret}, "without an ENTER"},
		{"leave without an enter", []bytecode.ActionInstr{loop(3), leave(2, 3), end(1), ret}, "without an ENTER"},
		{"leave before its enter", []bytecode.ActionInstr{loop(4), leave(2, 3), enter(0, 0), end(1), ret}, "without an ENTER"},
		{"leave of other registers", []bytecode.ActionInstr{loop(4), enter(0, 0), leave(3, 2), end(1), ret}, "without an ENTER"},
		{"enter of an earlier loop", []bytecode.ActionInstr{loop(3), enter(0, 0), end(1), loop(6), leave(2, 3), end(4), ret}, "without an ENTER"},
		{"saved range written again", []bytecode.ActionInstr{loop(5), enter(0, 0), in(TIntK, 2, 1, 0, 0), leave(2, 3), end(1), ret}, "without an ENTER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := bytecode.Action{Regs: [4]int{1, 6, 2, 1}, Code: tc.code}
			_, err := LoadAction(&x, nil, 0, ActionTypes{})
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("rejected: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// TestLoadActionHulls checks that LoadAction accepts HULL only just after the ABOVE that gathers its
// elements, with no jump between them. In the rejected cases a list or a tuple would keep a slice of
// elements that another value holds, or that a run of its ABOVE did not make.
func TestLoadActionHulls(t *testing.T) {
	in := func(op ActionOp, dst, a, b, c int32) bytecode.ActionInstr {
		return bytecode.ActionInstr{Op: uint8(op), Dst: dst, A: a, B: b, C: c}
	}
	above := func(seq int32) bytecode.ActionInstr { return in(TAbove, seq, 2, 0, 0) }
	hull := func(dst, seq int32) bytecode.ActionInstr { return in(THull, dst, seq, 0, 0) }
	items := in(TItems, 0, 0, 0, 0)
	move := func(dst, src int32) bytecode.ActionInstr { return in(TMoveS, dst, src, 0, 0) }
	// A loop over s1 with index n0 and count n1.
	loop := func(exit int32) bytecode.ActionInstr { return in(TLoop, exit, 1, 0, 1) }
	end := func(body int32) bytecode.ActionInstr { return in(TEndLoop, body, 0, 0, 1) }
	jumpF := func(to int32) bytecode.ActionInstr { return in(TJumpF, to, 3, 0, 0) }
	ret := in(TRet, 0, 0, 0, 0)
	for _, tc := range []struct {
		name string
		code []bytecode.ActionInstr
		want string // "" when LoadAction accepts the code
	}{
		{"gathered elements", []bytecode.ActionInstr{above(0), hull(0, 0), ret}, ""},
		{"tuple of gathered elements", []bytecode.ActionInstr{above(0), in(THull, 0, 0, 1, 0), ret}, ""},
		{"two lists of their own elements", []bytecode.ActionInstr{above(0), hull(0, 0), above(0), hull(1, 0), ret}, ""},
		{"a list in each pass of a loop", []bytecode.ActionInstr{loop(4), above(0), hull(0, 0), end(1), ret}, ""},
		{"jump to the ABOVE", []bytecode.ActionInstr{jumpF(2), items, above(0), hull(0, 0), ret}, ""},
		{"jump past the HULL", []bytecode.ActionInstr{jumpF(3), above(0), hull(0, 0), ret}, ""},

		{"items of a list", []bytecode.ActionInstr{items, hull(0, 0), ret}, "without an ABOVE"},
		{"first instruction", []bytecode.ActionInstr{hull(0, 0), ret}, "without an ABOVE"},
		{"second list of the same elements", []bytecode.ActionInstr{above(0), hull(0, 0), hull(1, 0), ret}, "without an ABOVE"},
		{"second list of a copied register", []bytecode.ActionInstr{above(0), move(1, 0), above(0), hull(0, 0), hull(1, 1), ret}, "without an ABOVE"},
		{"copied register", []bytecode.ActionInstr{above(0), move(1, 0), hull(0, 1), ret}, "without an ABOVE"},
		{"elements of another register", []bytecode.ActionInstr{items, above(1), hull(0, 0), ret}, "without an ABOVE"},
		{"the same elements in each pass of a loop", []bytecode.ActionInstr{above(0), loop(4), hull(0, 0), end(2), ret}, "without an ABOVE"},
		{"jump past the ABOVE", []bytecode.ActionInstr{items, jumpF(3), above(0), hull(0, 0), ret}, "past the ABOVE"},
		{"unconditional jump past the ABOVE", []bytecode.ActionInstr{items, in(TJump, 3, 0, 0, 0), above(0), hull(0, 0), ret}, "past the ABOVE"},
		{"loop exit to the HULL", []bytecode.ActionInstr{above(0), loop(3), end(2), hull(0, 0), ret}, "past the ABOVE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := bytecode.Action{Regs: [4]int{2, 4, 2, 0}, Names: []int{0}, Code: tc.code}
			_, err := LoadAction(&x, []string{"list"}, 0, ActionTypes{})
			switch {
			case tc.want == "" && err != nil:
				t.Fatalf("rejected: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}
