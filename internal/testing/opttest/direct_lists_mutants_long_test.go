//go:build sxir_long

package opttest

import (
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDirectListsMutantsFail is the negative control of the tests of direct-lists: each mutant drops one
// condition of the analysis (core.HeldSlots, core.SameLists, core.SharedLists), or breaks the action that takes a list as
// it is or the end of a call that held one, and the tests must fail on it. A mutant of a condition runs
// against the tests of the analysis: some conditions keep out rules that the lowering would still
// parse right, and state what a value may be read for.
func TestDirectListsMutantsFail(t *testing.T) {
	const (
		analysis = "^(TestHeldSlots|TestSameLists|TestSharedLists)$"
		engines  = "^(TestDirectListsKeepTheEngines|TestDirectListsReuseTheScratch)$"
		// The elements that a call leaves on the stack are also elements of the lists around it, so a result
		// can grow exponentially in the nesting: the inputs of this test nest two lists.
		nested = "^TestDirectListsOfStream$"
	)
	type mutant struct {
		name string
		edit mutanttest.Edit
	}
	var targets []mutantTarget
	for _, tg := range []struct {
		name, pkg, run string
		mutants        []mutant
	}{
		{"analysis", "syntaxir.dev/sxir/internal/frontend/elaborate", analysis, []mutant{
			{"a list read twice", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "reads[slot] == 1 && ok && n == 1", New: "reads[slot] >= 1 && ok && n == 1"}},
			{"two captures on one path", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "reads[slot] == 1 && ok && n == 1", New: "reads[slot] == 1 && ok && n >= 1"}},
			{"a capture in a lookahead", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "return 0, !writesSlot(n, slot)", New: "return 0, true || !writesSlot(n, slot)"}},
			{"a capture that is no repetition", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "return 1, ok && !n.Attrs().Want", New: "return 1, (ok || true) && !n.Attrs().Want"}},
			{"a read in a lambda", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "walkOutsideLambdas(t, func(x ActionExpr) {\n\t\tif b, ok", New: "WalkActionExpr(t, func(x ActionExpr) {\n\t\tif b, ok"}},
			{"a function that keeps the elements", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "b.Func == \"map\"", New: "(b.Func == \"map\" || b.Func == \"filter\")"}},
			{"scalar elements", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "if !ok || !b.ElemsNoScalar {", New: "if !ok {"}},
			{"one capture of two", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "all = all && capturesMadeLists(m, c, slot)", New: "all = all || capturesMadeLists(m, c, slot)"}},
			{"any call", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "return madeList(m.Rules[n.Rule])", New: "return true || madeList(m.Rules[n.Rule])"}},
			{"two arguments", mutanttest.Edit{File: "internal/ir/core/directlists.go", Old: "b.Func == \"concat\" && len(b.Args) == 1", New: "b.Func == \"concat\""}},
		}},
		{"actions", ".", engines, []mutant{
			{"an empty list as it is", mutanttest.Edit{File: "internal/middleend/actionlower/action.go", Old: "code.Eq(code.C(\"seq.len\", items), code.Int(0))", New: "code.Eq(code.C(\"seq.len\", items), code.Int(-1))"}},
			{"no units", mutanttest.Edit{File: "internal/middleend/actionlower/action.go", Old: "b.Do(\"units.items\", x, code.Int(1))", New: "b.Do(\"units.items\", x, code.Int(0))"}},
		}},
		{"calls", ".", nested, []mutant{
			{"lists held after the call", mutanttest.Edit{File: "internal/runtime/state/runtime.go", Old: "\tp.DropHeld(int(st.held))\n", New: "\t_ = st.held\n"}},
		}},
	} {
		for _, m := range tg.mutants {
			targets = append(targets, mutantTarget{tg.name, m.edit.File, []string{tg.pkg}, tg.run, []sourceMutant{{m.name, []sourceEdit{{m.edit.Old, m.edit.New}}}}})
		}
	}
	runSourceMutants(t, targets)
}
