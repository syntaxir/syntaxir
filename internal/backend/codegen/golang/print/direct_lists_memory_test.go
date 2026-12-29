package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestDirectListsMemory is the engines' TestDirectListsMemory (opttest) for the generated Go parser: each more
// list counts the same bytes less with direct-lists on.
func TestDirectListsMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	for _, c := range codegentest.HeldMemoryCases() {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			// more returns by how much the least memory of the input More exceeds that of Less.
			more := func(o common.GenOptions) int {
				o.Package, o.Module, o.Start, o.Lib = "peak", "stackpeak/peak", "main", common.LibEmbed
				files, err := codegentest.Generate(t, g, o)
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				write := func(name string, data []byte) {
					path := filepath.Join(dir, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, data, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				write("go.mod", []byte(codegentest.GoMod("stackpeak")))
				write("main.go", []byte(fmt.Sprintf(stackPeakMain, c.More, c.Less)))
				for _, f := range files {
					write("peak/"+f.Path, f.Content)
				}
				cmd := childexec.Command("go", "run", ".")
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				f := strings.Fields(string(out))
				if len(f) != 2 {
					t.Fatalf("output %q", out)
				}
				a, err1 := strconv.Atoi(f[0])
				b, err2 := strconv.Atoi(f[1])
				if err1 != nil || err2 != nil {
					t.Fatalf("output %q", out)
				}
				return a - b
			}
			made, held := more(common.GenOptions{}), more(directLists())
			t.Logf("%d more lists count %d bytes made and %d held", codegentest.HeldMemoryLists, made, held)
			if want := c.Saved * codegentest.HeldMemoryLists; made-held != want {
				t.Errorf("%d more lists count %d bytes made and %d held: %d fewer, want %d", codegentest.HeldMemoryLists, made, held, made-held, want)
			}
		})
	}
}
