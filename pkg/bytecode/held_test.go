package bytecode_test

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// heldFlow returns a Flow body that holds the list of register 0, followed by code and by a return of the
// null value in register 1.
func heldFlow(code ...bytecode.FlowInstr) *bytecode.Flow {
	return &bytecode.Flow{Regs: 5, Code: slices.Concat([]bytecode.FlowInstr{
		{Op: bytecode.FlowConst, Dst: []int{1}},
		{Op: bytecode.FlowConst, Dst: []int{2}, Imm: true},
		{Op: bytecode.FlowPos, Dst: []int{3}},
		{Op: bytecode.FlowConst, Dst: []int{4}},
		{Op: bytecode.FlowHoldKids, Dst: []int{0}, Args: []int{3, 3}},
	}, code, []bytecode.FlowInstr{{Op: bytecode.FlowReturn, Args: []int{1, 2}}})}
}

// TestHeldSlots checks the slots of the held lists of a body, and that any other reader of a register
// that may hold such a list is found on every path.
func TestHeldSlots(t *testing.T) {
	set := func(reg, slot int) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: bytecode.FlowSetCapture, Args: []int{reg}, Imm: slot}
	}
	for _, c := range []struct {
		name  string
		code  []bytecode.FlowInstr
		slots []int
		pc    int // the instruction that reads the list, -1 for none
	}{
		{"captured", []bytecode.FlowInstr{set(0, 1)}, []int{1}, -1},
		{"captured in two slots", []bytecode.FlowInstr{set(0, 2), set(0, 1)}, []int{1, 2}, -1},
		{"not captured", nil, nil, -1},
		{"captured on one path", []bytecode.FlowInstr{{Op: bytecode.FlowJumpFalse, Args: []int{2}, Target: 7}, set(0, 1)}, []int{1}, -1},
		{"overwritten", []bytecode.FlowInstr{{Op: bytecode.FlowMove, Dst: []int{0}, Args: []int{1}}, {Op: bytecode.FlowPushKid, Args: []int{0}}}, nil, -1},
		{"moved", []bytecode.FlowInstr{{Op: bytecode.FlowMove, Dst: []int{4}, Args: []int{0}}}, nil, 5},
		{"pushed after the capture", []bytecode.FlowInstr{set(0, 1), {Op: bytecode.FlowPushKid, Args: []int{0}}}, nil, 6},
		{"returned", []bytecode.FlowInstr{{Op: bytecode.FlowReturn, Args: []int{0, 2}}}, nil, 5},
		{"pushed at a target", []bytecode.FlowInstr{{Op: bytecode.FlowJumpFalse, Args: []int{2}, Target: 8},
			{Op: bytecode.FlowReturn, Args: []int{1, 2}}, {Op: bytecode.FlowReturn, Args: []int{1, 2}}, {Op: bytecode.FlowPushKid, Args: []int{0}}}, nil, 8},
		{"captured in a nested frame", []bytecode.FlowInstr{{Op: bytecode.FlowNewFrame, Dst: []int{4}, Imm: 0}, {Op: bytecode.FlowSetFrame, Args: []int{4}}, set(0, 1)}, nil, 7},
		{"captured after a nested frame", []bytecode.FlowInstr{{Op: bytecode.FlowFrame, Dst: []int{4}}, {Op: bytecode.FlowNewFrame, Dst: []int{3}, Imm: 0},
			{Op: bytecode.FlowSetFrame, Args: []int{3}}, {Op: bytecode.FlowSetFrame, Args: []int{4}}, set(0, 1)}, []int{1}, -1},
		{"nested frame attached", []bytecode.FlowInstr{set(0, 1), {Op: bytecode.FlowNewFrame, Dst: []int{4}, Imm: 0},
			{Op: bytecode.FlowAttachFrame, Dst: []int{1}, Args: []int{1, 3, 4}, Imm: 0}}, []int{1}, -1},
		{"frame of the rule attached", []bytecode.FlowInstr{set(0, 1), {Op: bytecode.FlowFrame, Dst: []int{4}},
			{Op: bytecode.FlowAttachFrame, Dst: []int{1}, Args: []int{1, 3, 4}, Imm: 0}}, nil, 7},
		{"value of the frame of the rule", []bytecode.FlowInstr{set(0, 1), {Op: bytecode.FlowFrame, Dst: []int{4}},
			{Op: bytecode.FlowMove, Dst: []int{3}, Args: []int{4}}, {Op: bytecode.FlowFrameVal, Dst: []int{1}, Args: []int{3}, Imm: 1}}, nil, 8},
	} {
		slots, pc, ok := heldFlow(c.code...).HeldSlots()
		if ok != (c.pc < 0) || !ok && pc != c.pc || ok && !slices.Equal(slots, c.slots) {
			t.Errorf("%s: HeldSlots = %v, %d, %v, want %v and the reader %d", c.name, slots, pc, ok, c.slots, c.pc)
		}
	}
}

// TestHeldReads checks that the predicates and bindings that may read the slots of the rule are those that
// may run in its frame.
func TestHeldReads(t *testing.T) {
	pred := func(a int) bytecode.FlowInstr {
		return bytecode.FlowInstr{Op: bytecode.FlowPred, Dst: []int{2}, Imm: a}
	}
	f := heldFlow(pred(1), bytecode.FlowInstr{Op: bytecode.FlowFrame, Dst: []int{4}}, bytecode.FlowInstr{Op: bytecode.FlowNewFrame, Dst: []int{3}, Imm: 0},
		bytecode.FlowInstr{Op: bytecode.FlowSetFrame, Args: []int{3}}, pred(2), bytecode.FlowInstr{Op: bytecode.FlowSetFrame, Args: []int{4}},
		bytecode.FlowInstr{Op: bytecode.FlowBind, Dst: []int{2}, Imm: bytecode.FlowBindOf{Action: 3}})
	if got := f.HeldReads(); !slices.Equal(got, []int{1, 3}) {
		t.Errorf("HeldReads = %v, want the actions 1 and 3", got)
	}
}

// TestHeldListModules checks where a module may hold a list: in the body of a rule with an action, in a
// module that serves no Document.
func TestHeldListModules(t *testing.T) {
	capture := bytecode.FlowInstr{Op: bytecode.FlowSetCapture, Args: []int{0}, Imm: 0}
	for _, c := range []struct {
		name string
		edit func(m *bytecode.Module)
		want string
	}{
		{"rule with an action", func(*bytecode.Module) {}, ""},
		{"rule without an action", func(m *bytecode.Module) { m.Rules[1].Action = -1 }, "holds a list that no action of the rule takes"},
		{"module for Documents", func(m *bytecode.Module) { m.Document = true }, "holds a list that no action of the rule takes"},
		{"stream body of a rule without an action", func(m *bytecode.Module) {
			m.Streams = map[int]*bytecode.Flow{0: heldFlow()}
		}, "holds a list that no action of the rule takes"},
		{"another reader", func(m *bytecode.Module) {
			m.Flows[1] = heldFlow(bytecode.FlowInstr{Op: bytecode.FlowPushKid, Args: []int{0}})
		}, "PUSHKID at 5 reads a held list"},
	} {
		m := flowModule()
		m.Flows[1] = heldFlow(capture)
		c.edit(m)
		err := bytecode.ValidateModule(m, noFieldTypes)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}
