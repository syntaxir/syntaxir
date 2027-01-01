package state

import (
	"testing"

	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// TestEngineValueItemAtOpensBoxes holds the instructions ITEMAT, with which the loops of the folds read their
// elements, and ELEMAT, which the loops of map and filter use: the elements of a list travel in boxes, and the
// function of the built-in is passed the ints themselves, by ITEMAT from either end. A compiled action expression opens a box where it reads a parameter, so the action expressions of the table above
// cannot show a primitive that passes the box.
func TestEngineValueItemAtOpensBoxes(t *testing.T) {
	prog := &SharedProgram{}
	InitSharedProgram(prog, compiletest.Program(t, "@start\nrule main = \"a\"\n", check.Options{}).Runtime())
	p := &Parser{Prog: prog, Input: NewInput(conform.BuiltinInput, input.Bytes)}
	c := &EvalCtx{P: p}
	one, _ := element(c, "list", 1)
	two, _ := element(c, "list", 2)
	list := c.ListNode([]*valueimpl.Node{one, two})
	for _, tc := range []struct {
		i     int
		right bool
		want  any
	}{{0, false, 1}, {1, false, 2}, {0, true, 2}, {1, true, 1}} {
		code := &ActionProgram{NA: 2, NN: 1, NS: 1, Names: []string{"foldl", "x"}, Code: []ActionInstr{
			{Op: TLocal, A: 1}, {Op: TItems}, {Op: TIntK, A: int32(tc.i)}, {Op: TItemAt, Dst: 1, C: int32(b2i(tc.right))}, {Op: TRet, A: 1}}}
		got, err := code.Eval(&EvalCtx{P: p, Locals: &Local{Name: "x", Val: list}})
		if err != nil || got != tc.want {
			t.Errorf("ITEMAT(%d, right=%v) = %#v, %v, want %#v", tc.i, tc.right, got, err, tc.want)
		}
	}
	for i, want := range []any{1, 2} {
		code := &ActionProgram{NA: 3, NN: 1, NS: 1, Names: []string{"map", "x"}, Code: []ActionInstr{
			{Op: TLocal, A: 1}, {Op: TItems}, {Op: TIntK, A: int32(i)}, {Op: TElemAt, Dst: 1, C: 2}, {Op: TRet, A: 1}}}
		got, err := code.Eval(&EvalCtx{P: p, Locals: &Local{Name: "x", Val: list}})
		if err != nil || got != want {
			t.Errorf("ELEMAT(%d) = %#v, %v, want %#v", i, got, err, want)
		}
	}
}
