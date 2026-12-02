//go:build sxir_long

package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestEqualUnitsMultiByteMutants checks that the multi-byte case of the units corpus reaches each
// site of a generated Go parser that counts the input it advances over in place: a parser whose
// site counts the bytes of a range instead of its characters, or compares a span of bytes with a hot
// span of characters, must disagree with the engine on that case.
func TestEqualUnitsMultiByteMutants(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	var cases []codegentest.Case
	for _, c := range codegentest.EqualUnitsCases() {
		if c.Name == "multi-byte input" {
			cases = append(cases, c)
		}
	}
	if len(cases) != 1 {
		t.Fatal("the units corpus has no multi-byte case")
	}
	bytesIn := "p.Units += uint64(p.Pos - start)"
	// Each library mutant replaces old by new once in the body of the function fn of the file.
	lib := []struct{ file, fn, old, new string }{
		{"units.go", "MatchLiteralLogical", "p.Units += p.unitsIn(start, p.Pos)", bytesIn},
		{"units.go", "MatchLiteralFoldLogical", "p.Units += p.unitsIn(start, p.Pos)", bytesIn},
		{"units.go", "MatchAnyLogical", "p.Units += p.unitsIn(start, p.Pos)", bytesIn},
		{"units.go", "ClassSkipLogical", "p.Units += p.unitsIn(start, p.Pos)", bytesIn},
		{"units.go", "skipTerminalL", "p.Units += p.unitsIn(start, p.Pos)", bytesIn},
		{"units.go", "SkipRunUnits", "p.unitsIn(from, p.Pos)", "uint64(p.Pos - from)"},
		{"scan_sites.go", "scanWalked", "p.position(min(p.Pos, c.end))-p.position(start)", "min(p.Pos, c.end)-start"},
		{"skip_walks.go", "walked", "p.position(min(p.Pos, c.end))-p.position(start)", "min(p.Pos, c.end)-start"},
	}
	for _, m := range lib {
		t.Run(m.fn, func(t *testing.T) {
			t.Parallel()
			applied := false
			dir := codegentest.LibCopyWith(t, func(name, src string) string {
				if name != m.file {
					return src
				}
				out, ok := replaceInFunc(src, m.fn, m.old, m.new)
				if !ok {
					t.Fatalf("%s: %s has no %q", m.file, m.fn, m.old)
				}
				applied = true
				return out
			}, nil)
			if !applied {
				t.Fatalf("the library has no %s", m.file)
			}
			if len(codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, dir, cases, common.GenOptions{}, nil)) == 0 {
				t.Errorf("a parser whose %s counts bytes agrees with the engine on the multi-byte case", m.fn)
			}
		})
	}
	// The printed literal advance charges its characters, not its bytes.
	t.Run("printed literal", func(t *testing.T) {
		t.Parallel()
		mutate := func(b []byte) []byte {
			return []byte(strings.ReplaceAll(string(b), "&p.WideMask)", "&-1)"))
		}
		if len(codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, common.GenOptions{}, mutate)) == 0 {
			t.Error("a parser whose printed literals count bytes agrees with the engine on the multi-byte case")
		}
	})
}

// replaceInFunc replaces the first old in the body of the function or method fn of src by new.
func replaceInFunc(src, fn, old, new string) (string, bool) {
	at := -1
	for _, head := range []string{"func " + fn + "(", ") " + fn + "("} {
		if i := strings.Index(src, head); i >= 0 {
			at = i
			break
		}
	}
	if at < 0 {
		return src, false
	}
	end := len(src)
	if i := strings.Index(src[at+1:], "\nfunc "); i >= 0 {
		end = at + 1 + i
	}
	i := strings.Index(src[at:end], old)
	if i < 0 {
		return src, false
	}
	i += at
	return src[:i] + new + src[i+len(old):], true
}
