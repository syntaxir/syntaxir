package print

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/typescript/lib"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// TestGrowthBitsMatchModel checks that the TypeScript library gives a bit in present sets to as many
// growths of a cycle as the executable model does, which the conformance cases of the dependency
// memo assume.
func TestGrowthBitsMatchModel(t *testing.T) {
	src, err := fs.ReadFile(lib.FS, "lib.ts")
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("\nconst maxGrowthBits = %d;\n", ref.CtxGrowthBits); !strings.Contains(string(src), want) {
		t.Fatalf("lib.ts does not declare %q, the number of growths with a bit in the model", strings.TrimSpace(want))
	}
}
