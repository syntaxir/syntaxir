//go:build sxir_long

package opttest

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestConcatFusionMutantsFail is the negative control of the tests of the units of a fused concat. One mutant
// counts the list that map would build element by element, as the elements are pushed, so a parse whose
// function fails has counted the elements before the failure: the tests of the engine, and those of the
// generated Go and TypeScript parsers, must fail on it. The other counts the list that list would build
// before its values are pushed, where a check does not see their storage.
func TestConcatFusionMutantsFail(t *testing.T) {
	const gen = "syntaxir.dev/sxir/internal/backend/codegen/common"
	perElement := mutanttest.Edit{File: "internal/middleend/actionlower/action.go",
		Old: "l.unbuilt(b, func() { l.mapPush(b, list, call.Args[1].(*ir.Lambda)) })",
		New: `items := l.fallible(b, "ti", code.C("items", imm(action.OpActionName, "map"), list))
			l.loop(b, items, func(b *code.Builder, i code.Expr) {
				l.element(b, items, i, func() {
					v := l.call(b, call.Args[1].(*ir.Lambda), code.C("itemAt", items, i, code.BoolC(false)))
					if l.visits {
						b.Do("seq.step")
					}
					l.check(b, code.C("push", code.L(CtxParam), imm(action.OpActionName, "map"), v))
				})
			})`}
	before := mutanttest.Edit{File: "internal/middleend/actionlower/action.go",
		Old: "\t\t\tl.pushes(b, \"list\", vals)\n\t\t\tif l.visits {\n",
		New: "\t\t\tif l.visits {\n\t\t\t\tb.Do(\"units.add\", code.Int(int64(len(vals))))\n\t\t\t}\n\t\t\tl.pushes(b, \"list\", vals)\n\t\t\tif false {\n"}
	mutanttest.SkipUnlessChanged(t, perElement.File)
	path := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(perElement.File))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runs := []struct {
		name string
		edit mutanttest.Edit
		pkg  string
		run  string
		want []string // the tests that must fail
	}{
		{"the list of map counts by element, engine", perElement, ".", "^TestConcatFusion(CountsWhatConcatCounts|StopsWhereConcatStops)$",
			[]string{"TestConcatFusionCountsWhatConcatCounts", "TestConcatFusionStopsWhereConcatStops"}},
		{"the list of map counts by element, generated parsers", perElement, gen, "^TestGeneratedConcatFusionStopsWhereConcatStops$",
			[]string{"TestGeneratedConcatFusionStopsWhereConcatStops/go", "TestGeneratedConcatFusionStopsWhereConcatStops/typescript"}},
		{"the list of list counts before its pushes", before, ".", "^TestConcatFusionMemoryStops$", []string{"TestConcatFusionMemoryStops"}},
	}
	var batch []mutanttest.Mutant
	for _, r := range runs {
		out, err := r.edit.Apply(string(src))
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		batch = append(batch, mutanttest.Mutant{Replace: map[string]string{path: out}, Pkgs: []string{r.pkg}, Run: r.run})
	}
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	for i, r := range runs {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			out, err := b.Test(i)
			if err == nil {
				t.Fatalf("the tests passed with the mutant:\n%s", out)
			}
			for _, test := range r.want {
				if !regexp.MustCompile(`(?m)^ *--- FAIL: ` + regexp.QuoteMeta(test) + ` `).Match(out) {
					t.Errorf("%s did not fail with the mutant:\n%s", test, out)
				}
			}
		})
	}
}
