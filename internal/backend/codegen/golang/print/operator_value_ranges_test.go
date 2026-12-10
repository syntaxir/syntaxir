package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorValueRanges compares with the engine the generated Go parser of an Operators Rule whose
// actions read the values of multi-byte operators: the string node of an operator spans the
// positions of its match in code points, the default unit, though the parser reads the input as UTF-8
// in place. Built against a copy of the library that puts the byte offsets of the match into the
// node, the parser must differ, in each form of the fixtures.
func TestOperatorValueRanges(t *testing.T) {
	t.Parallel()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := []codegentest.Case{{Name: "multi-byte operator values", Src: `rule main = e $$
rule e = #operators {
    operand "é"
    level { infix left "×" => list($lhs, $op, $rhs) }
    level { prefix "−" => list($op, $rhs) }
}`, Inputs: []string{"é×é", "é×é×é", "−é×−é", "é×", "×é", ""}}}
	codegentest.EachMode(t, func(t *testing.T) {
		for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, common.GenOptions{}, nil) {
			t.Error(m)
		}
		const at = "valueimpl.MatchKind, p.At(a.Start), p.At(a.End), p.Text(a.Start, a.End),"
		lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{
			"lib.go": {{at, "valueimpl.MatchKind, int32(a.Start), int32(a.End), p.Text(a.Start, a.End),"}},
		}), nil)
		if len(codegentest.GeneratedParsersMismatchesWithLib(t, goBin, lib, cases, common.GenOptions{}, nil)) == 0 {
			t.Error("a library that puts the byte offsets of an operator's match into its node agrees with the engine")
		}
	})
}
