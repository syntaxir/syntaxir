package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedLimitHotspot checks that a compute limit error of a generated parser reports the hotspot
// that the profile of the parse ranks first, which is empty when no rule evaluated twice at one
// position, and has no hotspot for a parse without a profile.
func TestGeneratedLimitHotspot(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds a standalone generated parser")
	}
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("hotspot")))
	for _, c := range []struct{ pkg, src, in, hotspot string }{
		// k matches at most two characters, so it stores no threshold entry and its second call at 0
		// evaluates it again.
		{"twice", `rule main = k "a" / k "b" / k "c"
rule k = "x" "x"`, "xxc", "k"},
		// Here x and y evaluate once each: the first call of x stores its threshold entry at 0, and the
		// later calls of x are memo hits, so no rule evaluated twice and the hotspot is empty.
		{"threshold", `rule main = y / x "a" / x "b" / x "c"
rule y = "x"+ "!"
rule x = "x"+`, strings.Repeat("x", 40) + "c", ""},
	} {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		files, err := codegentest.Generate(t, g, common.GenOptions{Module: "hotspot/" + c.pkg, Package: c.pkg, Start: "main", Lib: common.LibImport, Observability: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			write(filepath.Join(c.pkg, f.Path), f.Content)
		}
		write(filepath.Join(c.pkg, "hotspot_test.go"), []byte("package "+c.pkg+hotspotTest+fmt.Sprintf("\nconst in, hotspot = %q, %q\n", c.in, c.hotspot)))
	}
	codegentest.GoVetAndTest(t, dir, true)
}

// hotspotTest is the test of a generated package, after its package clause and before the constants of
// its case: in is the input and hotspot the rule that the limit error names.
const hotspotTest = `

import (
	"errors"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinstrument "syntaxir.dev/sxir/pkg/runtime/instrument"
)

func TestHotspot(t *testing.T) {
	// One unit less than the parse needs, so the check that fails comes after every evaluation.
	need := uint64(1)
	for {
		if _, err := Parse(in, WithLimits(Limits{Compute: need})); err == nil {
			break
		}
		if need++; need > 5000 {
			t.Fatal("the parse needs more than 5000 units")
		}
	}
	limits := WithLimits(Limits{Compute: need - 1})
	var profile sxirinstrument.Profile
	_, err := Parse(in, limits, sxirruntime.WithProfile(&profile))
	var le *sxirruntime.LimitError
	if !errors.As(err, &le) || le.Kind != sxirruntime.LimitCompute {
		t.Fatalf("got %v, want a compute limit error", err)
	}
	// Hotspot is the rule with the most evaluations at one position, at least 2 (parsing.md, Hotspot).
	if le.Hotspot != hotspot || strings.Contains(le.Error(), "hotspot rule "+hotspot) != (hotspot != "") {
		t.Errorf("hotspot %q, want %q, error %q", le.Hotspot, hotspot, le.Error())
	}
	_, err = Parse(in, limits)
	if !errors.As(err, &le) || le.Hotspot != "" {
		t.Errorf("without a profile: %v", err)
	}
}
`
