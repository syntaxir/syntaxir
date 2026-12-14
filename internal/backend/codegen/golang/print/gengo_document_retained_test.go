package print_test

import (
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDocumentRetainedFlatInEdits checks that the heap a generated Document keeps alive does not grow with
// the number of edits made to it: after 0, 256 and 1,024 spread edits, of json and of a flat list, the heap
// stays within 1.2 times the heap of the first parse. Each dead list node of a reparse must be reclaimed,
// not kept alive by the live nodes of its allocation.
func TestDocumentRetainedFlatInEdits(t *testing.T) {
	if testing.Short() {
		t.Skip("runs generated Go programs")
	}
	codegentest.NeedsBudgetControls(t)
	jsonSrc, err := os.ReadFile("../../../../../testdata/grammars/json/json.sxir")
	if err != nil {
		t.Fatal(err)
	}
	// About 131 KB each.
	json := "[" + strings.Repeat("1,", 65000-1) + "1]"
	items := strings.Repeat("ab;", 43690)
	const itemsSrc = "@start\nrule main = item* $$\nrule item = name \";\"\nrule name = [a-z]+\n"
	for _, c := range []struct {
		name, src, text string
	}{
		{"json", string(jsonSrc), json},
		{"items", itemsSrc, items},
	} {
		t.Run(c.name, func(t *testing.T) {
			heaps := codegentest.RunDocumentRetainedGo(t, c.src, c.text, []int{0, 256, 1024})
			base := heaps[0]
			for _, k := range []int{256, 1024} {
				if h := heaps[k]; h > base+base/5 {
					t.Errorf("heap after %d edits is %d bytes, more than 1.2 times the %d after the first parse", k, h, base)
				}
			}
			t.Logf("heap bytes after 0, 256, 1024 edits: %d, %d, %d", base, heaps[256], heaps[1024])
		})
	}
}
