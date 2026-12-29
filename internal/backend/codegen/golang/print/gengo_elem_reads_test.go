package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestElemReadsMaterializeNothing checks that no element-reading path of the typed library materializes the
// walk it reads: indexing, the iterating built-in functions, concat, casts and conversions of the walks of a
// keyed run read their elements in place, so the Document parse materializes no child.
func TestElemReadsMaterializeNothing(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.ElemReadsTypedCheck(t)
	if !passed {
		t.Fatalf("an element read materializes its walk on the typed library:\n%s", out)
	}
	for _, p := range codegentest.ElemReadPaths {
		if !strings.Contains(out, "elem reads "+p.Name+" n=") {
			t.Fatalf("the element reads printed nothing for %s:\n%s", p.Name, out)
		}
	}
}

// TestElemReadsAllocateInPlace checks the element-reading paths of the untyped library: each path that
// builds no list allocates no more than a constant per element above len, where a read that copied its walk
// would allocate in proportion to the rest of the run at every item.
func TestElemReadsAllocateInPlace(t *testing.T) {
	t.Parallel()
	passed, out := codegentest.ElemReadsUntypedCheck(t)
	if !passed {
		t.Fatalf("an element read copies its walk on the untyped library:\n%s", out)
	}
	for _, p := range codegentest.ElemReadPaths {
		if !strings.Contains(out, "elem reads "+p.Name+" n=") {
			t.Fatalf("the element reads printed nothing for %s:\n%s", p.Name, out)
		}
	}
}

// elemReadControl runs check with the library changed as spec says, and requires it to fail for each
// path of want, and for no other path.
func elemReadControl(t *testing.T, spec string, check func(*testing.T) (bool, string), want map[string]bool) {
	t.Helper()
	t.Setenv(codegentest.GoLibPatchEnv, spec)
	passed, out := check(t)
	if passed {
		t.Fatalf("the check passed with the reads materializing; it proves nothing:\n%s", out)
	}
	for _, p := range codegentest.ElemReadPaths {
		failed := strings.Contains(out, "path "+p.Name+" n=")
		if failed != want[p.Name] {
			t.Errorf("path %s: failed %v with the mutant, want %v", p.Name, failed, want[p.Name])
		}
	}
	if t.Failed() {
		t.Logf("output:\n%s", out)
	}
}

// TestElemReadsTypedControl checks that TestElemReadsMaterializeNothing is not vacuous: with the typed
// library reading the children of a lazy node by materializing them, every path that reads elements fails.
// len reads only the length and conversion shares the children, so neither fails.
func TestElemReadsTypedControl(t *testing.T) {
	want := map[string]bool{}
	for _, p := range codegentest.ElemReadPaths {
		want[p.Name] = p.Name != "len" && p.Name != "conversion"
	}
	elemReadControl(t, codegentest.MaterializeTItemsSpec(), codegentest.ElemReadsTypedCheck, want)
}

// TestElemReadsRetypeControl checks the conversion path: with a conversion that materializes the children
// of a lazy node, the conversion fails, and no other path does.
func TestElemReadsRetypeControl(t *testing.T) {
	elemReadControl(t, codegentest.MaterializeRetypeSpec(), codegentest.ElemReadsTypedCheck, map[string]bool{"conversion": true})
}

// TestElemReadsUntypedControl checks that TestElemReadsAllocateInPlace is not vacuous: with node.children
// copying the walk, every path that reads elements without building a list fails. len reads no element,
// the conversion shares the list, and map and concat are not checked for their allocation.
func TestElemReadsUntypedControl(t *testing.T) {
	want := map[string]bool{}
	for _, p := range codegentest.ElemReadPaths {
		want[p.Name] = p.Name != "len" && p.Name != "conversion" && !p.Builds
	}
	elemReadControl(t, codegentest.CopyItemsSpec(), codegentest.ElemReadsUntypedCheck, want)
}
