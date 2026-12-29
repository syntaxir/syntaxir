package state

import "testing"

// TestReadsElems checks which code reads the list of a capture only for its elements.
func TestReadsElems(t *testing.T) {
	capture := ActionInstr{Op: TCap, Dst: 0, A: 1}
	for _, c := range []struct {
		name string
		code []ActionInstr
		want bool
	}{
		{"elements", []ActionInstr{capture, {Op: TItems, Dst: 0, A: 0}, {Op: TRet, A: 1}}, true},
		{"number of elements", []ActionInstr{capture, {Op: TUnitsOf, A: 0, B: 1}, {Op: TIsNil, Dst: 0, A: 0}, {Op: TRet, A: 1}}, true},
		{"elements pushed", []ActionInstr{capture, {Op: TPushAll, A: 0}, {Op: TRet, A: 1}}, true},
		{"never read", []ActionInstr{{Op: TRet, A: 1}}, true},
		{"returned", []ActionInstr{capture, {Op: TRet, A: 0}}, false},
		{"returned after its elements were read", []ActionInstr{capture, {Op: TItems, Dst: 0, A: 0}, {Op: TRet, A: 0}}, false},
		{"pushed", []ActionInstr{capture, {Op: TPush, A: 0}, {Op: TRet, A: 1}}, false},
		{"pushed at a target", []ActionInstr{capture, {Op: TJump, Dst: 3}, {Op: TRet, A: 1}, {Op: TPush, A: 0}, {Op: TRet, A: 1}}, false},
		{"another capture returned", []ActionInstr{capture, {Op: TCap, Dst: 0, A: 0}, {Op: TRet, A: 0}}, true},
	} {
		if got := (&ActionProgram{Code: c.code}).ReadsElems(1); got != c.want {
			t.Errorf("%s: ReadsElems = %v, want %v", c.name, got, c.want)
		}
	}
}
