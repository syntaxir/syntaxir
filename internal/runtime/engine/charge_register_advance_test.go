//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestChargeRegisterAdvance checks that a Flow advance whose character count is a register charges
// the units of the spec (spec/runtime/parsing.md#cost), as the closure engine does. The lowering
// emits ADVANCECHAR for a count of one, so the default bodies never reach the generic ADVANCE with a
// register count, which the ISA admits (spec/bytecode/README.md). Each ADVANCECHAR of the main rule
// is rewritten here to CONST 1 into a fresh register, then ADVANCE of its size and that register.
func TestChargeRegisterAdvance(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	rewritten := 0
	for _, c := range registerAdvanceCases {
		prog := mustCompile(t, c.grammar)
		m := prog.Module()
		main := slices.IndexFunc(m.Rules, func(r bytecode.RuleInfo) bool { return m.Strings[r.Name] == "main" })
		if main < 0 || m.Flows[main] == nil {
			t.Fatalf("%s: main has no Flow body", c.name)
		}
		orig, _, err := LoadProgram(marshalWithTrailing(prog, "main", nil))
		if err != nil || orig == nil {
			t.Fatalf("%s: LoadProgram of the unrewritten module: %v", c.name, err)
		}
		n := registerAdvance(m.Flows[main])
		if n == 0 {
			continue
		}
		rewritten += n
		loaded, _, err := LoadProgram(marshalWithTrailing(prog, "main", nil))
		if err != nil || loaded == nil {
			t.Fatalf("%s: LoadProgram of the register advance: %v", c.name, err)
		}
		ref := mustCompile(t, c.grammar)
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			backends := []chargeBackend{
				{"closure", chargeRunOf(ref, Closure, unit, false)},
				{"bytecode", chargeRunOf(orig, Bytecode, unit, false)},
				{"bytecode-iterative", chargeRunOf(orig, BytecodeIterative, unit, false)},
				{"bytecode-register", chargeRunOf(loaded, Bytecode, unit, false)},
				{"bytecode-iterative-register", chargeRunOf(loaded, BytecodeIterative, unit, false)},
			}
			for _, d := range chargeDivergences(backends, c.inputs) {
				reportChargeDivergence(t, c.name+" with a register advance", d.backend, d.msg)
			}
			// The rewritten module must match the unrewritten one itself, not only the closure engine:
			// the same units and the same outcome at every limit.
			before, after := chargeRunOf(orig, Bytecode, unit, false), chargeRunOf(loaded, Bytecode, unit, false)
			for _, in := range c.inputs {
				want := chargeTotal(before, in)
				if got := chargeTotal(after, in); got != want {
					reportChargeDivergence(t, c.name+" with a register advance", "unrewritten", fmt.Sprintf("%v input %q: units %d, unrewritten %d", unit, in, got, want))
					continue
				}
				for _, l := range chargeLimits(want) {
					if got, w := after(in, l), before(in, l); got != w {
						reportChargeDivergence(t, c.name+" with a register advance", "unrewritten", fmt.Sprintf("%v input %q: limit %d: %s, unrewritten %s", unit, in, l, got, w))
						break
					}
				}
			}
		}
	}
	if rewritten == 0 {
		t.Fatal("no ADVANCECHAR of the cases was rewritten to a register advance")
	}
}

// registerAdvanceCases are grammars whose main rule matches single characters outside a repetition,
// which the lowering advances over with ADVANCECHAR.
var registerAdvanceCases = []chargeCase{
	{"single classes", "rule main = [a-z] [0-9]", []string{"a1", "a", "1a", "\u00e9" + "1", "\xffa"}},
	{"any and class", "rule main = . [a-z]", []string{"xy", "\u00e9", "\xffa", "\xe2\x82A"}},
	{"class choice", "rule main = [a-z] $$ / [0-9] $$", []string{"a", "1", "\u00e9", ""}},
}

// registerAdvance rewrites each FlowAdvanceChar of f to a FlowConst that sets a fresh register to 1,
// followed by a FlowAdvance of the same size and that register, and returns how many it rewrote.
// Jump targets follow the instructions they name: a jump to a rewritten advance lands on its CONST.
func registerAdvance(f *bytecode.Flow) int {
	at := make([]int, len(f.Code)+1) // at[pc] is the index in the new body of the instruction pc
	pos := 0
	for pc, in := range f.Code {
		at[pc] = pos
		pos++
		if in.Op == bytecode.FlowAdvanceChar {
			pos++
		}
	}
	at[len(f.Code)] = pos
	code := make([]bytecode.FlowInstr, 0, pos)
	fresh := f.Regs
	for _, in := range f.Code {
		if in.Op == bytecode.FlowAdvanceChar {
			one := fresh
			fresh++
			code = append(code,
				bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: []int{one}, Imm: 1},
				bytecode.FlowInstr{Op: bytecode.FlowAdvance, Args: []int{in.Args[0], one}})
			continue
		}
		if shape, ok := in.Op.Shape(); ok && shape.Target {
			in.Target = at[in.Target]
		}
		code = append(code, in)
	}
	n := fresh - f.Regs
	f.Regs = fresh
	f.Code = code
	return n
}
