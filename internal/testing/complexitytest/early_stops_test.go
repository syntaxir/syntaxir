package complexitytest

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestEarlyStopsAllocateInPlace checks that a loop or a cast in a predicate that ends at the first element does not copy
// the shared list that it reads (codegentest.EarlyStops): on every backend, a parse allocates at most
// codegentest.ElemReadSlack bytes for each item of the run above the parse whose predicate reads no element, where a copy
// of the list would allocate in proportion to the rest of the run at each item. It is not parallel: it measures the bytes
// that the process allocates.
func TestEarlyStopsAllocateInPlace(t *testing.T) {
	p, err := Compile(codegentest.EarlyStopGrammar())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Backends {
		for _, n := range codegentest.EarlyStopSizes {
			parse := func(k int) uint64 {
				return elemReadBytes(t, p, strconv.Itoa(k)+":"+strings.Repeat("a", n), b)
			}
			parse(codegentest.EarlyStopBase) // allocates what the parser keeps for the later parses
			base := parse(codegentest.EarlyStopBase)
			t.Logf("no read %s n=%d: %d bytes for each item", BackendName(b), n, base/uint64(n))
			for k, stop := range codegentest.EarlyStops {
				if got := parse(k); got > base+codegentest.ElemReadSlack*uint64(n) {
					t.Errorf("early stop %s %s n=%d: %d bytes for each item above the parse without a read: it copies the list", stop.Name, BackendName(b), n, (got-base)/uint64(n))
				}
			}
		}
	}
}

// TestEarlyStopsCopyMutantFails checks that TestEarlyStopsAllocateInPlace is not vacuous: with the engine taking every
// list as one that it can have without a copy (valFlat), by copying it, each early stop fails on every backend.
func TestEarlyStopsCopyMutantFails(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs the test on a mutated source")
	}
	path, src := mutanttest.Source(t, "internal/runtime/state/action_value.go")
	const old = "\tif t, d := valueimpl.Follow(n, 0); d == 0 && D(t).Chunked() == nil {\n\t\treturn D(t).MaterializeElems(nil), true\n\t}\n\treturn nil, false\n"
	if strings.Count(string(src), old) != 1 {
		t.Fatalf("action_value.go has no single %q", old)
	}
	mutated := strings.Replace(string(src), old, "\tt, d := valueimpl.Follow(n, 0)\n\treturn D(t).MaterializeElemsAt(d, valueimpl.ShiftHeap), true\n", 1)
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), childexec.ModuleGoFlags()), nil, []mutanttest.Mutant{{
		Replace: map[string]string{path: mutated},
		Pkgs:    []string{"./internal/testing/complexitytest"},
		Run:     "^TestEarlyStopsAllocateInPlace$",
	}})
	out, err := b.Test(0)
	if err == nil {
		t.Fatalf("the early stops pass with the engine copying the lists:\n%s", out)
	}
	for _, stop := range codegentest.EarlyStops {
		for _, be := range Backends {
			want := "early stop " + stop.Name + " " + BackendName(be) + " n=2000: "
			if !slices.ContainsFunc(strings.Split(string(out), "\n"), func(l string) bool {
				return strings.Contains(l, want) && strings.HasSuffix(l, "it copies the list")
			}) {
				t.Errorf("the mutant does not fail %q:\n%s", want, out)
			}
		}
	}
}
