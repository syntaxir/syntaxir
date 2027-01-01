package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/input"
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

// TestLoadActionElements checks that LoadAction keeps the registers of elements, which ELEMAT writes and KEEP and ENTER
// read, apart from those of values, and accepts LEAVE only after the ENTER of its range in the same body. Each rejected
// case differs from an accepted one in the one instruction that breaks the rule; such code would pass a box for the
// value it holds, or restore a range that nothing saved.
func TestLoadActionElements(t *testing.T) {
	in := func(op ActionOp, dst, a, b, c int32) bytecode.ActionInstr {
		return bytecode.ActionInstr{Op: uint8(op), Dst: dst, A: a, B: b, C: c}
	}
	// Registers: a0 a value, a1 and a2 elements; s0, s1 sequences; n0 index, n1 count, n2 and n3 the saved range, n4 and
	// n5 the index and the count of a second loop.
	loop := func(exit int32) bytecode.ActionInstr { return in(TLoop, exit, 0, 0, 1) }
	end := func(body int32) bytecode.ActionInstr { return in(TEndLoop, body, 0, 0, 1) }
	at := func(value, seq, index, elem int32) bytecode.ActionInstr { return in(TElemAt, value, seq, index, elem) }
	keep := func(elem int32) bytecode.ActionInstr { return in(TKeep, 0, elem, 0, 0) }
	enter := func(elem int32) bytecode.ActionInstr { return in(TEnter, 2, elem, 0, 3) }
	leave := func(a, b int32) bytecode.ActionInstr { return in(TLeave, 0, a, b, 0) }
	ret := in(TRet, 0, 0, 0, 0)
	for _, tc := range []struct {
		name string
		code []bytecode.ActionInstr
		want string // "" when LoadAction accepts the code
	}{
		{"keep in its loop", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), keep(1), end(1), ret}, ""},
		{"enter and leave in their loop", []bytecode.ActionInstr{loop(5), at(0, 0, 0, 1), enter(1), leave(2, 3), end(1), ret}, ""},
		{"keep in a nested loop", []bytecode.ActionInstr{loop(6), in(TLoop, 5, 1, 4, 5), at(0, 0, 0, 1), keep(1), in(TEndLoop, 2, 0, 4, 5), end(1), ret}, ""},
		{"two element registers", []bytecode.ActionInstr{loop(6), at(0, 0, 0, 1), at(0, 1, 0, 2), keep(1), keep(2), end(1), ret}, ""},
		// The run checks the index of ELEMAT, so the loader leaves where it stands free.
		{"elements outside a loop", []bytecode.ActionInstr{at(0, 0, 0, 1), keep(1), enter(1), ret}, ""},
		{"element by another index", []bytecode.ActionInstr{loop(4), at(0, 0, 4, 1), keep(1), end(1), ret}, ""},
		{"body writes the sequence", []bytecode.ActionInstr{loop(5), in(TMoveS, 0, 1, 0, 0), at(0, 0, 0, 1), keep(1), end(1), ret}, ""},
		{"register that no ELEMAT writes", []bytecode.ActionInstr{loop(3), keep(1), end(1), ret}, ""},

		{"return of an element", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), keep(1), end(1), in(TRet, 0, 1, 0, 0)}, "for a value"},
		{"keep of a value", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), keep(0), end(1), ret}, "for a value"},
		{"enter of a value", []bytecode.ActionInstr{loop(5), at(0, 0, 0, 1), enter(0), leave(2, 3), end(1), ret}, "for a value"},
		{"push of an element", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), in(TPush, 0, 1, 0, 0), end(1), ret}, "for a value"},
		{"copy of an element", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), in(TMoveA, 0, 1, 0, 0), end(1), ret}, "for a value"},
		{"value in the register of an element", []bytecode.ActionInstr{loop(4), at(1, 0, 0, 1), keep(1), end(1), ret}, "for a value"},
		{"value written over an element", []bytecode.ActionInstr{loop(5), at(0, 0, 0, 1), in(TCap, 1, 0, 0, 0), keep(1), end(1), ret}, "for a value"},
		{"leave outside a loop", []bytecode.ActionInstr{leave(2, 3), ret}, "without an ENTER"},
		{"leave without an enter", []bytecode.ActionInstr{loop(3), leave(2, 3), end(1), ret}, "without an ENTER"},
		{"leave before its enter", []bytecode.ActionInstr{loop(5), at(0, 0, 0, 1), leave(2, 3), enter(1), end(1), ret}, "without an ENTER"},
		{"leave of other registers", []bytecode.ActionInstr{loop(5), at(0, 0, 0, 1), enter(1), leave(3, 2), end(1), ret}, "without an ENTER"},
		{"enter of an earlier loop", []bytecode.ActionInstr{loop(4), at(0, 0, 0, 1), enter(1), end(1), loop(7), leave(2, 3), end(5), ret}, "without an ENTER"},
		{"saved range written again", []bytecode.ActionInstr{loop(6), at(0, 0, 0, 1), enter(1), in(TIntK, 2, 1, 0, 0), leave(2, 3), end(1), ret}, "without an ENTER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := bytecode.Action{Regs: [4]int{3, 6, 2, 1}, Names: []int{0}, Code: tc.code}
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

// TestHullTakesItsOwnElements checks that HULL makes each list of the elements gathered since its mark, which it takes
// off the stack: no instruction names a slice of them, so two lists never hold the same one, and the elements of a list
// that a reader reads stay those of that list.
func TestHullTakesItsOwnElements(t *testing.T) {
	prog := &SharedProgram{}
	InitSharedProgram(prog, compiletest.Program(t, "@start\nrule main = \"a\"\n", check.Options{}).Runtime())
	p := &Parser{Prog: prog, Input: NewInput("a", input.Bytes)}
	// mark; push 1; list; push the list and 2; list; a second list of nothing, pushed on neither.
	code := &ActionProgram{NA: 4, NN: 1, Names: []string{"list"}, Consts: []any{1, 2}, Code: []ActionInstr{
		{Op: TKids}, {Op: TConst}, {Op: TPush}, {Op: THull, Dst: 1},
		{Op: TPush, A: 1}, {Op: TConst, Dst: 2, A: 1}, {Op: TPush, A: 2}, {Op: THull, Dst: 3},
		{Op: THull, Dst: 1}, {Op: TRet, A: 3}}}
	got, err := code.Eval(&EvalCtx{P: p})
	if err != nil {
		t.Fatal(err)
	}
	if s := engineMemberCanon(got); s != "[[1], 2]" {
		t.Errorf("the lists are %s, want [[1], 2]", s)
	}
	if len(p.KidStack) != 0 {
		t.Errorf("%d elements stay gathered", len(p.KidStack))
	}
}
