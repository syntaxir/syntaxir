//go:build sxir_long

package print_test

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

var positionMarkReset = regexp.MustCompile(`p\.Reset\((x[0-9]+)\)`)

// asPositionMarks prints every mark of src as a position-only mark, as a printer that took each mark to
// save the position alone would.
func asPositionMarks(src []byte) []byte {
	s := strings.ReplaceAll(string(src), "p.Mark()", "p.PosMark()")
	return []byte(positionMarkReset.ReplaceAllString(s, "p.Pos = $1.Pos"))
}

// TestGeneratedPositionMarksMutant is the negative control of TestGeneratedPositionMarks: with every
// mark printed as a position-only mark, the parsers of each case whose alternative changes a part of
// the state besides the position must differ from the engine.
func TestGeneratedPositionMarksMutant(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedPositionMarksMutant)
}

func testGeneratedPositionMarksMutant(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	for _, c := range positionMarkCases() {
		if c.part == "none" {
			continue
		}
		t.Run(c.part, func(t *testing.T) {
			t.Parallel()
			if got := positionMarkMismatches(t, goBin, []positionMarkCase{c}, asPositionMarks); len(got) == 0 {
				t.Errorf("%s: the parsers with position-only marks agree with the engine", c.Name)
			}
		})
	}
}
