package vm

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/program"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestFlowFixedExpectations checks that the expectation IDs of Flow bodies count the fixed
// expectations of the parser's table as the module format says: a module file stores the IDs, and
// the VM passes them to the parser as they are.
func TestFlowFixedExpectations(t *testing.T) {
	if bytecode.FixedExps != int(program.NumFixedDescs) {
		t.Fatalf("bytecode.FixedExps = %d; the parser has %d fixed expectations", bytecode.FixedExps, program.NumFixedDescs)
	}
}

// runFlowBody runs the hand-built Flow body code on p until it returns, and returns the run, whose
// registers stay in the register files of p's machine.
func runFlowBody(t *testing.T, p *state.Parser, regs int, code ...bytecode.FlowInstr) *flowRun {
	t.Helper()
	return runFlowFrom(t, p, regs, 0, nil, code...)
}

// runFlowFrom runs the hand-built Flow body code on p from the instruction start, with the registers
// that set writes first, until it returns, and returns the run. The instructions before start give
// the registers that set writes their types.
func runFlowFrom(t *testing.T, p *state.Parser, regs, start int, set func(fr *flowRun), code ...bytecode.FlowInstr) *flowRun {
	t.Helper()
	xf := decodeFlow(&Program{}, &bytecode.Flow{Regs: regs, Code: code})
	fr := &flowRun{xf: xf, pc: int(xf.pcs[start])}
	machineOf(p).regs.push(fr, xf)
	if set != nil {
		set(fr)
	}
	if (&Program{}).runFlow(p, fr) {
		t.Fatal("the body stopped at a CALL")
	}
	return fr
}

// word returns the word that register r of the run fr holds.
func (fr *flowRun) word(r int) int { return fr.w[fr.xf.slots[r][bankWord]] }

// expIDs returns the expectations that register r of the run fr holds.
func (fr *flowRun) expIDs(r int) []state.ExpID { return fr.e[fr.xf.slots[r][bankExps]] }

func flowConst(dst int, v any) bytecode.FlowInstr {
	return bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{dst}, Imm: v}
}

// TestFlowRecoveredErrorCount checks RECLEN and RESTORE on the recovered errors directly: in a framed
// body they run only around a lookahead, whose end drops the errors recovered inside it as well, so
// a parse cannot tell a RESTORE that keeps them from one that drops them.
func TestFlowRecoveredErrorCount(t *testing.T) {
	p := stateBudgetParser(runtime.Limits{})
	errs := []*value.SyntaxError{{Pos: 0}, {Pos: 1}, {Pos: 2}}
	for _, e := range errs {
		p.PushRecovered(e)
	}
	p.Pos = 5
	fr := runFlowBody(t, p, 5,
		flowConst(1, 1),
		flowConst(2, 1),
		bytecode.FlowInstr{Op: bytecode.FlowRecLen, Dst: []int{0}},
		bytecode.FlowInstr{Op: bytecode.FlowRestore, Args: []int{1, 2}},
		bytecode.FlowInstr{Op: bytecode.FlowRecLen, Dst: []int{3}},
		bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
	)
	if got := fr.word(0); got != 3 {
		t.Errorf("RECLEN before RESTORE = %v, want 3", got)
	}
	if got := fr.word(3); got != 1 {
		t.Errorf("RECLEN after RESTORE = %v, want 1", got)
	}
	if p.Pos != 1 {
		t.Errorf("position after RESTORE = %d, want 1", p.Pos)
	}
	if got := p.RecoveredErrors(); len(got) != 1 || got[0] != errs[0] {
		t.Errorf("recovered errors after RESTORE = %v, want the first one", got)
	}
}

