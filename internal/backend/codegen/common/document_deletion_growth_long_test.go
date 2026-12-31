//go:build sxir_long

package common_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedDocumentParseAfterALargeDeletionAllocatesInProportion is
// TestDocumentParseAfterALargeDeletionAllocatesInProportion for Parse and ParseValue of generated Go.
func TestGeneratedDocumentParseAfterALargeDeletionAllocatesInProportion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a generated Go program")
	}
	codegentest.EachMode(t, testGeneratedDeletionGrowth)
}

func testGeneratedDeletionGrowth(t *testing.T) {
	for _, l := range strings.Split(strings.TrimSpace(runDeletionGrowthGo(t)), "\n") {
		var name string
		bytes := make([]uint64, len(deletionGrowthSizes))
		if _, err := fmt.Sscan(l, &name, &bytes[0], &bytes[1], &bytes[2]); err != nil {
			t.Fatalf("%q: %v", l, err)
		}
		checkDeletionGrowth(t, "generated Go "+name, bytes)
	}
}

// runDeletionGrowthGo runs the parses on the Document of a generated Go parser and returns a line for Parse and
// one for ParseValue: the name and the bytes at each size.
func runDeletionGrowthGo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("fixture")), 0o644); err != nil {
		t.Fatal(err)
	}
	s := codegentest.DocumentSession{Name: "deletion-growth", Grammar: deletionGrowthGrammar}
	codegentest.GeneratePackageIn(t, dir, "fixture", "p", s.Parse(t), common.GenOptions{Start: "main", Document: true, Types: true})
	if err := os.MkdirAll(filepath.Join(dir, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	sizes := strings.Trim(strings.ReplaceAll(fmt.Sprint(deletionGrowthSizes), " ", ", "), "[]")
	if err := os.WriteFile(filepath.Join(dir, "main", "main.go"), []byte(strings.Replace(deletionGrowthGo, "SIZES", sizes, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

const deletionGrowthGo = `package main

import (
	"fmt"
	"runtime"
	"strings"

	p "fixture/p"
)

func main() {
	run("Parse", func(d *p.Document) error { _, err := d.Parse(); return err })
	run("ParseValue", func(d *p.Document) error { _, err := d.ParseValue(); return err })
}

func run(name string, parse func(*p.Document) error) {
	fmt.Print(name)
	for _, n := range []int{SIZES} {
		d, err := p.NewDocument(strings.Repeat("x", n) + "!" + strings.Repeat("x", n))
		if err != nil {
			panic(err)
		}
		if parse(d) == nil {
			panic("the text with ! parses")
		}
		if err := d.Edit(0, n+1, ""); err != nil {
			panic(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err = parse(d)
		runtime.ReadMemStats(&after)
		if err != nil {
			panic(err)
		}
		fmt.Print(" ", after.TotalAlloc-before.TotalAlloc)
	}
	fmt.Println()
}
`
