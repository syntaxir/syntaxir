package print_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestFastTierReaderErrors checks the parse of a reader that fails, by a parser that has a fast tier, against the closure
// engine: a reader that fails at each byte of an input, under a compute limit one below the units counted there, at
// them, and one above. The first ends the parse with the limit's error, the others with the reader's. A fast tier parses
// strings only, so the test also checks that no entry point of a reader starts one.
func TestFastTierReaderErrors(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.NeedsBudgetControls(t)
	grammars := []readerGrammar{{src: `rule main = rows:row* $$
rule row = first:cell rest:("," c:cell)* "\n"
rule cell = "\"" ([^"] / "\"\"")* "\"" / [^,"\n]*`}}
	const in = "ab,\"c\"\"é\"\n日本,,x\n"
	prog := mustCompile(t, grammars[0].src, check.Options{})
	var runs []readerRun
	var want []string
	for _, bytes := range []bool{false, true} {
		for at := range len(in) {
			chunks := []string{in[:at]}
			if at == 0 {
				chunks = []string{""} // nothing read before the error
			}
			shapes := []readerRun{{Chunks: chunks}}
			if at > 0 {
				shapes = append(shapes, readerRun{Chunks: chunks, WithData: true}, readerRun{At: true, Size: int64(len(in)), FailAt: int64(at)})
			}
			for _, v := range shapes {
				v.Input, v.Bytes, v.Fail = in, bytes, !v.At
				units := readerErrorUnits(t, prog, v)
				if units < 2 {
					continue // a limit of 0 is the default one
				}
				for _, limit := range []uint64{units - 1, units, units + 1} {
					v.Compute = limit
					w := engineReaderRun(prog, v)
					if limit < units != computeStop.MatchString(w) || limit >= units && !strings.HasPrefix(w, "err boom") {
						t.Errorf("%v: %d units: engine %s", v, units, w)
					}
					runs, want = append(runs, v), append(want, w)
				}
			}
		}
	}
	if len(runs) < 100 {
		t.Fatalf("%d runs", len(runs))
	}
	opts := common.GenOptions{Opt: map[string]int{print.FastTier: 1, flowplan.PassRuleEnds: 1}}
	got := generatedReaderRuns(t, "go", grammars, opts, runs)
	// The text of the parser that generatedReaderRuns ran.
	opts.Start = "main"
	tree, err := parseTest(grammars[0].src)
	if err != nil {
		t.Fatal(err)
	}
	parser := codegentest.GeneratePackage(t, t.TempDir(), "g0", tree, opts)
	if starts := fastTierEntries(parser); !slices.Contains(starts, "Parse") || slices.ContainsFunc(starts, func(name string) bool { return strings.Contains(name, "Reader") }) {
		t.Errorf("the entry points %v start a fast tier, want Parse and none of a reader", starts)
	}
	if len(got) != len(runs) {
		t.Fatalf("got %d results, want %d:\n%s", len(got), len(runs), strings.Join(got, "\n"))
	}
	for k, v := range runs {
		if !sameReaderResult(got[k], want[k], uint64(len(in))) {
			t.Errorf("%v\n generated %s\n engine    %s", v, got[k], want[k])
		}
	}
}

// readerErrorUnits returns the units that the engine has counted when the reader of v fails.
func readerErrorUnits(t *testing.T, prog *engine.Program, v readerRun) uint64 {
	t.Helper()
	var units uint64
	o := engine.ParseOptions{Unit: input.CodePoints, ComputeReport: &units, Limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}
	if v.Bytes {
		o.Unit = input.Bytes
	}
	var err error
	if v.At {
		_, err = prog.ParseReaderAtWith("main", runReaderAt{v.Input, v.FailAt}, v.Size, o)
	} else {
		_, err = prog.ParseReaderWith("main", readerOf(v), o)
	}
	if err == nil || err.Error() != errBoom.Error() {
		t.Fatalf("%v: error %v, want that of the reader", v, err)
	}
	return units
}

// fastTierEntries returns the names of the functions of a generated parser that start a fast tier.
func fastTierEntries(parser string) []string {
	var names []string
	for _, f := range regexp.MustCompile(`(?ms)^func (\w+)\(.*?^}`).FindAllStringSubmatch(parser, -1) {
		if strings.Contains(f[0], "StartFast(") {
			names = append(names, f[1])
		}
	}
	return names
}
