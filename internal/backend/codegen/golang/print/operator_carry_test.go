package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestOperatorCarryUnits compares the generated Go parsers, Node and typed, with the engine on the
// carry cases (codegentest.CarryCases), whose units the engine's tests pin: results, expectations and
// compute units, with the Operators Rules printed per rule (go-static-operators) and through the
// library's table interpreter. Without the carry (a copy of the library that never takes it, and the
// parser's own functions mutated alike), they count the repeated units of each case more and are
// otherwise equal. In the long tier, each mutant of the wiring of the carry must differ from the
// engine: in the library, which the table interpreter runs, and in the functions printed per rule.
func TestOperatorCarryUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.CarryCorpus()
	static, table := common.GenOptions{}, common.GenOptions{NoOpt: []string{gobackend.StaticOperators}}
	for _, o := range []common.GenOptions{static, table} {
		for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, o, nil) {
			t.Error(m)
		}
	}
	lib := codegentest.LibCopyWith(t, codegentest.NoCarryLibPatch(t), nil)
	codegentest.NoCarryMismatches(t, codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, static, codegentest.NoCarryParserPatch(t)))
	codegentest.NoCarryMismatches(t, codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, table, nil))
	if !codegentest.Long() {
		return
	}
	// The node parser (Parser) and the typed parser (TParser) wire the carry each in their own code; the
	// binding of a variable, which both share, keeps the environment that keys the carry when it binds
	// the value the variable holds. The edits are those of the library's source; a parser names the
	// library's types qualified.
	for _, m := range []struct {
		name  string
		edits [][2]string
		// lib names the library file that the edits change in both forms, or is empty for the edits
		// of the Operators Rule functions, which the table interpreter runs from operators_exec.go
		// and the parser prints per rule.
		lib string
	}{
		{"an activation keeps the carry of its caller", [][2]string{{"\tp.Carry = OperatorsRuleCarry{}\n\t{\n", "\t{\n"}}, ""},
		{"a typed activation keeps the carry of its caller", [][2]string{{"\tp.TCarry = TOperatorsRuleCarry{}\n\t{\n", "\t{\n"}}, ""},
		{"an activation does not give the carry of its caller back", [][2]string{{"\t\tp.Carry = outer\n\t\treturn v, ok", "\t\t_ = outer\n\t\treturn v, ok"}}, ""},
		{"a typed activation does not give the carry of its caller back", [][2]string{{"\t\tp.TCarry = outer\n\t\treturn v, ok", "\t\t_ = outer\n\t\treturn v, ok"}}, ""},
		{"a failed right operand does not restore the carry", [][2]string{{"\t\t\tp.Carry = saved\n", "\t\t\t_ = saved\n"}}, ""},
		{"a typed failed right operand does not restore the carry", [][2]string{{"\t\t\tp.TCarry = saved\n", "\t\t\t_ = saved\n"}}, ""},
		{"a failed right operand is not recorded", [][2]string{{"\t\t\tp.Carry.FailOp, p.Carry.FailMin = op, rmin\n", ""}}, ""},
		{"a typed failed right operand is not recorded", [][2]string{{"\t\t\tp.TCarry.FailOp, p.TCarry.FailMin = op, rmin\n", ""}}, ""},
		{"a backtrack before the carry keeps it",
			[][2]string{{"\t\tp.BacktrackCarry(m0.Pos)\n\t} else if p.CutFailed {\n\t\treturn nil, false\n", "\t} else if p.CutFailed {\n\t\treturn nil, false\n"}}, ""},
		{"a typed backtrack before the carry keeps it",
			[][2]string{{"\t\tp.BacktrackCarry(m0.Pos)\n\t} else if p.CutFailed {\n\t\treturn nil, 0, false\n", "\t} else if p.CutFailed {\n\t\treturn nil, 0, false\n"}}, ""},
		{"an equal binding makes a new environment", [][2]string{{"\tif p.Env.get(slot, p.envDepth) == val {", "\tif false && p.Env.get(slot, p.envDepth) == val {"}}, "lib.go"},
		{"a carry is taken at a deeper nesting", [][2]string{{" && p.Depth <= c.depth && ", " && "}}, "lib.go"},
		{"a typed carry is taken at a deeper nesting", [][2]string{{" && p.Depth <= c.depth && ", " && "}}, "typed.go"},
	} {
		if m.lib != "" {
			// The binding is the library's in both forms.
			lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{m.lib: m.edits}), nil)
			for _, o := range []common.GenOptions{static, table} {
				if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, o, nil)) == 0 {
					t.Errorf("a library in which %s agrees with the engine on the carry cases", m.name)
				}
			}
			continue
		}
		lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{"operators_exec.go": m.edits}), nil)
		if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, table, nil)) == 0 {
			t.Errorf("a library in which %s agrees with the engine on the carry cases", m.name)
		}
		mutate := func(src []byte) []byte {
			s := string(src)
			for _, e := range m.edits {
				old := strings.NewReplacer("= OperatorsRuleCarry{}", "= rt.OperatorsRuleCarry{}", "= TOperatorsRuleCarry{}", "= rt.TOperatorsRuleCarry{}").Replace(e[0])
				s = strings.ReplaceAll(s, old, e[1])
			}
			return []byte(s)
		}
		if len(codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, static, mutate)) == 0 {
			t.Errorf("parsers in whose own Operators Rule functions %s agree with the engine on the carry cases", m.name)
		}
	}
}
