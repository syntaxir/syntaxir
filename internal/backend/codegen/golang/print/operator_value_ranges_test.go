package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorValueRanges compares with the engine the generated Go parser of an Operators Rule whose
// actions read the values of multi-byte operators: the string node of an operator spans the
// positions of its match in code points, the default unit, though the parser reads the input as UTF-8
// in place. The function that the parser prints for the lines makes that node, or without the settings of
// withoutNodeSettings the library's application of an operator. Built against a copy of the library where
// the one or the other puts the byte offsets of the match into the node, the parser that uses it must differ,
// in each form of the fixtures.
func TestOperatorValueRanges(t *testing.T) {
	t.Parallel()
	goBin := "go"
	cases := []codegentest.Case{{Name: "multi-byte operator values", Src: `rule main = e $$
rule e = #operators {
    operand "é"
    level { infix left "×" => list($lhs, $op, $rhs) }
    level { prefix "−" => list($op, $rhs) }
}`, Inputs: []string{"é×é", "é×é×é", "−é×−é", "é×", "×é", ""}}}
	codegentest.EachMode(t, func(t *testing.T) {
		for _, v := range []struct {
			name           string
			opts           common.GenOptions
			file, old, new string
		}{
			{"printed application", common.GenOptions{}, "rule_end.go",
				"valueimpl.MatchKind, p.At(start), p.At(end), p.Text(start, end),", "valueimpl.MatchKind, int32(start), int32(end), p.Text(start, end),"},
			{"library application", withoutNodeSettings, "lib.go",
				"valueimpl.MatchKind, p.At(a.Start), p.At(a.End), p.Text(a.Start, a.End),", "valueimpl.MatchKind, int32(a.Start), int32(a.End), p.Text(a.Start, a.End),"},
		} {
			for _, m := range codegentest.GeneratedParsersMismatches(t, goBin, cases, v.opts, nil) {
				t.Errorf("%s: %s", v.name, m)
			}
			lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{v.file: {{v.old, v.new}}}), nil)
			if len(codegentest.GeneratedParsersMismatchesWithLib(t, goBin, lib, cases, v.opts, nil)) == 0 {
				t.Errorf("%s: a library that puts the byte offsets of an operator's match into its node agrees with the engine", v.name)
			}
		}
	})
}
