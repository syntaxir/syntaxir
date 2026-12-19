//go:build sxir_long

package libgo_test

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/bench/inputs"
	minidoc "syntaxir.dev/sxir/internal/bench/parsers/minilangdoc"
	minitdoc "syntaxir.dev/sxir/internal/bench/parsers/minilangtdoc"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestDocumentLiveHeapBounded checks that what a Document keeps alive does not grow with the edits
// it has parsed: the live heap after a cycle of edits stays within a small multiple of the live heap
// after the first parse, and does not grow over further cycles of the same edits. A value that a
// later parse takes over must not keep alive the other values of the parse that made it (the root
// list, its kids array, the wrappers), which a later edit replaces. Each case edits a cycle of
// distinct sites in a seeded order, each the same number of times per cycle:
//
//   - statement: a digit of the first statement of 256 of 800 functions, once per cycle; each
//     reparse builds a statement, the function's body and the root;
//   - loop: a digit of the call in the loop of each of 200 functions, once per cycle; each reparse
//     builds three lists of statements beside the list of the 200 functions;
//   - alternate: the same digit in two of 20 functions, in turn, 200 times per cycle. The first list
//     of statements that a typed parse builds is allocated on its own; the function's body and the
//     list of the 20 functions come from one generated chunk. So the body, which later parses reuse
//     until the function is edited again, keeps alive the list of the functions of the parse that
//     built it, and through it the other function's body as that parse found it, with its own
//     chunk: a chain through every parse unless the reparses allocate their lists on their own;
//   - shift: a digit inserted before that of the first statement of 256 of 800 functions and
//     deleted again, a parse after each, once per cycle. Each such parse moves the values after the
//     site: the Node form rebuilds them at their new positions and the typed form copies them. A
//     copy references only copies of the same move, so copies in chunks form no chain; but the
//     functions that later parses keep, each a copy of another move, would keep alive the chunks of
//     all those moves, with the copies of the rest of the document in them.
func TestDocumentLiveHeapBounded(t *testing.T) {
	forms := []struct {
		name string
		open func(string) (edit func(start, end int, text string) error, parse func() error, err error)
	}{
		{"node", func(s string) (func(int, int, string) error, func() error, error) {
			doc, err := minidoc.NewDocument(s)
			if err != nil {
				return nil, nil, err
			}
			return doc.Edit, func() error { _, err := doc.Parse(); return err }, nil
		}},
		{"typed", func(s string) (func(int, int, string) error, func() error, error) {
			doc, err := minitdoc.NewDocument(s)
			if err != nil {
				return nil, nil, err
			}
			return doc.Edit, func() error { _, err := doc.ParseValue(); return err }, nil
		}},
	}
	for _, c := range []struct {
		name   string
		funcs  int
		site   string // the digit to edit, as the first group
		sites  int    // the sites edited
		rounds int    // the edits of each site per cycle
		shift  bool   // insert a digit and delete it again, instead of replacing one
	}{
		{"statement", 800, `= a \* ([1-9])[0-9]* \+`, 256, 1, false},
		{"loop", 200, `\[([1-9]), 2, x`, 200, 1, false},
		{"alternate", 20, `\[([1-9]), 2, x`, 2, 200, false},
		{"shift", 800, `= a \* ([1-9])[0-9]* \+`, 256, 1, true},
	} {
		input := inputs.MinilangInput(c.funcs, 0)
		// The sites in code points, as Documents take positions.
		var sites []int
		for _, m := range regexp.MustCompile(c.site).FindAllStringSubmatchIndex(input, -1) {
			sites = append(sites, utf8.RuneCountInString(input[:m[2]]))
		}
		r := rand.New(rand.NewPCG(1, 2))
		r.Shuffle(len(sites), func(i, j int) { sites[i], sites[j] = sites[j], sites[i] })
		if len(sites) < c.sites {
			t.Fatalf("%s: the input has %d edit sites, want at least %d", c.name, len(sites), c.sites)
		}
		sites = sites[:c.sites]
		for _, f := range forms {
			t.Run(f.name+"/"+c.name, func(t *testing.T) {
				edit, parse, err := f.open(input)
				if err != nil {
					t.Fatal(err)
				}
				if err := parse(); err != nil {
					t.Fatal(err)
				}
				first := liveHeap()
				cycles := 0
				// Each edit replaces a nonzero digit with another, the next of the site's earlier
				// edits, so the text changes, keeps its length and parses. A shift inserts a digit
				// before the site's and deletes it again, so the text returns to the input and the
				// sites stay where they are.
				edits := make([]int, len(sites))
				shift := func(i, at int) {
					if err := edit(at, at, "1"); err != nil {
						t.Fatal(err)
					}
					if err := parse(); err != nil {
						t.Fatalf("cycle %d, insertion %d at %d: %v", cycles, i, at, err)
					}
					if err := edit(at, at+1, ""); err != nil {
						t.Fatal(err)
					}
				}
				runCycle := func() {
					cycles++
					for range c.rounds {
						for i, at := range sites {
							edits[i]++
							if c.shift {
								shift(i, at)
							} else if err := edit(at, at+1, string(rune('1'+edits[i]%9))); err != nil {
								t.Fatal(err)
							}
							if err := parse(); err != nil {
								t.Fatalf("cycle %d, edit %d at %d: %v", cycles, i, at, err)
							}
						}
					}
				}
				runCycle()
				warm := liveHeap()
				for range 3 {
					runCycle()
				}
				last := liveHeap()
				t.Logf("live heap: %d after the first parse, %d after one cycle, %d after four", first, warm, last)
				// The memo and the run records of a parse after an edit hold what a first parse holds,
				// plus the edit log of the cycles.
				if warm > first+first/2 {
					t.Errorf("one cycle of %d edits leaves %d bytes live, more than 1.5 times the %d of the first parse", c.sites*c.rounds, warm, first)
				}
				if last > warm+warm/8 {
					t.Errorf("three more cycles grow the live heap from %d to %d bytes", warm, last)
				}
				runtime.KeepAlive(edit)
			})
		}
	}
}

