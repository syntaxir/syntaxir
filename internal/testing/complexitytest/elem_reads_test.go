package complexitytest

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	sxrt "syntaxir.dev/sxir/pkg/runtime"
)

// elemReadBytes returns the bytes that the parse of input on b allocates.
func elemReadBytes(t *testing.T, p *engine.Parser, input string, b engine.Backend) uint64 {
	t.Helper()
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	_, err := p.Parse(input, engine.WithBackend(b), engine.WithLimits(sxrt.Limits{Compute: 1 << 40}))
	runtime.ReadMemStats(&m1)
	if err != nil {
		t.Fatalf("%s: %v", BackendName(b), err)
	}
	return m1.TotalAlloc - m0.TotalAlloc
}

// TestElemReadsAllocateInPlace checks that no element-reading path of the engine copies the walk it reads
// (codegentest.ElemReadPaths): on every backend, each path that builds no list allocates at most
// codegentest.ElemReadSlack bytes per element above len, where a copy of the walk would allocate in
// proportion to the rest of the run at every item. It is not parallel: it measures the bytes that the
// process allocates.
func TestElemReadsAllocateInPlace(t *testing.T) {
	p, err := Compile(codegentest.ElemReadGrammar())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Backends {
		for _, n := range codegentest.ElemReadSizes {
			base := elemReadBytes(t, p, codegentest.ElemReadInput(0, n), b)
			for k, path := range codegentest.ElemReadPaths {
				if k == 0 || path.Builds {
					continue
				}
				got := elemReadBytes(t, p, codegentest.ElemReadInput(k, n), b)
				if got > base+codegentest.ElemReadSlack*uint64(n) {
					t.Errorf("path %s %s n=%d: %d bytes, %d per element above len %d (most %d): the read copies the walk",
						path.Name, BackendName(b), n, got, int64(got-base)/int64(n), base, codegentest.ElemReadSlack)
				}
			}
		}
	}
}

// TestElemReadsCopyMutantFails checks that TestElemReadsAllocateInPlace is not vacuous: with the
// engine copying the elements of a list at a distance or in chunks (valFlat), every path that reads elements
// without building a list fails on every backend.
func TestElemReadsCopyMutantFails(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs the test on a mutated source")
	}
	path, src := mutanttest.Source(t, "internal/runtime/state/action_value.go")
	old := codegentest.ValFlatText
	if strings.Count(string(src), old) != 1 {
		t.Fatalf("action_value.go has no single %q", old)
	}
	mutated := strings.Replace(string(src), old, codegentest.ValFlatCopies, 1)
	b := mutanttest.NewBatch(t, codegentest.ModuleRoot(), append(os.Environ(), childexec.ModuleGoFlags()), nil, []mutanttest.Mutant{{
		Replace: map[string]string{path: mutated},
		Pkgs:    []string{"./internal/testing/complexitytest"},
		Run:     "^TestElemReadsAllocateInPlace$",
	}})
	out, err := b.Test(0)
	if err == nil {
		t.Fatalf("the element reads pass with node.children copying the walk:\n%s", out)
	}
	for _, p := range codegentest.ElemReadPaths {
		if p.Name == "len" || p.Name == "conversion" || p.Builds {
			continue
		}
		for _, be := range Backends {
			if want := fmt.Sprintf("path %s %s n=", p.Name, BackendName(be)); !strings.Contains(string(out), want) {
				t.Errorf("the mutant does not fail %q:\n%s", want, out)
			}
		}
	}
}
