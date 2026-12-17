//go:build sxir_long

package print_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/sample"
)

// The inputs that sampledCases makes for each grammar: at most sampledValid that the engine accepts, and
// sampledMutants edits of each of sampledBases inputs.
const (
	sampledValid   = 6
	sampledBases   = 6
	sampledMutants = 3
)

// sampledCases returns the grammars of cases with other inputs, the same for the same seed: inputs that the
// sampler draws from the grammar (pkg/sample) and edits of them, most of which fail at some point. The edits of a
// grammar that the sampler finds no input for are those of its written inputs. It also returns the number of
// grammars with sampled inputs.
func sampledCases(t *testing.T, cases []codegentest.Case, seed uint64) ([]codegentest.Case, int) {
	t.Helper()
	out := make([]codegentest.Case, 0, len(cases))
	sampled := 0
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		p, err := entry.CompileParser(g, "main", entry.Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		own := seed + uint64(i)
		// The sampler gives up on a grammar with an error, which leaves the edits of the written inputs.
		valid, _ := sample.Generate(engine.Reference(p), sampledValid, sample.WithSeed(own), sample.WithMaxLen(80))
		bases := valid
		if len(valid) == 0 {
			bases = c.Inputs
		} else {
			sampled++
		}
		bases = bases[:min(len(bases), sampledBases)]
		inputs := append(append([]string{}, valid...), codegentest.Mutants(bases, sampledMutants, own)...)
		if len(inputs) == 0 {
			inputs = []string{""}
		}
		// Another name than the written case: some names have goldens for their written inputs.
		out = append(out, codegentest.Case{Name: "sampled " + c.Name, Src: c.Src, Inputs: inputs})
	}
	return out, sampled
}

// sampledMismatches compares the typed Go parsers generated with opts with the engine on cases: values and errors,
// also with the conversion of the Node result, and with limit controls the compute units of the typed parse.
func sampledMismatches(t *testing.T, cases []codegentest.Case, opts common.GenOptions, mutate func([]byte) []byte) []string {
	t.Helper()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	out := codegentest.GeneratedTypesMismatchesTyped(t, goBin, cases, opts, codegentest.ConvertRoute(), mutate, 0)
	if codegentest.FixtureBudgetControls(t) {
		out = append(out, codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, opts, mutate)...)
	}
	return out
}

// TestTypedLoweringSampled compares the typed parsers with typed-lowering on with the engine on sampled and edited
// inputs, over the grammars of TestTypedLowering, for fixed seeds. A parser whose constructors give a struct another
// range must be caught on the same kind of inputs.
func TestTypedLoweringSampled(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		on := common.GenOptions{Opt: typedLoweringOn}
		all := append(append([]codegentest.Case{}, typedLoweringCases...), codegentest.GeneratedTypesCases(t)...)
		const seed = 102
		cases, sampled := sampledCases(t, all, seed)
		inputs := 0
		for _, c := range cases {
			inputs += len(c.Inputs)
		}
		t.Logf("seed %d: %d grammars, %d with sampled inputs, %d inputs", seed, len(cases), sampled, inputs)
		if sampled < len(cases)*3/4 {
			t.Errorf("seed %d: only %d of %d grammars have sampled inputs", seed, sampled, len(cases))
		}
		for _, m := range sampledMismatches(t, cases, on, nil) {
			t.Errorf("seed %d: %s", seed, m)
		}
		few, n := sampledCases(t, typedLoweringCases, seed)
		if n != len(few) {
			t.Fatalf("seed %d: %d of the %d grammars of the control have sampled inputs", seed, n, len(few))
		}
		// The control compares with the engine only what the unchanged parsers agree on.
		if got := sampledMismatches(t, few, on, nil); len(got) != 0 {
			t.Fatalf("seed %d: the unchanged parsers of the control differ: %s", seed, got[0])
		}
		changed := 0
		got := sampledMismatches(t, few, on, func(b []byte) []byte {
			out := strings.ReplaceAll(string(b), "p.At(start), p.At(p.Pos)", "p.At(start+p.Pos-start), p.At(p.Pos)")
			if out != string(b) {
				changed++
			}
			return []byte(out)
		})
		if changed == 0 || len(got) == 0 {
			t.Errorf("seed %d: a struct whose range starts at its end (%d parsers changed) agrees with the engine", seed, changed)
		} else {
			t.Logf("seed %d: the changed range is caught, first: %s", seed, got[0])
		}
	})
}