// liveHeap returns the bytes of the heap that a collection leaves live.
func liveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// TestDocumentLiveHeapBoundedMutantsFail is the proof that TestDocumentLiveHeapBounded holds the
// allocation of the values of a Document parse that may reuse earlier ones: each mutant lets such a
// parse take one kind of chunk again (the node chunks, the typed library's arenas, the generated
// typed chunks, the chunks of the moved copies), and the case that the chunk retains through fails.
// The last two mutate the generated typed parser.
func TestDocumentLiveHeapBoundedMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, "pkg/runtime/libgo", "internal/bench/parsers/minilangdoc", "internal/bench/parsers/minilangtdoc")
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
		test string
	}{
		{"node chunks", mutanttest.Edit{
			File: "pkg/runtime/libgo/lib.go",
			Old:  "func (p *Parser) reuseHistory() { p.valueShift = nodeChunkBits }",
			New:  "func (p *Parser) reuseHistory() {}",
		}, "node/statement"},
		{"typed arenas", mutanttest.Edit{File: "pkg/runtime/libgo/typed.go", Old: "\ta.single, a.ci, a.off = true, len(a.chunks), 0\n", New: ""}, "typed/statement"},
		{"generated chunks", mutanttest.Edit{File: "pkg/runtime/libgo/chunk.go", Old: "\ts.single, s.free = true, nil\n", New: ""}, "typed/alternate"},
		{"moved copies left out", mutanttest.Edit{File: "internal/bench/parsers/minilangtdoc/parser.go", Old: "\ta.move.reuseHistory()\n", New: ""}, "typed/shift"},
		// The return leaves every OneByOne call of the moved copies' chunks unreached.
		{"moved copies in chunks", mutanttest.Edit{
			File: "internal/bench/parsers/minilangtdoc/parser.go",
			Old:  "func (c *typedDocumentMove) reuseHistory() {\n",
			New:  "func (c *typedDocumentMove) reuseHistory() {\n\treturn\n",
		}, "typed/shift"},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			overlay := mutatedSource(t, m.edit)
			// -vet=off: the verdict reads what the tests report, and vet would only analyze the mutated code again.
			out, err := goTestLib(overlay, "-tags", "sxir_long", "-count=1", "-vet=off", "-run", "^TestDocumentLiveHeapBounded$/^"+m.test+"$").CombinedOutput()
			if err == nil {
				t.Fatalf("the test passes with the mutant of the %s:\n%s", m.name, out)
			}
			if !strings.Contains(string(out), "--- FAIL: TestDocumentLiveHeapBounded/"+m.test+" ") {
				t.Fatalf("the mutant of the %s fails no case of %s:\n%s", m.name, m.test, out)
			}
		})
	}
}

// mutatedSource returns an overlay that replaces the source file of e with the result of e.
func mutatedSource(t *testing.T, e mutanttest.Edit) string {
	t.Helper()
	path := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(e.File))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Apply(string(src))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mutated := filepath.Join(dir, filepath.Base(path))
	if err := os.WriteFile(mutated, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{path: mutated}})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return overlay
}
