package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// TestCarryFieldsTS pins the setting ts-carry-fields on the whole library: with it on, the parser holds the
// carry of an Operators Rule in its fields, the printed compositions save it in locals of its parts and give
// it back from them, and no carry is an object; with it off, as by default, each carry is an object
// (OperatorsRuleCarry), the reference form. The carry cases run with both forms in TestOperatorCarryTSUnits.
func TestCarryFieldsTS(t *testing.T) {
	t.Parallel()
	on := libOnlyText(t, common.GenOptions{Opt: map[string]int{"ts-carry-fields": 1}})
	off := libOnlyText(t, common.GenOptions{})
	for _, s := range []string{"OperatorsRuleCarry", "this.carry = ", "this.carry!", "const outer = this.carry;", "const saved = this.carry;"} {
		if strings.Contains(on, s) {
			t.Errorf("the library with the setting on holds %q", s)
		}
		if !strings.Contains(off, s) {
			t.Errorf("the library with the setting off holds no %q", s)
		}
	}
	for _, s := range []string{"carryPos = -1;", "const outerPos = this.carryPos;", "this.carryPos = outerPos;",
		"const savedPos = this.carryPos;", "this.carryPos = savedPos;", "this.dropCarry();", "? this.carryA : null;"} {
		if !strings.Contains(on, s) {
			t.Errorf("the library with the setting on holds no %q", s)
		}
		if strings.Contains(off, s) {
			t.Errorf("the library with the setting off holds %q", s)
		}
	}
	// Every part of a saved carry is copied each way.
	for _, local := range []string{"outer", "saved"} {
		for _, p := range []string{"A", "Pos", "Depth", "Newest", "Env", "CutFailed", "FailOp", "FailMin"} {
			save, restore := "const "+local+p+" = this.carry"+p+";", "this.carry"+p+" = "+local+p+";"
			if !strings.Contains(on, save) || !strings.Contains(on, restore) {
				t.Errorf("the library with the setting on does not save and give back the part %s of the carry in %s", p, local)
			}
		}
	}
}
