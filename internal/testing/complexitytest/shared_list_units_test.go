package complexitytest

import (
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestSharedListActionUnits checks the units that the actions of codegentest.SharedListPaths count over the lists that
// walks share, on every engine backend. Over the baseline, a path with k units for an element counts k*n(n+1)/2 on a
// run of n elements, plus a constant for each item, so its excess over 2n elements less twice that over n is k*n*n.
func TestSharedListActionUnits(t *testing.T) {
	t.Parallel()
	const n = 200
	units := func(path codegentest.SharedListPath, n int, b engine.Backend) uint64 {
		t.Helper()
		p, err := Compile(codegentest.SharedListSource(path))
		if err != nil {
			t.Fatalf("%s: %v", path.Name, err)
		}
		c, err := ExactSteps(p, codegentest.SharedListInput(n), b, Cap)
		if err != nil || c.Capped {
			t.Fatalf("%s: %v, %v", path.Name, c, err)
		}
		return c.Steps
	}
	for _, b := range Backends {
		base1, base2 := units(codegentest.SharedListPaths[0], n, b), units(codegentest.SharedListPaths[0], 2*n, b)
		for _, path := range codegentest.SharedListPaths[1:] {
			got := int64(units(path, 2*n, b)-base2) - 2*int64(units(path, n, b)-base1)
			if want := int64(path.PerElem) * n * n; got != want {
				t.Errorf("path %s %s: %d units for the elements of the shared lists, want %d (%d for each)", path.Name, BackendName(b), got, want, path.PerElem)
			}
		}
	}
}

// TestSharedListActionUnitsMutantsFail checks that TestSharedListActionUnits is not vacuous: with an action that counts
// an element it pushes, or none that it examines, in the code for shared lists only, the path of the action fails.
func TestSharedListActionUnitsMutantsFail(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs the test on mutated sources")
	}
	path, src := mutanttest.Source(t, "internal/runtime/state/action_exec.go")
	mutants := []struct{ name, fn, old, new, path string }{
		{"concat counts the shared elements it pushes", "actionPushShared", "p.KidStack = append(", "p.countUnits(1)\n\t\tp.KidStack = append(", "concat"},
		{"a cast counts no shared element", "actionElemsShared", "p.countUnits(1)", "", "cast"},
	}
	var batch []mutanttest.Mutant
	for _, m := range mutants {
		mutated, ok := codegentest.MutateFunc(string(src), m.fn, m.old, m.new)
		if !ok {
			t.Fatalf("action_exec.go has no %s with %q", m.fn, m.old)
		}
		batch = append(batch, mutanttest.Mutant{
			Replace: map[string]string{path: mutated},
			Pkgs:    []string{"./internal/testing/complexitytest"},
			Run:     "^TestSharedListActionUnits$",
		})
	}
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	for i, m := range mutants {
		out, err := b.Test(i)
		if err == nil || !strings.Contains(string(out), "path "+m.path+" ") {
			t.Errorf("%s: the units of the path %s do not fail (%v):\n%s", m.name, m.path, err, out)
		}
	}
}
