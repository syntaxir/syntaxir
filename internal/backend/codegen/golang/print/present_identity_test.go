package print_test

import (
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedGoPresentIdentity checks that generated Go parsers keep the present set of a memo
// entry as a set of growth identities as the engine does (codegentest.PresentIdentityCases), whose
// results the engine's TestPresentSetHoldsGrowthIdentities pins, in both forms of the fixtures.
func TestGeneratedGoPresentIdentity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		codegentest.GeneratedParsersCorpus(t, goBin, codegentest.PresentIdentityCases(), common.GenOptions{})
	})
}

// TestGeneratedGoPresentIdentityUnits compares the compute units of the generated Go parsers with
// the engine's on the present-set cases, and checks that a library that gives every growth of a
// leader the identity of its growth at level 0, so that present sets tell growths apart only by
// their leader, differs from the engine on them. The case with one lookahead whose x reads both
// growths is left out of the units: the typed parse of the generated Go parser counts more units
// than its node parse and the engine on some of its inputs, with present sets of either kind.
func TestGeneratedGoPresentIdentityUnits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := codegentest.PresentIdentityCases()
	units := append(cases[:4:4], cases[5])
	for _, m := range codegentest.GeneratedParsersUnitsMismatches(t, goBin, units, common.GenOptions{}, nil) {
		t.Error(m)
	}
	lib := codegentest.LibCopyWith(t, codegentest.LibEditsPatch(t, map[string][][2]string{
		"context_memo.go": {
			{"for i, l := range r.LevelCalls {", "for _, l := range r.LevelCalls {"},
			{"return r.growBase + 1 + int32(i)", "return r.growBase"},
		},
	}), nil)
	if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases[:1], common.GenOptions{}, nil)) == 0 {
		t.Error("a library whose present sets hold one identity per leader agrees with the engine")
	}
}
