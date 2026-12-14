//go:build sxir_long

package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedGoRecoveredErrorsCopiesFail is the negative control of the bytes that
// TestGeneratedGoRecoveredErrorsLinear measures: with a library whose rec.since copies the errors of
// the lists it takes, rather than sharing them, the generated parsers count the same compute units
// and must fail the check of the bytes they allocate.
func TestGeneratedGoRecoveredErrorsCopiesFail(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const share = "l := &errList{entries: appendSpend(p, make([]recEntry, 0, len(after)), after), n: countRecErrors(after)}"
	const copies = "var flat []recEntry\n\tfor _, e := range appendRecErrors(nil, after) {\n\t\tflat = append(flat, recEntry{err: e})\n\t}\n\tl := &errList{entries: flat, n: countRecErrors(after)}"
	patched := 0
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != "recovered.go" {
			return src
		}
		patched = strings.Count(src, share)
		return strings.Replace(src, share, copies, 1)
	}, nil)
	if patched != 1 {
		t.Fatalf("recovered.go has %d copies of the list that rec.since makes, want 1", patched)
	}
	cmd := childexec.Command("go", "test", "-count=1", "-vet=off", "./...")
	cmd.Dir = writeRecoveredLinear(t, lib)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("the generated parsers passed with a library that copies recovered errors:\n%s", out)
	}
	for _, pkg := range []string{"right", "left"} {
		if !strings.Contains(string(out), "FAIL\trecoveredlinear/"+pkg) {
			t.Errorf("package %s did not fail:\n%s", pkg, out)
		}
	}
	if strings.Contains(string(out), "Compute grows faster") || strings.Count(string(out), "allocation grows faster than the input") != 2 {
		t.Fatalf("the parsers failed for another reason than the bytes they allocate:\n%s", out)
	}
}
