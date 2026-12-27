//go:build sxir_long

package libgo_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestPrintedOperatorMutants is the proof that the value conformance holds the printed code of the
// operators of action expressions and of the member reads in the generated Go library: with the source of each
// mutant, TestValueConformance, TestValueMemberTable, TestValueBuiltinTable, TestValueLengthUnits or TestValueStructTable fails. A mutant that no test notices would be
// one that the model and the code do not both bound.
func TestPrintedOperatorMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	for _, m := range goMutants {
		// The compositions are printed for each runtime; the primitives are plain functions.
		heads := []string{"func (p *Parser) ", "func (p *TParser) "}
		if m.file == "action_value.go" || m.fn == "memberKind" {
			heads = []string{"func "}
		}
		if m.file == "budget.go" || m.file == "value_spend.go" || m.file == "lib.go" || m.fn == "strAdd" {
			heads = []string{"func (p *Parser) "}
		}
		if strings.Contains(m.old, "UnboxValue") || strings.Contains(m.old, "UnboxNode") {
			heads = heads[:1] // a typed value is never boxed
		}
		if strings.Contains(m.old, "(p.Parser,") {
			heads = heads[1:] // the typed library passes its embedded parser
		} else if strings.Contains(m.old, "Spend(p,") {
			heads = heads[:1]
		}
		for _, head := range heads {
			t.Run(m.name+" "+strings.TrimSuffix(strings.TrimPrefix(head, "func "), " "), func(t *testing.T) {
				t.Parallel()
				overlay := mutatedLib(t, m.file, head, m.fn, m.old, m.new)
				// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
				out, err := goTestLib(overlay, "-count=1", "-vet=off", "-run", "^TestValue(Conformance|BoxedOperands|BoxedStringCharges|CompareStrings|MemberTable|BuiltinTable|LengthUnits|StructTable|HullTable|IterTable|PushTable|CastTable)$").CombinedOutput()
				if err == nil {
					t.Fatalf("the value tests pass with the mutant %q:\n%s", m.name, out)
				}
				if !strings.Contains(string(out), "--- FAIL: TestValue") {
					t.Fatalf("the mutant %q fails no value test:\n%s", m.name, out)
				}
			})
		}
	}
}
