package vmlower_test

import (
	"regexp"
	"strings"
	"testing"
)

// TestAdvanceWithConstantArgumentsIsImmediate pins that no ADVANCE of the VM takes a constant from
// a register loaded just before it: the one-character advance of a class match, a literal, a range
// and the any-character are the lowering's ADVANCE with the size of the peeked character and the
// constant 1, which is the FlowAdvanceChar form with the count implied. A CONST before an ADVANCE
// would put a load in every parse, fused or not, and would split the MATCHCLASS of a class match
// from its advance.
func TestAdvanceWithConstantArgumentsIsImmediate(t *testing.T) {
	t.Parallel()
	src := `rule main = [a-z]+ "ab" [0-9]* . ("x" / [é-ü])`
	dis := compileModule(t, src).Disassemble()
	if n := strings.Count(dis, "ADVANCECHAR"); n == 0 {
		t.Fatalf("no ADVANCECHAR in the disassembly:\n%s", dis)
	}
	lines := strings.Split(dis, "\n")
	constLoad := regexp.MustCompile(`^\s*\d+\s+CONST\s`)
	advance := regexp.MustCompile(`^\s*\d+\s+ADVANCE(CHAR)?\s`)
	for i := 1; i < len(lines); i++ {
		if advance.MatchString(lines[i]) && constLoad.MatchString(lines[i-1]) {
			t.Fatalf("a constant loaded before an ADVANCE:\n%s\n%s", lines[i-1], lines[i])
		}
	}
	if advance.MatchString(dis) {
		t.Fatalf("an ADVANCE with a register count remains for a one-character advance:\n%s", dis)
	}
}
