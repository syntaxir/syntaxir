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

// stackPeakCapacity is the edit of the library that counts the child stack of a Node parse at its
// capacity, the negative control of TestGeneratedMemoryHoldsStacksAtTheirPeak.
var stackPeakCapacity = [2]string{"notePeak(&k.kids, p.KidStack)", "uint64(cap(p.KidStack))"}

// TestGeneratedMemoryHoldsStacksAtTheirPeak is the engine's TestMemoryHoldsStacksAtTheirPeak for the
// generated Go parser: of the two inputs of codegentest.StackPeakInputs, the one whose child stack holds
// codegentest.StackPeakExtra more elements at once needs exactly a slot more for each of them under the
// memory limit, as on the engine and in TypeScript (spec/runtime/parsing.md#memory-limit). With the
// library changed to count the child stack at its capacity, the difference is another.
func TestGeneratedMemoryHoldsStacksAtTheirPeak(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds a generated parser")
	}
	g, err := parseTest(codegentest.StackPeakGrammar)
	if err != nil {
		t.Fatal(err)
	}
	files, err := codegentest.Generate(t, g, common.GenOptions{Package: "peak", Module: "stackpeak/peak", Start: "main", Lib: common.LibEmbed})
	if err != nil {
		t.Fatal(err)
	}
	in := codegentest.StackPeakInputs()
	want := codegentest.StackPeakExtra * 8
	for _, c := range []struct {
		name string
		edit *[2]string
	}{{"library", nil}, {"capacity", &stackPeakCapacity}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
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
			write("main.go", []byte(fmt.Sprintf(stackPeakMain, in[0], in[1])))
			edited := 0
			for _, f := range files {
				data := f.Content
				if c.edit != nil {
					edited += strings.Count(string(data), c.edit[0])
					data = []byte(strings.ReplaceAll(string(data), c.edit[0], c.edit[1]))
				}
				write("peak/"+f.Path, data)
			}
			if c.edit != nil && edited != 1 {
				t.Fatalf("the generated files have %d copies of %q, want one", edited, c.edit[0])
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
			more, err1 := strconv.Atoi(f[0])
			less, err2 := strconv.Atoi(f[1])
			if err1 != nil || err2 != nil {
				t.Fatalf("output %q", out)
			}
			if got := more - less; (got == want) != (c.edit == nil) {
				t.Fatalf("memory %d and %d: %d more, want %d (with the mutant, another)", more, less, got, want)
			}
		})
	}
}

// stackPeakMain is the program of TestGeneratedMemoryHoldsStacksAtTheirPeak, formatted with the two
// inputs: it prints the smallest Memory under which the parse of each succeeds.
const stackPeakMain = `package main

import (
	"fmt"

	"stackpeak/peak"
)

// minMemory returns the smallest Memory under which the parse of in succeeds, by bisection.
func minMemory(in string) uint64 {
	parse := func(mem uint64) error {
		_, err := peak.Parse(in, peak.WithLimits(peak.Limits{Compute: peak.Unlimited, Memory: mem}))
		return err
	}
	if err := parse(1 << 50); err != nil {
		panic(err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(mid) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func main() {
	fmt.Println(minMemory(%q), minMemory(%q))
}
`
