package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// depMemoTSCases returns the grammars of codegentest.DependencyMemoCases for seeds below seeds that
// generate TypeScript parsers.
func depMemoTSCases(t *testing.T, seeds int) []codegentest.Case {
	t.Helper()
	var cases []codegentest.Case
	for _, c := range codegentest.DependencyMemoCases(seeds) {
		g, err := parseTest(c.Src)
		if err != nil {
			continue
		}
		if _, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Recognize: true}); err != nil {
			continue
		}
		cases = append(cases, c)
	}
	if len(cases) < seeds*2 {
		t.Fatalf("only %d grammars of %d seeds generate", len(cases), seeds)
	}
	return cases
}

// TestGeneratedTSLeftRecursionDependencyMemo checks that generated TypeScript parsers give the
// engine's results for grammars whose leaders grow inside the growth of other leaders of their
// cycle at one position, where the dependency memo reuses results by the seeds they read and the
// lookaheads they observed; with source information, the values also tell apart step results that
// differ only in the rules that produced them. With ts-growth-in-place on, the growths reuse their
// records and states in place.
func TestGeneratedTSLeftRecursionDependencyMemo(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	codegentest.TSParsersCorpus(t, node, depMemoTSCases(t, 60), common.GenOptions{})
	codegentest.TSParsersCorpus(t, node, depMemoTSCases(t, 20), common.GenOptions{SourceInfo: true})
	codegentest.TSParsersCorpus(t, node, depMemoTSCases(t, 20), common.GenOptions{SourceInfo: true, Opt: map[string]int{"ts-growth-in-place": 1}})
}

// TestGeneratedTSLeftRecursionDependencyMemoLinear checks that generated TypeScript parsers of
// codegentest.DependencyMemoShapes evaluate a number of calls linear in the length of the input:
// doubling the input at most a little more than doubles the evaluations. Generated with budget
// controls, they parse an input of length 10,000 within the default budget, which grows linearly
// with the input and counts work that evaluations do not show, such as the scan of the jumps
// recorded for a seed. The shapes of codegentest.ContextStoreShapes, whose constant is large, are
// compared at codegentest.ContextStoreSizes instead, without the long input, under a compute limit of
// codegentest.ContextStoreBudgetPerUnit for each unit of the input.
func TestGeneratedTSLeftRecursionDependencyMemoLinear(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", []byte(`{"type":"module"}`))
	var main strings.Builder
	shapes := codegentest.SampledShapes()
	costly := len(shapes)
	shapes = append(shapes, codegentest.ContextStoreShapes...)
	for i, s := range shapes {
		code, err := codegentest.GenerateTSBundle(mustParse("@start\nrule main = "+s.Rules), common.GenOptions{Start: "main", Observability: true})
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		write(fmt.Sprintf("g%d.ts", i), code)
		fmt.Fprintf(&main, "import * as g%d from \"./g%[1]d.ts\";\n", i)
		code, err = codegentest.GenerateTSBundle(mustParse("@start\nrule main = "+s.Rules), common.GenOptions{Start: "main"})
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		write(fmt.Sprintf("c%d.ts", i), code)
		fmt.Fprintf(&main, "import * as c%d from \"./c%[1]d.ts\";\n", i)
	}
	main.WriteString("const evals = (m, input, limits) => {\n" +
		"  const profile = new m.Profile();\n" +
		"  const r = m.parseWithOptions(input, limits === undefined ? { profile } : { profile, limits });\n" +
		"  if (r.error !== null) throw r.error;\n" +
		"  return profile.snapshot().evals;\n" +
		"};\n" +
		"const withinBudget = (m, input) => m.parseWithOptions(input, {}).error === null;\n")
	for i, s := range shapes {
		if i >= costly {
			// The shapes of codegentest.ContextStoreShapes cost more per unit of input than the default
			// budget grants, so they get a budget linear in the input with their constant. Their inputs
			// are ASCII, so the length of the Go string is the number of units of the input.
			arg := func(n int) string {
				input := s.Input(n)
				return fmt.Sprintf("%s, { compute: %d }", strconv.Quote(input), codegentest.ContextStoreBudgetPerUnit*uint64(len(input)))
			}
			fmt.Fprintf(&main, "console.log(evals(g%[1]d, %[2]s), evals(g%[1]d, %[3]s), true);\n", i, arg(codegentest.ContextStoreSizes[0]), arg(codegentest.ContextStoreSizes[1]))
			continue
		}
		fmt.Fprintf(&main, "console.log(evals(g%[1]d, %[2]s), evals(g%[1]d, %[3]s), withinBudget(c%[1]d, %[4]s));\n", i, strconv.Quote(s.Input(80)), strconv.Quote(s.Input(160)), strconv.Quote(s.Input(10000)))
	}
	write("main.mjs", []byte(main.String()))
	out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.mjs")
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != len(shapes) {
		t.Fatalf("got %d lines, want %d\n%s", len(lines), len(shapes), out)
	}
	for i, s := range shapes {
		var small, large int
		var long bool
		if _, err := fmt.Sscan(lines[i], &small, &large, &long); err != nil {
			t.Fatalf("%s: %q: %v", s.Name, lines[i], err)
		}
		if !long {
			t.Errorf("%s: no parse at 10000 within the default budget", s.Name)
		}
		if i >= costly {
			if small == 0 || large > small*codegentest.ContextStoreGrowth {
				t.Errorf("%s: %d evaluations at m=%d, %d at m=%d", s.Name, small, codegentest.ContextStoreSizes[0], large, codegentest.ContextStoreSizes[1])
			}
		} else if small == 0 || large > small*5/2 {
			t.Errorf("%s: %d evaluations at 80, %d at 160", s.Name, small, large)
		}
	}
}
