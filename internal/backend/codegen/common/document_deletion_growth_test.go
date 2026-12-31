package common_test

import (
	"fmt"
	goruntime "runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// deletionGrowthGrammar matches a run of x, with a memo entry at each position.
const deletionGrowthGrammar = `@start
rule main = s* $$
rule s = "x" / "a" "b"
`

// deletionGrowthSizes are the lengths n of the texts.
var deletionGrowthSizes = []int{6000, 12000, 24000}

// TestDocumentParseAfterALargeDeletionAllocatesInProportion parses n x, a character that no rule matches and
// n x, deletes the first half with that character, and parses the rest, whose memo the first parse did not
// reach. The bytes that the second parse allocates must grow with n: when the slots of the deleted
// positions limit the growth of the memo table, each store copies the whole table, and they grow with its
// square. The bytes are those of the process, so the test does not run in parallel with others.
// The generated parsers have the same test in the long tier.
func TestDocumentParseAfterALargeDeletionAllocatesInProportion(t *testing.T) {
	prog := compileBare(t, deletionGrowthGrammar)
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		var bytes []uint64
		for _, n := range deletionGrowthSizes {
			opts := engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: runtime.Unlimited}}
			d, err := prog.NewDocumentWith("main", strings.Repeat("x", n)+"!"+strings.Repeat("x", n), opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.ParseWith(opts); err == nil {
				t.Fatal("the text with ! parses")
			}
			if err := d.Edit(0, n+1, ""); err != nil {
				t.Fatal(err)
			}
			var before, after goruntime.MemStats
			goruntime.ReadMemStats(&before)
			_, err = d.ParseWith(opts)
			goruntime.ReadMemStats(&after)
			if err != nil {
				t.Fatal(err)
			}
			bytes = append(bytes, after.TotalAlloc-before.TotalAlloc)
		}
		checkDeletionGrowth(t, fmt.Sprint(b), bytes)
	}
}

// checkDeletionGrowth fails when the bytes at the sizes grow faster than the text.
func checkDeletionGrowth(t *testing.T, name string, bytes []uint64) {
	t.Helper()
	t.Logf("%s: n = %v: %v bytes", name, deletionGrowthSizes, bytes)
	if first, last := bytes[0], bytes[len(bytes)-1]; last > 6*first {
		t.Errorf("%s: %d bytes, and %d for four times the text, want at most 6 times as many", name, first, last)
	}
}
