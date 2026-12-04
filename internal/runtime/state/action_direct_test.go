package state

import "testing"

// Only a program that returns the register it read a capture into is a capture: any other
// instruction, another register or a second instruction keeps the program on the interpreter.
func TestCapturedSlot(t *testing.T) {
	for _, c := range []struct {
		name string
		code []ActionInstr
		slot int32
		ok   bool
	}{
		{"capture", []ActionInstr{{Op: TCap, Dst: 0, A: 2}, {Op: TRet, A: 0}}, 2, true},
		{"capture into another register", []ActionInstr{{Op: TCap, Dst: 1, A: 0}, {Op: TRet, A: 1}}, 0, true},
		{"returns another register", []ActionInstr{{Op: TCap, Dst: 0, A: 1}, {Op: TRet, A: 1}}, 0, false},
		{"a local", []ActionInstr{{Op: TLocal, Dst: 0, A: 0}, {Op: TRet, A: 0}}, 0, false},
		{"a failure", []ActionInstr{{Op: TCap, Dst: 0, A: 0}, {Op: TRetErr, A: 0}}, 0, false},
		{"more", []ActionInstr{{Op: TCap, Dst: 0, A: 0}, {Op: TUnits, A: 1}, {Op: TRet, A: 0}}, 0, false},
		{"a negative slot", []ActionInstr{{Op: TCap, Dst: 0, A: -1}, {Op: TRet, A: 0}}, 0, false},
		{"empty", nil, 0, false},
	} {
		slot, ok := (&ActionProgram{Code: c.code}).capturedSlot()
		if ok != c.ok || ok && slot != c.slot {
			t.Errorf("%s: slot %d, %v; want %d, %v", c.name, slot, ok, c.slot, c.ok)
		}
	}
}