// TestFlowKeepCopies checks that KEEP returns the expectations in storage of the parser's own: the
// expectations of a failed recovery body sit in the record that the skip goes on to overwrite, so a
// result that shared the argument's storage would change with it. Keeping the same expectations
// again returns the same storage (state.Parser.Keep).
func TestFlowKeepCopies(t *testing.T) {
	p := stateBudgetParser(runtime.Limits{})
	exps := []state.ExpID{7, 9}
	// The ISOLATE and UNISOLATE give register 0 the type of expectations, which set fills.
	set := func(fr *flowRun) { fr.e[fr.xf.slots[0][bankExps]] = exps }
	fr := runFlowFrom(t, p, 6, 2, set,
		bytecode.FlowInstr{Op: bytecode.FlowIsolate, Dst: []int{3}},
		bytecode.FlowInstr{Op: bytecode.FlowUnisolate, Dst: []int{5, 0}, Args: []int{3}},
		bytecode.FlowInstr{Op: bytecode.FlowKeep, Dst: []int{1}, Args: []int{0}},
		bytecode.FlowInstr{Op: bytecode.FlowKeep, Dst: []int{2}, Args: []int{0}},
		bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
	)
	kept, again := fr.expIDs(1), fr.expIDs(2)
	exps[0], exps[1] = 1, 2
	if len(kept) != 2 || kept[0] != 7 || kept[1] != 9 {
		t.Errorf("KEEP = %v after the argument changed, want [7 9]", kept)
	}
	if len(again) != 2 || &again[0] != &kept[0] {
		t.Errorf("KEEP of the same expectations again did not return the kept storage")
	}
	if fr := runFlowBody(t, p, 2,
		flowConst(0, nil),
		bytecode.FlowInstr{Op: bytecode.FlowKeep, Dst: []int{1}, Args: []int{0}},
		bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
	); fr.expIDs(1) != nil {
		t.Errorf("KEEP of no expectations = %v, want nil", fr.expIDs(1))
	}
}

// TestFlowNullEqualsNilNode checks EQ and NE of the null value with a node register: the null value
// of a node is the null node (spec/bytecode/README.md#register-types), so it equals a node register
// that holds no node and differs from one that holds a node, in either order of the arguments.
func TestFlowNullEqualsNilNode(t *testing.T) {
	for _, tc := range []struct {
		name string
		node *value.Node
		eq   bool
	}{
		{"no node", nil, true},
		{"a node", &value.Node{}, false},
	} {
		p := stateBudgetParser(runtime.Limits{})
		// The MATCHCLASSNODE gives register 4 the type of nodes on its match path, which set fills.
		set := func(fr *flowRun) { fr.n[fr.xf.slots[4][bankNode]] = tc.node }
		fr := runFlowFrom(t, p, 10, 1, set,
			bytecode.FlowInstr{Op: bytecode.FlowMatchClassNode, Dst: []int{0, 1, 2, 3, 4}, Target: 6, Imm: bytecode.FlowClassTestOf{}},
			flowConst(5, nil),
			bytecode.FlowInstr{Op: bytecode.FlowEq, Dst: []int{6}, Args: []int{5, 4}},
			bytecode.FlowInstr{Op: bytecode.FlowEq, Dst: []int{7}, Args: []int{4, 5}},
			bytecode.FlowInstr{Op: bytecode.FlowNe, Dst: []int{8}, Args: []int{5, 4}},
			bytecode.FlowInstr{Op: bytecode.FlowNe, Dst: []int{9}, Args: []int{4, 5}},
			bytecode.FlowInstr{Op: bytecode.FlowReturnFail},
		)
		for _, c := range []struct {
			what string
			reg  int
			want bool
		}{
			{"EQ null, node", 6, tc.eq},
			{"EQ node, null", 7, tc.eq},
			{"NE null, node", 8, !tc.eq},
			{"NE node, null", 9, !tc.eq},
		} {
			if got := fr.word(c.reg) != 0; got != c.want {
				t.Errorf("%s: %s = %v, want %v", tc.name, c.what, got, c.want)
			}
		}
	}
}

