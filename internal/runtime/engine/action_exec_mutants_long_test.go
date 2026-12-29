//go:build sxir_long

package engine_test

import "testing"

// TestActionMutantsFail is the negative control of the tests of the printed action expression compositions of the
// engine's backends: each mutant breaks one part of predicate or bind in a copy of the printed file.
//
// One edit has no mutant, because it is equivalent. Leaving out action.dropKids in the closure
// backend changes nothing: its list built-ins drop what they gathered where they fail, and the
// composition finds nothing above its mark; the bytecode backends gather without such a drop, and
// their mutant below fails.
func TestActionMutantsFail(t *testing.T) {
	const predicateEnd = "\tif len(p.Created) > created {\n\t\tp.DropCreated(created)\n\t}\n\treturn state.ValKind(v) != 3 || v.(bool)\n"
	const bindEnd = "\tif len(p.Created) > created {\n\t\tp.DropCreated(created)\n\t}\n\tp.BindUnits(v)\n\tp.Bind(slot, v)\n"
	common := func() []printedMutant {
		return []printedMutant{
			{"a predicate holds on false",
				[]printedEdit{{"return state.ValKind(v) != 3 || v.(bool)", "_ = v\n\treturn true"}},
				"^TestPredicateOutcomes$", []string{"."}},
			{"a predicate fails on any value but true",
				[]printedEdit{{"return state.ValKind(v) != 3 || v.(bool)", "b, _ := v.(bool)\n\treturn b"}},
				"^TestPredicateOutcomes$", []string{"."}},
			{"a predicate holds on an action expression that failed",
				[]printedEdit{{"\t\treturn false\n\t}\n" + predicateEnd, "\t\treturn true\n\t}\n" + predicateEnd}},
				"^TestPredicateOutcomes$", []string{"."}},
			{"a binding binds what a failed action expression left",
				[]printedEdit{{"\t\treturn false\n\t}\n" + bindEnd, "\t\tp.Bind(slot, 0)\n\t\treturn true\n\t}\n" + bindEnd}},
				"^TestBindingFailure$", []string{"."}},
			{"a predicate keeps the nodes its action expression created",
				[]printedEdit{{predicateEnd, "\treturn state.ValKind(v) != 3 || v.(bool)\n"}},
				"^TestPredicateForgetsWhatItsActionExpressionMade$", []string{"."}},
		}
	}
	t.Run("closure", func(t *testing.T) { runPrintedMutants(t, "internal/backend/closure/action_exec.go", common()) })
	t.Run("vm", func(t *testing.T) {
		const drop = "\t\tif len(p.Created) > created {\n\t\t\tp.DropCreated(created)\n\t\t}\n\t\treturn false\n\t}\n" + predicateEnd
		runPrintedMutants(t, "internal/runtime/vm/action_exec.go", append(common(), printedMutant{"a failed predicate keeps what its action expression gathered",
			[]printedEdit{{"\t\tp.DropKids(kids)\n" + drop, "\t\t_ = kids\n" + drop}},
			"^TestPredicateForgetsWhatItsActionExpressionMade$", []string{"."}}))
	})
}
