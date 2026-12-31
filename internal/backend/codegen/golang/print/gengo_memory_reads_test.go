package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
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

// memoryLimitReaderEndsConsumer is the test, in the package of memoryLimitReadSizesConsumer, of the
// check before the demand that ends a reader parse by an error or a panic of the reader or by the Input
// limit (spec/runtime/parsing.md, Checks and Interruptions): the least Memory under which the parse ends
// so is the same for every read size. It prints each of them for TestGeneratedReaderEndsObserveMemory.
const memoryLimitReaderEndsConsumer = `package memwhole

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

var errEnd = errors.New("the reader fails")

type endingReader struct {
	r            io.Reader
	left         int
	panics, held bool
}

func (e *endingReader) Read(b []byte) (int, error) {
	if e.left == 0 {
		if e.panics {
			panic(errEnd)
		}
		return 0, errEnd
	}
	n, err := e.r.Read(b)
	e.left -= n
	if err == nil && e.left == 0 && e.held {
		err = errEnd
	}
	return n, err
}

func TestMemoryDecisionAtReaderEnds(t *testing.T) {
	data, err := os.ReadFile("input.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		for _, end := range []string{"error", "held", "panic", "input"} {
			parse := func(size int, mem uint64) (err error) {
				var r io.Reader = chunkReader{strings.NewReader(text), size}
				limits := Limits{Compute: Unlimited, Memory: mem}
				if end == "input" {
					n := len(text)
					if unit == CodePoints {
						n = len([]rune(text))
					}
					limits.Input = uint64(n - 1)
				} else {
					r = &endingReader{r: r, left: len(text), panics: end == "panic", held: end == "held"}
				}
				defer func() {
					x := recover()
					if x != nil && x != errEnd {
						panic(x)
					}
					var le *LimitError
					limit := errors.As(err, &le)
					switch {
					case x != nil && end == "panic",
						errors.Is(err, errEnd) && (end == "error" || end == "held"),
						limit && le.Kind == LimitInput && end == "input":
						err = nil
					case !limit || le.Kind != LimitMemory:
						t.Fatalf("%s: the parse ends with %v, %v", end, err, x)
					}
				}()
				_, err = ParseReader(r, WithLimits(limits), WithUnit(unit))
				return err
			}
			var want uint64
			for i, size := range []int{1, 2, 3, 7, 64, 1000, len(text)} {
				got := minMemory(t, func(mem uint64) error { return parse(size, mem) })
				if i == 0 {
					want = got
				} else if got != want {
					t.Errorf("unit %d, %s: least memory with reads of %d is %d, with one-byte reads %d", unit, end, size, got, want)
				}
			}
			fmt.Printf("least %d/%s %d\n", unit, end, want)
		}
	}
}
`

// TestGeneratedReaderEndsObserveMemory checks that a reader parse observes the memory count before the
// demand that ends it by an error or a panic of the reader or by the Input limit, whatever the reads.
// Its negative control is a library that leaves the count out there, under which each such parse ends
// so with less Memory.
func TestGeneratedReaderEndsObserveMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	least := leastReaderEnds(t, codegentest.LibCopy())
	// The check before the end is the one of a demand that read (units.go), of a demand that met an error
	// that the buffer held, and of the demand past the Input limit (stream.go).
	edits := []mutanttest.Edit{
		{File: "pkg/runtime/libgo/units.go", Old: "p.units.mem.checkMemory()\n\t}\n\tp.unitsExceeded()\n", New: "}\n\tp.unitsExceeded()\n"},
		{File: "pkg/runtime/libgo/stream.go", Old: "} else {\n\t\tp.demandCheck()\n\t}\n\tpanic(fatal{err})", New: "} else {\n\t\tp.unitsExceeded()\n\t}\n\tpanic(fatal{err})"},
		{File: "pkg/runtime/libgo/stream.go", Old: "\t\t\ts.demanded = before\n\t\t\tp.demandCheck()\n", New: "\t\t\ts.demanded = before\n"},
	}
	applied := 0
	mutant := leastReaderEnds(t, codegentest.LibCopyWith(t, func(name, src string) string {
		for _, e := range edits {
			if filepath.Base(e.File) != name {
				continue
			}
			out, err := e.Apply(src)
			if err != nil {
				t.Fatal(err)
			}
			src = out
			applied++
		}
		return src
	}, nil))
	if applied != len(edits) || len(least) != 8 || len(mutant) != len(least) {
		t.Fatalf("%d edits applied, %d and %d ends measured", applied, len(least), len(mutant))
	}
	for end, want := range least {
		if mutant[end] >= want {
			t.Errorf("%s: the least memory without the check at the end is %d, with it %d", end, mutant[end], want)
		}
	}
}

// leastReaderEnds returns the least Memory by unit and end that memoryLimitReaderEndsConsumer prints
// for the parser of ReadSizesWhole generated against the library copy in lib.
func leastReaderEnds(t *testing.T, lib string) map[string]uint64 {
	t.Helper()
	g, err := parseTest(codegentest.ReadSizesWhole)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	codegentest.GeneratePackageIn(t, dir, "memends", "memwhole", g, common.GenOptions{Start: "main"})
	for name, data := range map[string]string{
		"go.mod":                 codegentest.GoModAt("memends", lib),
		"memwhole/sizes_test.go": memoryLimitReadSizesConsumer("memwhole", readSizesReaderParse),
		"memwhole/ends_test.go":  memoryLimitReaderEndsConsumer,
		"memwhole/input.txt":     codegentest.ReadSizesInput(600),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "-v", "-run", "TestMemoryDecisionAtReaderEnds", "./...")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	least := map[string]uint64{}
	for line := range strings.Lines(string(out)) {
		var end string
		var n uint64
		if _, err := fmt.Sscanf(line, "least %s %d", &end, &n); err == nil {
			least[end] = n
		}
	}
	return least
}
