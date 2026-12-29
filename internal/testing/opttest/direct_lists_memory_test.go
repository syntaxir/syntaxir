package opttest

import (
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/linearity"
	"syntaxir.dev/sxir/pkg/runtime"
)

// leastMemory returns the smallest Memory limit under which prog parses in on b. It skips the test in the
// reference build of the budget controls, which takes no limits.
func leastMemory(t *testing.T, prog *engine.Program, b engine.Backend, in string) int {
	t.Helper()
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	return int(linearity.LeastLimit(t, func(limit uint64) bool {
		_, err := prog.ParseWith("", in, engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: limit}})
		if err != nil && !errors.Is(err, runtime.ErrLimit) {
			t.Fatal(err)
		}
		return err == nil
	}))
}

// TestDirectListsMemory checks what a held list counts under a memory limit on every engine: the lists
// held one after another count once, at the most held together, and each more list held at the same time
// counts its node, its place and its elements (codegentest.HeldMemoryCases).
func TestDirectListsMemory(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.HeldMemoryCases() {
		grammar := codegentest.Case{Name: c.Name, Src: c.Src}
		off, on := compileCase(t, grammar, pass.Settings{}), compileCase(t, grammar, directLists(t))
		if holds(on) != 1 {
			t.Fatalf("%s: %d repetitions hold their lists, want 1", c.Name, holds(on))
		}
		for _, b := range enginesRun {
			made := leastMemory(t, off, b, c.More) - leastMemory(t, off, b, c.Less)
			held := leastMemory(t, on, b, c.More) - leastMemory(t, on, b, c.Less)
			t.Logf("%s: %v: %d more lists count %d bytes made and %d held", c.Name, b, codegentest.HeldMemoryLists, made, held)
			if want := c.Saved * codegentest.HeldMemoryLists; made-held != want {
				t.Errorf("%s: %v: %d more lists count %d bytes made and %d held: %d fewer, want %d", c.Name, b, codegentest.HeldMemoryLists, made, held, made-held, want)
			}
		}
	}
}

// TestDirectListsMemoryBound checks that a parse that holds lists needs no more memory than the default
// build but for the held lists themselves, one for each held repetition at each position, and their
// elements, on each grammar and input of codegentest.HeldListCases that parses. The nodes and the child
// slices that it does not make count by the chunk, so a small parse may save nothing for them.
func TestDirectListsMemoryBound(t *testing.T) {
	t.Parallel()
	const list, elem = 48, 8 // the node of a held list with the place of its elements and the pointer to both, and an element
	for _, c := range codegentest.HeldListCases() {
		off, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
		for _, in := range c.Inputs {
			for _, b := range enginesRun {
				if _, err := off.ParseWith("", in, engine.ParseOptions{Backend: b}); err != nil {
					continue
				}
				made, held := leastMemory(t, off, b, in), leastMemory(t, on, b, in)
				if held > made+list*holds(on)*(len(in)+1)+elem*len(in) {
					t.Errorf("%s: %v on %q: %d bytes, %d in the default build", c.Name, b, in, held, made)
				}
				t.Logf("%s: %v on %.20q: %d, default %d", c.Name, b, in, held, made)
			}
		}
	}
}
