package actionlower_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestHullCheckMutants is the proof that lowerFunc checks the elements that hull takes over: with a lowering
// that passes hull the call of action.elemsAbove inline instead of a local of its own, lowering a list or a
// tuple fails with the message of checkHullKids. Without the check in lowerFunc the mutant lowers, and this
// test fails.
func TestHullCheckMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, "internal/middleend/actionlower", "internal/ir/code")
	if testing.Short() {
		t.Skip("runs the tests on mutated sources")
	}
	const file = "internal/middleend/actionlower/action.go"
	const gathered = `kids := b.Let(l.local("tk"), code.C(action.OpActionElemsAbove, base))`
	path, src := mutanttest.Source(t, file)
	if strings.Count(string(src), gathered) != 1 {
		t.Fatalf("%s has no one hull that gathers its elements in a local", file)
	}
	mutated := strings.Replace(string(src), gathered, `kids := code.C(action.OpActionElemsAbove, base)`, 1)
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	b := mutanttest.NewBatch(t, root, append(os.Environ(), "GOFLAGS="), nil, []mutanttest.Mutant{
		{Replace: map[string]string{path: mutated}, Pkgs: []string{"./internal/middleend/actionlower"}, Run: "^TestLowerChecksHull$"},
	})
	out, err := b.Test(0)
	if err == nil {
		t.Fatalf("TestLowerChecksHull passes with the elements of hull gathered inline:\n%s", out)
	}
	if !strings.Contains(string(out), "--- FAIL: TestLowerChecksHull") || !strings.Contains(string(out), "action.elemsAbove inline") {
		t.Fatalf("the inline elements of hull do not fail TestLowerChecksHull through checkHullKids:\n%s", out)
	}
}
