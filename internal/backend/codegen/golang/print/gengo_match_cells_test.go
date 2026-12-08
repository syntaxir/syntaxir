package print_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedMatchCellsScratch is the proof that a typed result keeps none of the match cells of its
// parse: a result that holds one string node of a parse whose memo entries held many cells, of the
// alternatives that failed after them, keeps a heap that does not grow with them, under every storage
// setting. A match published into two fields is one node, and so is the match that a call stores in the
// memo and the memo hit of a later call at its position, published into two fields. word and space call
// a rule, so that they are not transient and the parse memoizes them: the first call of such a rule at a
// position evaluates it, the second evaluates it again and stores it, and the third hits.
func TestGeneratedMatchCellsScratch(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedMatchCellsScratch)
}

func testGeneratedMatchCellsScratch(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type Root = { Last node[string]; Again node[string]; Stored node[string]; Hit node[string] }
rule main Root = entry* space stored:space hit:space last:mark "!" $$ => Root{Last: $last, Again: $last, Stored: $stored, Hit: $hit}
rule entry node[string] = assign / call / end
rule assign node[string] = n:word "=" => $n
rule call node[string] = n:word "(" => $n
rule end node[string] = n:word ";" => $n
rule word node[string] = x:letters => $x
rule letters node[string] = x:[a-z]+ #atomic => $x
rule space node[string] = x:blanks => $x
rule blanks node[string] = x:[ ]* #atomic => $x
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
				cmd := childexec.Command("go", "test", "-count=1", "-run", "^TestMatchCells")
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
	const n = 1 << 17
	input := strings.Repeat("a;", n) + "Z!"
	if _, err := ParseValue(input); err != nil { // warm the package's state
		t.Fatal(err)
	}
	before := heap()
	v, err := ParseValue(input)
	if err != nil {
		t.Fatal(err)
	}
	retained := int64(heap()) - int64(before)
	if v.Last == nil || v.Last.Value != "Z" || v.Last.Start != 2*n || v.Last.End != 2*n+1 || v.Hit == nil || v.Hit.Start != 2*n || v.Hit.End != 2*n {
		t.Fatalf("result: last %+v, hit %+v", v.Last, v.Hit)
	}
	if !converted && v.Again != v.Last {
		t.Error("a match published into two fields is two nodes")
	}
	if !converted && v.Hit != v.Stored {
		t.Error("a memo hit and the call that stored it, published into two fields, are two nodes")
	}
	// Each entry evaluates its word in assign, which fails at ";", again in call, which stores it in the
	// memo and fails at "(", and takes it from the memo in end; the memo entries hold the cells to the end
	// of the parse, and the cells of the n words take 40 bytes each. A result that kept the chunk of its
	// last match would keep at least 1/33 of them, about 160 KB, under typed chunk growth. The bound
	// leaves room for the few kilobytes the runtime's own state varies by between two snapshots of a
	// loaded machine.
	if retained > 64<<10 {
		t.Errorf("the result keeps %d bytes of a parse of %d memo-held matches", retained, n)
	}
	runtime.KeepAlive(v)
}
`
