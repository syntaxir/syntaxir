//go:build sxir_long

package print_test

import (
	"path"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestGeneratedReaderEndsMutants is the negative control of TestGeneratedReaderEndsAtLimit: a library
// that leaves out the check before a demand that ends the parse, or that counts the characters before
// that demand after it, must break the decision of the compute limit. Without a mutant the test passes.
// The check before the longest input of a stream in code points has no mutant, as its input is longer than 2^31 bytes.
func TestGeneratedReaderEndsMutants(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if bad := readerEndsMismatches(t, codegentest.LibCopy()); len(bad) > 0 {
		t.Fatalf("%d mismatches without a mutant, the first %s", len(bad), bad[0])
	}
	for _, m := range []struct {
		name   string
		edit   mutanttest.Edit
		broken string
	}{
		{"no check before an error of the reader", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go",
			Old: "if p.Stream.asked {\n\t\tp.demandCheckRead()\n", New: "if p.Stream.asked {\n"}, "error at"},
		{"no check before a panic of the reader", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go",
			Old: "if !returned {\n\t\t\tp.demandCheckRead()\n", New: "if !returned {\n"}, "panic at"},
		{"no compute limit at the end of a read", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
			Old: "p.units.mem.checkMemory()\n\t}\n\tp.unitsExceeded()\n", New: "p.units.mem.checkMemory()\n\t}\n"}, "panic at"},
		{"no check before the Input limit", mutanttest.Edit{File: "pkg/runtime/libgo/stream.go",
			Old: "\t\t\ts.demanded = before\n\t\t\tp.demandCheck()\n", New: "\t\t\ts.demanded = before\n"}, "Input at"},
		{"a sequence of classes counts at its end", mutanttest.Edit{File: "pkg/runtime/libgo/units.go",
			Old: "ClassesSkipLogical(steps []ClassStep) bool {\n\tif p.Stream != nil {", New: "ClassesSkipLogical(steps []ClassStep) bool {\n\tif false {"}, "error at"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			applied := false
			lib := codegentest.LibCopyWith(t, func(name, src string) string {
				if name != path.Base(m.edit.File) {
					return src
				}
				out, err := m.edit.Apply(src)
				if err != nil {
					t.Fatal(err)
				}
				applied = true
				return out
			}, nil)
			if !applied {
				t.Fatalf("the library has no %s", m.edit.File)
			}
			bad := readerEndsMismatches(t, lib)
			for _, b := range bad {
				if strings.HasPrefix(b, "generated") && strings.Contains(b, m.broken) {
					return
				}
			}
			t.Errorf("the mutant breaks no run ended by %q; %d mismatches", m.broken, len(bad))
		})
	}
}