// stepLoop returns the body of a loop that moves the position by by at each iteration until it
// reaches end, and then returns, with a step at the top of each iteration (instruction 5) when step
// is set and a MOVE of another register in its place otherwise: register 0 is the loop's progress
// measure, which starts at -1.
func stepLoop(step bool, by, end int) []bytecode.FlowInstr {
	top := bytecode.FlowInstr{Op: bytecode.FlowMove, Dst: []int{5}, Args: []int{5}}
	if step {
		top = bytecode.FlowInstr{Op: bytecode.FlowStep, Dst: []int{0}, Args: []int{0}}
	}
	return []bytecode.FlowInstr{
		flowConst(0, -1),
		flowConst(1, by),
		flowConst(2, end),
		flowConst(4, 0),
		flowConst(5, nil),
		top,
		{Op: bytecode.FlowAdd, Dst: []int{4}, Args: []int{4, 1}},
		{Op: bytecode.FlowSetPos, Args: []int{4}},
		{Op: bytecode.FlowLt, Dst: []int{3}, Args: []int{4, 2}},
		{Op: bytecode.FlowJumpFalse, Args: []int{3}, Target: 11},
		{Op: bytecode.FlowJump, Target: 5},
		{Op: bytecode.FlowReturn, Args: []int{5, 3}},
	}
}

// runStepLoop runs the decoded body xf of a stepLoop from position 0, returning the fatal error of
// the run or nil; it releases the registers the run takes.
func runStepLoop(p *state.Parser, xf *xflow) (err error) {
	mc := machineOf(p)
	mark := mc.regs.mark()
	defer mc.regs.release(&mark)
	defer func() {
		if x := recover(); x != nil {
			f, ok := x.(state.Fatal)
			if !ok {
				panic(x)
			}
			err = f.Err
		}
	}()
	p.Pos = 0
	fr := flowRun{xf: xf}
	mc.regs.push(&fr, xf)
	if (&Program{}).runFlow(p, &fr) {
		panic("the body stopped at a CALL")
	}
	return nil
}

// TestFlowStep checks STEP directly: a loop that advances at each iteration runs to its end, one
// that does not ends with the error of a step without progress at its second step, a measure that
// is no int is rejected before the body runs (bytecode.Flow.Types), and the steps store their
// positions without allocating.
func TestFlowStep(t *testing.T) {
	p := stateBudgetParser(runtime.Limits{})
	decode := func(code []bytecode.FlowInstr) *xflow {
		return decodeFlow(&Program{}, &bytecode.Flow{Regs: 6, Code: code})
	}
	steps, moves := decode(stepLoop(true, 1, 1000)), decode(stepLoop(false, 1, 1000))
	if err := runStepLoop(p, steps); err != nil || p.Pos != 1000 {
		t.Fatalf("advancing loop: %v at %d", err, p.Pos)
	}
	err := runStepLoop(p, decode(stepLoop(true, 0, 1000)))
	if err == nil || err.Error() != "invalid bytecode: STEP at 5: the position 0 is not past 0, the position of the loop's last step" {
		t.Errorf("loop without progress: %v", err)
	}
	text := stepLoop(true, 1, 1000)
	text[0] = bytecode.FlowInstr{Op: bytecode.FlowStr, Dst: []int{0}, Imm: 0}
	if _, err := (&bytecode.Flow{Regs: 6, Code: text}).Types(); err == nil || !strings.Contains(err.Error(), "STEP at 5: register 0 holds text, not int") {
		t.Errorf("measure of another type: %v", err)
	}
	// The positions past 255 are not among the ints that an interface holds without allocating.
	with := testing.AllocsPerRun(20, func() { runStepLoop(p, steps) })
	without := testing.AllocsPerRun(20, func() { runStepLoop(p, moves) })
	if with != without {
		t.Errorf("the loop allocates %v times with its steps and %v times without them", with, without)
	}
}
