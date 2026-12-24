package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedReadsObserveNoMemory checks that a read of a generated Go stream observes no memory
// count (spec/runtime/parsing.md, Memory Limit): the count of ReadSizesGrowth is at its most between
// two deliveries, and the least Memory that its parse passes is the same however the reader splits the
// input. Its negative control is a library whose streams observe the count before each read.
func TestGeneratedReadsObserveNoMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	t.Run("library", func(t *testing.T) {
		t.Parallel()
		if out, err := runReadSizesGrowth(t, codegentest.LibCopy()); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	})
	t.Run("reads observe the count", func(t *testing.T) {
		t.Parallel()
		const read = "func (p *Parser) streamRead() {\n"
		found := false
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != "stream.go" {
				return src
			}
			found = strings.Contains(src, read)
			return strings.Replace(src, read, read+"\tif p.units.on {\n\t\tp.unitsObserve()\n\t}\n", 1)
		}, nil)
		if !found {
			t.Fatalf("stream.go does not declare %q", read)
		}
		out, err := runReadSizesGrowth(t, lib)
		if err == nil || !strings.Contains(out, "least memory with reads of") {
			t.Errorf("the least memory does not depend on the read sizes: %v\n%s", err, out)
		}
	})
}

// runReadSizesGrowth runs the read-size test of memoryLimitReadSizesConsumer on the stream parser of
// ReadSizesGrowth, generated against the library copy in lib.
func runReadSizesGrowth(t *testing.T, lib string) (string, error) {
	t.Helper()
	g, err := parseTest(codegentest.ReadSizesGrowth)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	codegentest.GeneratePackageIn(t, dir, "memreads", "memgrowth", g, common.GenOptions{Start: "main", Stream: true})
	for name, data := range map[string]string{
		"go.mod":                      codegentest.GoModAt("memreads", lib),
		"memgrowth/memgrowth_test.go": memoryLimitReadSizesConsumer("memgrowth", readSizesNodeStreamParse),
		"memgrowth/input.txt":         codegentest.ReadSizesGrowthInput,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
