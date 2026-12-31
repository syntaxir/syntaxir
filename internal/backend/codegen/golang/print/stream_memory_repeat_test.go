package print_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// repeatedStreamConsumer finds the least memory limit under which each stream passes, and prints every stream of
// which not all runs pass at that limit, or some passes just below it.
const repeatedStreamConsumer = `package main

import (
	"errors"
	"fmt"
	"strings"

	"streamrepeat/p"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func main() {
	for seed, in := range []string{INPUTS} {
		passes := func(limit uint64) bool {
			err := p.ParseStream(strings.NewReader(in), func(p.Node) error { return nil },
				sxirruntime.WithLimits(sxirruntime.Limits{Memory: limit}), sxirruntime.WithDiagnosticLimit(seed%2*1000))
			return !errors.Is(err, sxirruntime.ErrLimit)
		}
		least, most := uint64(1), uint64(1<<40)
		for least < most {
			if mid := least + (most-least)/2; passes(mid) {
				most = mid
			} else {
				least = mid + 1
			}
		}
		const runs = 12
		at, below := 0, 0
		for range runs {
			if passes(least) {
				at++
			}
			if passes(least - 1) {
				below++
			}
		}
		if at != runs || below != 0 {
			fmt.Printf("seed %d: of %d runs, %d pass at the limit %d and %d just below it\n", seed, runs, at, least, below)
		}
	}
	fmt.Println("done")
}
`

// TestGeneratedStreamMemoryIsTheSameInEveryRun is the engine's TestStreamMemoryIsTheSameInEveryRun for a generated
// Go stream.
func TestGeneratedStreamMemoryIsTheSameInEveryRun(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest(codegentest.HeldErrorsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []string
	for seed := range int64(4) {
		inputs = append(inputs, strconv.Quote(codegentest.HeldErrorsStream(seed)))
	}
	dir := t.TempDir()
	codegentest.GeneratePackageIn(t, dir, "streamrepeat", "p", g, common.GenOptions{Start: "main", Stream: true})
	for name, content := range map[string]string{
		"go.mod":  codegentest.GoMod("streamrepeat"),
		"main.go": strings.Replace(repeatedStreamConsumer, "INPUTS", strings.Join(inputs, ", "), 1),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	if got := string(out); got != "done\n" {
		t.Errorf("the memory of a stream differs from run to run:\n%s", got)
	}
}
