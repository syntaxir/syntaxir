package vm

import (
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestFuseRuns checks that fuse gives each run of fusions its fused operation, and that it matches
// the operations as decoded, so that an instruction inside a run still begins the run it begins.
func TestFuseRuns(t *testing.T) {
	for _, f := range fusions {
		code := make([]xins, len(f.ops)+1)
		for i, op := range f.ops {
			code[i].op = op
		}
		code[len(f.ops)].op = bytecode.FlowJump
		fuse(code)
		if code[0].op != f.op {
			t.Errorf("fuse(%v) begins with %d, want %d", f.ops, code[0].op, f.op)
		}
	}
	code := []xins{{op: bytecode.FlowPos}, {op: bytecode.FlowMarkPos}, {op: opEqW}, {op: bytecode.FlowJumpFalse}}
	fuse(code)
	if code[0].op != opPosMarkPosEqWJumpFalse || code[1].op != bytecode.FlowMarkPos || code[2].op != opEqWJumpFalse || code[3].op != bytecode.FlowJumpFalse {
		t.Errorf("fuse of POS, MARKPOS, EQW, JUMPFALSE = %d %d %d %d, want %d %d %d %d", code[0].op, code[1].op, code[2].op, code[3].op,
			opPosMarkPosEqWJumpFalse, bytecode.FlowMarkPos, opEqWJumpFalse, bytecode.FlowJumpFalse)
	}
}

// TestFusedWords runs bodies whose instructions the decoder fuses and checks what they leave in
// their registers, and that a jump into a fused run runs the rest of the run alone.
func TestFusedWords(t *testing.T) {
	if !fuseInstructions {
		t.Skip("the reference build fuses no instructions")
	}
	p := stateBudgetParser(runtime.Limits{})
	p.Pos = 3
	eq := func(a, b int, op bytecode.FlowOp) []bytecode.FlowInstr {
		return []bytecode.FlowInstr{
			flowConst(0, a),
			flowConst(1, b),
			{Op: bytecode.FlowEq, Dst: []int{2}, Args: []int{0, 1}},
			{Op: op, Args: []int{2}, Target: 6},
			flowConst(3, 1), // fell through
			bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
			flowConst(3, 2), // jumped
			bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
		}
	}
	for _, c := range []struct {
		name string
		code []bytecode.FlowInstr
		want int
	}{
		{"EQ, JUMPFALSE equal", eq(4, 4, bytecode.FlowJumpFalse), 1},
		{"EQ, JUMPFALSE different", eq(4, 5, bytecode.FlowJumpFalse), 2},
		{"EQ, JUMPTRUE equal", eq(4, 4, bytecode.FlowJumpTrue), 2},
		{"EQ, JUMPTRUE different", eq(4, 5, bytecode.FlowJumpTrue), 1},
	} {
		xf := decodeFlow(&Program{}, &bytecode.Flow{Regs: 4, Code: c.code})
		if op := xf.code[xf.pcs[2]].op; op != opEqWJumpFalse && op != opEqWJumpTrue {
			t.Fatalf("%s: the EQ decodes to %d, not a fused operation", c.name, op)
		}
		if got := runFlowBody(t, p, 4, c.code...).word(3); got != c.want {
			t.Errorf("%s: register 3 = %d, want %d", c.name, got, c.want)
		}
	}
	add := []bytecode.FlowInstr{
		{Op: bytecode.FlowPos, Dst: []int{0}},
		flowConst(1, 5),
		{Op: bytecode.FlowAdd, Dst: []int{2}, Args: []int{0, 1}},
		{Op: bytecode.FlowReturnFail},
	}
	if xf := decodeFlow(&Program{}, &bytecode.Flow{Regs: 3, Code: add}); xf.code[0].op != opPosConstW || xf.code[1].op != opConstWAdd {
		t.Fatalf("POS, CONST, ADD decode to %d %d, want %d %d", xf.code[0].op, xf.code[1].op, opPosConstW, opConstWAdd)
	}
	if got := runFlowBody(t, p, 3, add...).word(2); got != 8 {
		t.Errorf("POS, CONST 5, ADD at position 3 = %d, want 8", got)
	}
	// From the CONST, inside the run of the POS: register 0 keeps what set gives it.
	fr := runFlowFrom(t, p, 3, 1, func(fr *flowRun) { fr.w[fr.xf.slots[0][bankWord]] = 10 }, add...)
	if got := fr.word(2); got != 15 {
		t.Errorf("CONST 5, ADD from the CONST with register 0 = 10: %d, want 15", got)
	}
}
