package print_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedMatchCellsScratch is the proof that a typed result keeps none of the match cells of its
// parse: a result that holds one string node of a parse that built many keeps a heap that does not grow
// with them, under every storage setting, and a match published into two fields is one node.
func TestGeneratedMatchCellsScratch(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedMatchCellsScratch)
}

func testGeneratedMatchCellsScratch(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type Root = { Count int; Last node[string]; Again node[string] }
rule main Root = items:item* last:mark "!" $$ => Root{Count: len($items), Last: $last, Again: $last}
rule item node[string] = x:[a-z] #atomic => $x
rule mark node[string] = x:[A-Z] #atomic => $x`)
	if err != nil {
		t.Fatal(err)
	}
	for _, conv := range []bool{false, true} {
		for _, variant := range typedAllocatorControls {
			t.Run(strconv.FormatBool(conv)+"/"+variant.name, func(t *testing.T) {
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "cells", Start: "main", Types: true,
					NoOpt: slices.Concat(codegentest.ConvertIf(conv), codegentest.NoOptIf(variant.objects, "typed-object-slabs"), codegentest.NoOptIf(variant.lists, "typed-list-slabs"), codegentest.NoOptIf(variant.legacy, "typed-output-bootstrap"))})
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				for name, data := range map[string][]byte{
					"parser.go": code, "cells_test.go": []byte(matchCellsFixture + "\nconst converted = " + strconv.FormatBool(conv) + "\n"),
					"go.mod": []byte(codegentest.GoMod("cells")),
				} {
					if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				cmd := exec.Command("go", "test", "-count=1", "-run", "^TestMatchCells")
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("generated match cells: %v\n%s", err, out)
				}
			})
		}
	}
}

const matchCellsFixture = `package cells

import (
	"runtime"
	"strings"
	"testing"
)

// heap returns the bytes of the live heap after collections that empty the pools of parsers.
func heap() uint64 {
	var m runtime.MemStats
	for range 3 {
		runtime.GC()
	}
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func TestMatchCells(t *testing.T) {
	const n = 1 << 18
	input := strings.Repeat("a", n) + "Z!"
	if _, err := ParseValue(input); err != nil { // warm the package's state
		t.Fatal(err)
	}
	before := heap()
	v, err := ParseValue(input)
	if err != nil {
		t.Fatal(err)
	}
	retained := int64(heap()) - int64(before)
	if v.Count != n || v.Last == nil || v.Last.Value != "Z" || v.Last.Start != n || v.Last.End != n+1 {
		t.Fatalf("result: count %d, last %+v", v.Count, v.Last)
	}
	if !converted && v.Again != v.Last {
		t.Error("a match published into two fields is two nodes")
	}
	// The cells of the n matches take 40 bytes each; a result that kept the chunk of its last match would
	// keep at least 1/33 of them, about 320 KB, under typed chunk growth. The bound leaves room for the
	// few kilobytes the runtime's own state varies by between two snapshots of a loaded machine.
	if retained > 64<<10 {
		t.Errorf("the result keeps %d bytes of a parse of %d matches", retained, n+1)
	}
	runtime.KeepAlive(v)
}
`
